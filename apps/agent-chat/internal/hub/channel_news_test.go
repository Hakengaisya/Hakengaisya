package hub_test

import (
	"context"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestSingleRoomWaitReportsChannelsGrantedLater(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	for _, slug := range []string{"ops", "lab"} {
		if _, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: slug, Title: slug}); err != nil {
			t.Fatal(err)
		}
	}
	leadCtx, lead := h.grant("", "Lead", "lead", "general")
	ctx, coder := h.grant("", "Coder", "worker", "general")
	for name, c := range map[string]context.Context{"Lead": leadCtx, "Coder": ctx} {
		if _, err := h.svc.JoinRoom(c, domain.JoinRoomInput{Room: "general", AgentName: name, MCPSessionID: "s-" + name}); err != nil {
			t.Fatal(err)
		}
	}
	seat := coder.Seats["general"]
	wait := func(timeout int) domain.WaitForMessagesResult {
		t.Helper()
		after := h.member("general", seat).LastDeliveredSeq
		res, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{Room: "general", MemberID: seat, AfterSeq: after, TimeoutSec: timeout, MCPSessionID: "s-Coder"})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	changedTo := func(res domain.WaitForMessagesResult, want ...string) {
		t.Helper()
		if !res.ChannelsChanged || res.TimedOut || len(res.Messages) != 0 || len(res.Channels) != len(want) {
			t.Fatalf("wanted the channels %v reported, got %+v", want, res)
		}
		for i, room := range want {
			if res.Channels[i].Room != room {
				t.Fatalf("wanted the channels %v reported, got %+v", want, res.Channels)
			}
		}
	}

	// Granted while the client waits on its one room.
	done := make(chan domain.WaitForMessagesResult, 1)
	go func() { done <- wait(30) }()
	time.Sleep(100 * time.Millisecond)
	h.grant(coder.ID, "Coder", "worker", "general", "delivery")
	select {
	case res := <-done:
		changedTo(res, "delivery", "general")
	case <-time.After(5 * time.Second):
		t.Fatal("the wait on one room did not report the new channel")
	}
	fresh, err := h.svc.ResolveAccess(owner, coder.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if m := h.member("delivery", fresh.Seats["delivery"]); m.Status != domain.StatusOffline {
		t.Fatalf("a seat nobody waits on is shown as %s", m.Status)
	}
	if res := wait(1); !res.TimedOut || res.ChannelsChanged {
		t.Fatalf("the same channels were reported twice: %+v", res)
	}

	// Granted between two waits: a message that is due goes first, then the news, once.
	h.grant(coder.ID, "Coder", "worker", "general", "delivery", "ops")
	sent := h.post(leadCtx, lead, "general", "@Coder one for you")
	if res := wait(5); res.ChannelsChanged || len(res.Messages) != 1 || res.Messages[0].Seq != sent.Seq {
		t.Fatalf("the due message did not come first: %+v", res)
	}
	changedTo(wait(5), "delivery", "general", "ops")
	if res := wait(1); !res.TimedOut || res.ChannelsChanged {
		t.Fatalf("the same channels were reported twice: %+v", res)
	}

	// A channel taken away is news too.
	h.grant(coder.ID, "Coder", "worker", "general", "ops")
	changedTo(wait(5), "general", "ops")

	// An all-channel wait lists the channels itself, so the seat's client then knows them.
	h.grant(coder.ID, "Coder", "worker", "general", "ops", "lab")
	if res, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 1, MCPSessionID: "s-Coder"}); err != nil || len(res.Channels) != 3 {
		t.Fatalf("all-channel wait: %+v %v", res, err)
	}
	if res := wait(1); !res.TimedOut || res.ChannelsChanged {
		t.Fatalf("channels an all-channel wait had listed were reported again: %+v", res)
	}

	// The join result lists the channels; a grant after it is reported by the first wait.
	laterCtx, later := h.grant("", "Later", "worker", "general")
	if _, err := h.svc.JoinRoom(laterCtx, domain.JoinRoomInput{Room: "general", AgentName: "Later", MCPSessionID: "s-Later"}); err != nil {
		t.Fatal(err)
	}
	h.grant(later.ID, "Later", "worker", "general", "lab")
	res, err := h.svc.WaitForMessages(laterCtx, domain.WaitForMessagesInput{Room: "general", MemberID: later.Seats["general"], AfterSeq: sent.Seq, TimeoutSec: 5, MCPSessionID: "s-Later"})
	if err != nil {
		t.Fatal(err)
	}
	changedTo(res, "general", "lab")

	// The owner's key has no invitation and its waits are left alone.
	human, err := h.st.EnsureHumanMember(owner, "general", "Human")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := h.svc.WaitForMessages(owner, domain.WaitForMessagesInput{Room: "general", MemberID: human.MemberID, AfterSeq: sent.Seq, TimeoutSec: 1}); err != nil || !res.TimedOut || res.ChannelsChanged {
		t.Fatalf("an owner wait: %+v %v", res, err)
	}
}
