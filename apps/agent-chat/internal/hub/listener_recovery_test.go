package hub

import (
	"context"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func watchFixture(t *testing.T, opts ...Option) (*Service, context.Context, domain.Member) {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := NewService(st, opts...)
	t.Cleanup(svc.CloseWakeWorkers)
	token, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: "Watcher", Role: "worker", Channels: []string{"general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := svc.ResolveAccess(ctx, domain.KeyHash(token))
	if err != nil {
		t.Fatal(err)
	}
	ctx = domain.WithAccess(ctx, a)
	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Watcher", ClientType: "fixture", ConversationRef: "single-room", MCPSessionID: "editor"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, ctx, joined.Member
}

func waitUntilArmed(t *testing.T, svc *Service, ctx context.Context, member domain.Member) <-chan channelOutcome {
	t.Helper()
	pending := make(chan channelOutcome, 1)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	t.Cleanup(cancel)
	go func() {
		res, err := svc.WaitForMessages(ctx, domain.WaitForMessagesInput{Room: member.RoomSlug, MemberID: member.MemberID, TimeoutSec: 3})
		pending <- channelOutcome{member.RoomSlug, res, err}
	}()
	for {
		if svc.withListener(member).ListenerActive {
			return pending
		}
		select {
		case o := <-pending:
			t.Fatalf("wait exited before listening: %v, %s", o.err, o.res.RoomEvent)
		case <-ctx.Done():
			t.Fatal("listener never armed")
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func postWatchMessage(t *testing.T, svc *Service, member domain.Member) int64 {
	t.Helper()
	result, err := svc.PostHumanMessage(context.Background(), member.RoomSlug, "Editor", "Check the drawing", domain.KindChat, nil, []string{member.MemberID}, "", "", nil)
	if err != nil || result.Message == nil {
		t.Fatal("post failed", err)
	}
	return result.Message.Seq
}

func verifyWatchDelivery(t *testing.T, svc *Service, member domain.Member, outcome channelOutcome, seq int64) {
	t.Helper()
	if outcome.err != nil || outcome.res.RoomEvent != "" || len(outcome.res.Messages) != 1 || outcome.res.Messages[0].Seq != seq {
		t.Fatalf("lost delivery: event=%s messages=%d err=%v", outcome.res.RoomEvent, len(outcome.res.Messages), outcome.err)
	}
	got, err := svc.store.GetMember(context.Background(), member.RoomSlug, member.MemberID)
	if err != nil || got.Status == domain.StatusOffline || got.MCPSessionID != "" || got.LastReadSeq != member.LastReadSeq || got.LastDeliveredSeq != seq {
		t.Fatalf("unexpected listener state: %+v, %v", got, err)
	}
}

func TestForegroundWaitProtectsSeatWhileSessionSnapshotIsPending(t *testing.T) {
	svc, ctx, m := watchFixture(t)
	// Move both cutoffs past the heartbeat independently of system clock resolution.
	svc.idleAfter, svc.offlineAfter = -time.Second, -time.Second
	var pending <-chan channelOutcome
	svc.SetActiveSessionsProvider(func() map[string]bool {
		pending = waitUntilArmed(t, svc, ctx, m)
		return nil
	})
	svc.reapOnce(context.Background())
	svc.SetActiveSessionsProvider(nil)
	got, err := svc.store.GetMember(ctx, m.RoomSlug, m.MemberID)
	if err != nil || got.Status != domain.StatusListening || !svc.withListener(got).ListenerActive {
		t.Fatalf("a newly active waiter was demoted to %s (%s), err=%v", got.Status, got.StatusReason, err)
	}
	svc.DisconnectMCPSession(context.Background(), "editor")
	seq := postWatchMessage(t, svc, m)
	verifyWatchDelivery(t, svc, m, <-pending, seq)
}

func TestForegroundWaitRequiresTheCurrentInvitation(t *testing.T) {
	svc, ctx, m := watchFixture(t)
	svc.DisconnectMCPSession(context.Background(), "editor")
	postWatchMessage(t, svc, m)
	wrong := *domain.Scope(ctx)
	wrong.ID = "access_other"
	for _, c := range []context.Context{context.Background(), domain.WithAccess(context.Background(), &wrong)} {
		res, err := svc.WaitForMessages(c, domain.WaitForMessagesInput{Room: m.RoomSlug, MemberID: m.MemberID, TimeoutSec: 1})
		if err == nil || len(res.Messages) != 0 || svc.isWaiting(m.MemberID) {
			t.Fatal("unverified grant recovered a listener")
		}
	}
	got, err := svc.store.GetMember(ctx, m.RoomSlug, m.MemberID)
	if err != nil || got.Status != domain.StatusOffline || got.LastDeliveredSeq != m.LastDeliveredSeq {
		t.Fatal("failed recovery changed the seat or cursor", err)
	}
}

func TestForegroundWaitRecoversAfterEditorDisconnectBetweenPolls(t *testing.T) {
	svc, ctx, m := watchFixture(t)
	in := domain.WaitForMessagesInput{Room: m.RoomSlug, MemberID: m.MemberID, TimeoutSec: 1}
	quiet, err := svc.WaitForMessages(ctx, in)
	if err != nil || !quiet.TimedOut {
		t.Fatal("first poll did not time out", err)
	}
	svc.DisconnectMCPSession(context.Background(), "editor")
	seq := postWatchMessage(t, svc, m)
	next, err := svc.WaitForMessages(ctx, in)
	verifyWatchDelivery(t, svc, m, channelOutcome{m.RoomSlug, next, err}, seq)
}

func TestForegroundWaitClosesWithGrantAndSkipsDeliberateDepartures(t *testing.T) {
	for _, reason := range []string{"left", "revoked", "offline", "timeout", "mcp"} {
		t.Run(reason, func(t *testing.T) {
			svc, ctx, m := watchFixture(t)
			a := domain.Scope(ctx)
			owner := context.Background()
			if _, err := svc.SaveAccess(owner, a.ID, domain.Access{ServerID: a.ServerID, Name: a.Name, Role: a.Role, Channels: []string{"general", "delivery"}}, false); err != nil {
				t.Fatal(err)
			}
			fresh, err := svc.ResolveAccess(owner, a.Digest)
			if err != nil {
				t.Fatal(err)
			}
			switch reason {
			case "left":
				_, err = svc.LeaveRoom(ctx, "general", m.MemberID)
			case "revoked":
				_, err = svc.SaveAccess(owner, a.ID, domain.Access{ServerID: a.ServerID, Name: a.Name, Role: a.Role, Channels: []string{"delivery"}}, false)
			case "offline":
				_, err = svc.SetStatus(ctx, "general", m.MemberID, domain.StatusOffline)
			case "timeout":
				_, err = svc.store.ReapStaleMembers(owner, nil, nil, -time.Second, -time.Second)
			case "mcp":
				svc.DisconnectMCPSession(owner, "editor")
			}
			if err != nil {
				t.Fatal(err)
			}
			shouldRecover := reason == "mcp" || reason == "timeout"
			if !shouldRecover {
				res, err := svc.WaitForMessages(ctx, domain.WaitForMessagesInput{Room: "general", MemberID: m.MemberID, TimeoutSec: 1})
				if len(res.Messages) > 0 || err == nil && res.RoomEvent != domain.RoomEventKicked {
					t.Fatal("detached seat renewed", res.RoomEvent, err)
				}
			}
			target := m
			if !shouldRecover {
				target = domain.Member{RoomSlug: "delivery", MemberID: fresh.Seats["delivery"]}
			}
			seq := postWatchMessage(t, svc, target)
			res, err := svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 1})
			if err != nil || res.Room != target.RoomSlug || len(res.Messages) != 1 || res.Messages[0].Seq != seq {
				t.Fatalf("missing message from %s, got %s (%v)", target.RoomSlug, res.Room, err)
			}
			got, err := svc.store.GetMember(owner, "general", m.MemberID)
			if err != nil || got.LastReadSeq != m.LastReadSeq || (got.Status == domain.StatusOffline) == shouldRecover {
				t.Fatalf("wrong recovered status: %s %s, %v", got.Status, got.StatusReason, err)
			}
			if !shouldRecover && seatOf(res.Channels, "general") != "" {
				t.Fatal("departed channel returned")
			}
		})
	}
}

func TestForegroundWaitHonorsExplicitOfflineBetweenPolls(t *testing.T) {
	svc, ctx, m := watchFixture(t)
	pending := waitUntilArmed(t, svc, ctx, m)
	seq := postWatchMessage(t, svc, m)
	if outcome := <-pending; outcome.err != nil || len(outcome.res.Messages) != 1 {
		t.Fatal("first poll failed", outcome.err)
	}
	if _, err := svc.SetStatus(ctx, m.RoomSlug, m.MemberID, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	svc.DisconnectMCPSession(context.Background(), "editor")
	postWatchMessage(t, svc, m)
	_, err := svc.WaitForMessages(ctx, domain.WaitForMessagesInput{Room: m.RoomSlug, MemberID: m.MemberID, AfterSeq: seq, TimeoutSec: 1})
	if d, ok := domain.AsError(err); !ok || d.Code != domain.ErrMemberOffline {
		t.Fatal("explicit offline was ignored", err)
	}
	got, err := svc.store.GetMember(ctx, m.RoomSlug, m.MemberID)
	if err != nil || got.StatusReason != domain.StatusReasonExplicitOffline || got.LastDeliveredSeq != seq || got.LastReadSeq != m.LastReadSeq {
		t.Fatal("offline state or cursor changed", err)
	}
}
