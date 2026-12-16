package hub_test

import (
	"context"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
)

func TestGrantedSeatTakesOverAnAutoWakeBinding(t *testing.T) {
	woken := make(chan string, 8)
	h := newChannelHub(t,
		hub.WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		hub.WithResumeRunner(func(_ context.Context, _ string, room domain.Room, m domain.Member, _ string) (int, func() error, error) {
			woken <- m.DisplayName + " in " + room.Slug + " as " + m.ConversationRef + " at " + m.Workspace
			return 4242, func() error { return nil }, nil
		}),
	)
	owner := context.Background()
	leadCtx, lead := h.grant("", "Lead", "lead", "general", "delivery", "leads")
	if _, err := h.svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	// asleep joins general with a client binding and then stops listening.
	asleep := func(name, ref string, wake bool) (context.Context, *domain.Access) {
		t.Helper()
		ctx, a := h.grant("", name, "lead", "general")
		if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: name, ClientType: "codex", ConversationRef: ref, Workspace: workspace, AutoWake: wake, MCPSessionID: "s-" + name}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.svc.SetStatus(ctx, "general", a.Seats["general"], domain.StatusIdle); err != nil {
			t.Fatal(err)
		}
		return ctx, a
	}
	seat := func(a *domain.Access, room string) domain.Member {
		t.Helper()
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		return h.member(room, fresh.Seats[room])
	}
	unbound := func(why string, m domain.Member) {
		t.Helper()
		if m.ClientType != "invited" || m.AutoWake || m.Status != domain.StatusOffline {
			t.Fatalf("%s, yet its new seat was bound: %+v", why, m)
		}
	}
	mentioned := func(room, name string) string {
		t.Helper()
		h.post(leadCtx, lead, room, "@"+name+" first message here")
		select {
		case got := <-woken:
			return got
		case <-time.After(800 * time.Millisecond):
			return ""
		}
	}

	_, sleeper := asleep("Sleeper", "thread-9", true)
	h.grant(sleeper.ID, "Sleeper", "lead", "general", "delivery")
	m := seat(sleeper, "delivery")
	if m.ClientType != "codex" || m.ConversationRef != "thread-9" || m.Workspace != workspace || !m.AutoWake || m.Status != domain.StatusIdle {
		t.Fatalf("the new seat did not take over the auto-wake binding: %+v", m)
	}
	if m.MCPSessionID != "" || m.LastReadSeq != 0 || m.LastDeliveredSeq != 0 {
		t.Fatalf("the new seat took more than the binding: %+v", m)
	}
	if got := mentioned("delivery", "Sleeper"); got != "Sleeper in delivery as thread-9 at "+workspace {
		t.Fatalf("a mention in the new channel woke %q", got)
	}

	// A channel a Lead creates and seats a colleague in goes through the same grant.
	made, err := h.svc.EnsureChannel(leadCtx, domain.EnsureChannelInput{Key: "handover", Title: "Handover", Members: []string{sleeper.Seats["general"]}})
	if err != nil {
		t.Fatal(err)
	}
	if m := seat(sleeper, made.Room.Slug); m.ConversationRef != "thread-9" || !m.AutoWake || m.Status != domain.StatusIdle {
		t.Fatalf("a seat in a channel made by a Lead did not take over the binding: %+v", m)
	}

	_, manual := asleep("Manual", "thread-1", false)
	h.grant(manual.ID, "Manual", "lead", "general", "delivery")
	unbound("auto-wake was never on", seat(manual, "delivery"))

	offCtx, off := asleep("Off", "thread-2", true)
	if _, err := h.svc.SetStatus(offCtx, "general", off.Seats["general"], domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	h.grant(off.ID, "Off", "lead", "general", "delivery")
	unbound("the member set itself offline", seat(off, "delivery"))
	if got := mentioned("delivery", "Off"); got != "" {
		t.Fatalf("a member that set itself offline was woken: %q", got)
	}

	// With auto-wake on in one channel and off in another, it is not turned on in a third.
	_, mixed := asleep("Mixed", "thread-3", true)
	h.grant(mixed.ID, "Mixed", "lead", "general", "delivery")
	no := false
	if _, err := h.svc.UpdateMember(owner, "delivery", seat(mixed, "delivery").MemberID, domain.UpdateMemberInput{AutoWake: &no}); err != nil {
		t.Fatal(err)
	}
	h.grant(mixed.ID, "Mixed", "lead", "general", "delivery", "leads")
	unbound("auto-wake is off in one of its channels", seat(mixed, "leads"))

	// Two conversations behind one invitation: there is no telling which the new seat means.
	_, split := asleep("Split", "thread-4", true)
	h.grant(split.ID, "Split", "lead", "general", "delivery")
	other := "thread-5"
	if _, err := h.svc.UpdateMember(owner, "delivery", seat(split, "delivery").MemberID, domain.UpdateMemberInput{ConversationRef: &other}); err != nil {
		t.Fatal(err)
	}
	h.grant(split.ID, "Split", "lead", "general", "delivery", "leads")
	unbound("its seats name two conversations", seat(split, "leads"))
}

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
