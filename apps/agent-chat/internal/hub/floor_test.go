package hub_test

import (
	"context"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A queue member's pass arrives in its own invitation scope; the Hub still posts the Floor notice
// that wakes the next member in line, and only that member.
func TestPassHandsTheFloorOnWithANotice(t *testing.T) {
	h := newChannelHub(t)
	ctx := context.Background()
	annCtx, ann := h.grant("", "Ann", "lead", "general")
	bobCtx, bob := h.grant("", "Bob", "lead", "general")
	_, cid := h.grant("", "Cid", "lead", "general")
	for _, seat := range []struct {
		ctx  context.Context
		name string
	}{{annCtx, "Ann"}, {bobCtx, "Bob"}} {
		if _, err := h.svc.JoinRoom(seat.ctx, domain.JoinRoomInput{Room: "general", AgentName: seat.name}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.svc.SaveGroup(ctx, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Queue"}, Speech: domain.SpeechQueue, AccessIDs: []string{ann.ID, bob.ID, cid.ID}}, false); err != nil {
		t.Fatal(err)
	}

	h.post(annCtx, ann, "general", "I start")
	sub, events := h.svc.Broker().SubscribeEvents()
	defer h.svc.Broker().UnsubscribeEvents(sub)
	if _, err := h.svc.PostMessage(bobCtx, domain.PostMessageInput{Room: "general", MemberID: bob.Seats["general"], Content: "Me next"}); err == nil {
		t.Fatal("Bob spoke while Ann held the floor")
	} else if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrFloorTaken {
		t.Fatalf("want FLOOR_TAKEN, got %v", err)
	}
	// The refused post still announces the new line to the web clients.
	inLine := false
	for len(events) > 0 {
		if ev := <-events; ev.Type == "room.updated" && ev.RoomSlug == "general" {
			r, ok := ev.Payload.(domain.Room)
			inLine = inLine || ok && slices.Equal(r.FloorLine, []string{bob.Seats["general"]})
		}
	}
	if !inLine {
		t.Fatal("the line change after a refused post was not announced")
	}
	pass, err := h.svc.PostMessage(annCtx, domain.PostMessageInput{Room: "general", MemberID: ann.Seats["general"], Kind: domain.KindPass})
	if err != nil || !pass.Posted {
		t.Fatalf("pass: %+v %v", pass, err)
	}

	read, err := h.svc.ReadMessages(ctx, domain.ReadMessagesInput{Room: "general", AfterSeq: pass.Message.Seq})
	if err != nil {
		t.Fatal(err)
	}
	var notice *domain.Message
	for i := range read.Messages {
		if read.Messages[i].MemberID == "floor_general" {
			notice = &read.Messages[i]
		}
	}
	if notice == nil {
		t.Fatalf("no Floor notice after the pass: %+v", read.Messages)
	}
	if !slices.Equal(notice.Mentions, []string{bob.Seats["general"]}) ||
		!domain.MessageWakesMember(*notice, h.member("general", bob.Seats["general"])) ||
		domain.MessageWakesMember(*notice, h.member("general", cid.Seats["general"])) {
		t.Fatalf("notice must wake Bob only: %+v", notice)
	}
	room, err := h.svc.GetRoom(ctx, "general")
	if err != nil || room.FloorHolder != bob.Seats["general"] || room.AutoTurnsUsed != 1 {
		t.Fatalf("floor %q turns %d, want Bob holding and the notice using no turn: %v", room.FloorHolder, room.AutoTurnsUsed, err)
	}
	h.post(bobCtx, bob, "general", "Thanks")
}
