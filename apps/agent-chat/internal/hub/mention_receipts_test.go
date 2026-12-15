package hub_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

type mentionInbox struct {
	Refs []store.PendingMention `json:"pending_mentions"`
	More bool                   `json:"more_mentions"`
	Held bool                   `json:"held"`
}

func TestMissedReviewAndDeliveryCursors(t *testing.T) {
	h := newChannelHub(t)
	author, from := h.grant("", "Reviewer", "lead", "general", "delivery")
	target, to := h.grant("", "Creator", "worker", "general", "delivery")
	slug := "general"
	mid := to.Seats[slug]
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	join := func(ctx context.Context, name, session string) {
		t.Helper()
		_, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: slug, AgentName: name, MCPSessionID: session})
		must(err)
	}
	join(author, "Reviewer", "a")
	post := func(room string, ids []string, review domain.ReviewStatus) domain.PostMessageResult {
		t.Helper()
		result, err := h.svc.PostMessage(author, domain.PostMessageInput{Room: room, MemberID: from.Seats[room], Content: "Check the submission", Mentions: ids, ReviewStatus: review})
		must(err)
		return result
	}
	sent := post(slug, []string{mid, mid}, domain.ReviewChangesRequested)
	seq := sent.Message.Seq
	if len(sent.DeliveryWarnings) != 1 || sent.DeliveryWarnings[0].MemberID != mid || sent.DeliveryWarnings[0].Seq != seq || sent.DeliveryWarnings[0].State != "offline_undelivered" {
		t.Fatalf("warning %v", sent.DeliveryWarnings)
	}
	for _, ids := range [][]string{nil, {"unknown"}, {from.Seats[slug]}, {"all"}} {
		if len(post(slug, ids, domain.ReviewNone).DeliveryWarnings) > 0 {
			t.Fatal("spurious offline warning")
		}
	}
	post("delivery", []string{to.Seats["delivery"]}, domain.ReviewBlocked)
	join(target, "Creator", "b")
	inbox := func() mentionInbox {
		t.Helper()
		data, err := h.svc.CompanyInbox(target, slug, mid, "b")
		must(err)
		var result mentionInbox
		must(json.Unmarshal(data, &result))
		return result
	}
	for range 2 {
		got := inbox()
		if len(got.Refs) != 2 || got.Refs[0].Room != slug || got.Refs[0].Seq != seq || got.Refs[0].After != seq-1 || got.Refs[0].Delivered || got.Refs[0].Review != domain.ReviewChangesRequested || got.Refs[1].Seq != seq+4 {
			t.Fatalf("unexpected references: %+v", got)
		}
		if member := h.member(slug, mid); member.LastReadSeq >= seq || member.LastDeliveredSeq >= seq {
			t.Fatal("reading the summary consumed messages")
		}
	}
	if _, err := h.svc.CompanyInbox(author, slug, mid, "b"); err == nil {
		t.Error("other invitation saw inbox")
	}
	if _, err := h.svc.CompanyInbox(target, slug, mid, "old"); err == nil {
		t.Error("old session saw inbox")
	}
	_, err := h.svc.WaitForMessages(target, domain.WaitForMessagesInput{Room: slug, MemberID: mid, MCPSessionID: "b", OnlyMentions: true, AfterSeq: seq - 1, TimeoutSec: 1})
	must(err)
	if refs := inbox().Refs; len(refs) != 2 || !refs[0].Delivered {
		t.Fatalf("missing transport receipt: %+v", refs)
	}
	_, err = h.svc.MarkRead(target, slug, mid, seq)
	must(err)
	if refs := inbox().Refs; len(refs) != 1 || refs[0].Seq != seq+4 {
		t.Fatalf("cleared wrong reminder: %+v", refs)
	}
	_, err = h.svc.RecallMessage(author, domain.RecallMessageInput{Room: slug, MemberID: from.Seats[slug], Seq: seq + 4})
	must(err)
	if len(inbox().Refs) != 0 {
		t.Fatal("recalled mention remained")
	}
	_, err = h.svc.UpdateRoom(t.Context(), slug, domain.UpdateRoomInput{MaxAutoTurns: new(0)})
	must(err)
	for range 14 {
		post(slug, []string{mid}, domain.ReviewPending)
	}
	_, err = h.svc.UpdateRoom(t.Context(), slug, domain.UpdateRoomInput{Paused: new(true)})
	must(err)
	got := inbox()
	if !got.Held || !got.More || len(got.Refs) != 12 {
		t.Fatalf("unexpected held inbox %+v", got)
	}
	_, err = h.svc.MarkRead(target, slug, mid, got.Refs[11].Seq)
	must(err)
	if rest := inbox(); rest.More || len(rest.Refs) != 2 {
		t.Fatalf("unexpected remainder %+v", rest)
	}
	_, err = h.svc.SaveAccess(t.Context(), to.ID, domain.Access{}, true)
	must(err)
	if _, err = h.svc.CompanyInbox(target, slug, mid, "b"); err == nil {
		t.Fatal("revoked session saw inbox")
	}
}

func TestOfflineMutedAndRepeatedReads(t *testing.T) {
	h := newChannelHub(t)
	ctx := t.Context()
	recipient, a := h.grant("", "Sleeper", "worker", "general")
	id := a.Seats["general"]
	if _, err := h.svc.UpdateMember(ctx, "general", id, domain.UpdateMemberInput{Muted: new(true)}); err != nil {
		t.Fatal(err)
	}
	sent, err := h.svc.PostHumanMessage(ctx, "general", "Owner", "Check this", domain.KindChat, nil, []string{id}, "", "", nil)
	if err != nil || len(sent.DeliveryWarnings) != 1 || sent.DeliveryWarnings[0].State != "offline_muted" {
		t.Fatalf("warning: %v %v", sent.DeliveryWarnings, err)
	}
	if _, err = h.svc.UpdateMember(ctx, "general", id, domain.UpdateMemberInput{Muted: new(false)}); err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.JoinRoom(recipient, domain.JoinRoomInput{Room: "general", AgentName: "Sleeper", MCPSessionID: "new"})
	if err != nil {
		t.Fatal(err)
	}
	sub, events := h.svc.Broker().SubscribeEvents()
	defer h.svc.Broker().UnsubscribeEvents(sub)
	for i := range 2 {
		got, err := h.svc.ReadMessages(recipient, domain.ReadMessagesInput{Room: "general", MemberID: id, AfterSeq: 0, MarkRead: true})
		if err != nil || got.ReadAdvanced != (i == 0) || got.LastReadSeq != sent.Message.Seq {
			t.Fatalf("pass %d read result: %+v %v", i, got, err)
		}
	}
	count := 0
	for {
		select {
		case event := <-events:
			if event.Type == "member.updated" {
				count++
			}
		default:
			if count != 1 {
				t.Fatalf("expected one read event, got %d", count)
			}
			return
		}
	}
}
