package hub_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

func lostDispatch(t *testing.T) (*stallHub, string, int64) {
	t.Helper()
	h := newStallHub(t, time.Hour)
	t.Cleanup(h.svc.CloseWakeWorkers)
	if _, err := h.svc.UpdateMember(context.Background(), "delivery", h.secondSeat, domain.UpdateMemberInput{AutoWake: new(true)}); err != nil {
		t.Fatal(err)
	}
	h.status(h.secondCtx, "general", h.secondElsewhere, domain.StatusIdle)
	h.status(h.secondCtx, "delivery", h.secondSeat, domain.StatusIdle)
	id, seq := h.assign("proof", h.secondSeat)
	// Lose the scheduling timer without losing the committed assignment.
	h.svc.CloseWakeWorkers()
	return h, id, seq
}

func recoveryService(t *testing.T, h *stallHub, calls *atomic.Int32) *hub.Service {
	t.Helper()
	svc := hub.NewService(h.st, hub.WithWakeTimings(time.Hour, 0), hub.WithResumeRunner(
		func(_ context.Context, _ string, r domain.Room, m domain.Member, _ string) (int, func() error, error) {
			if r.Slug != "delivery" || m.MemberID != h.secondSeat {
				t.Error("wrong room or employee")
			}
			calls.Add(1)
			return 1, func() error { return nil }, nil
		}))
	svc.SetActiveSessionsProvider(func() map[string]bool { return map[string]bool{} })
	t.Cleanup(svc.CloseWakeWorkers)
	return svc
}

func runRecovery(t *testing.T, svc *hub.Service) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); svc.RunWorkRecovery(ctx, 10*time.Millisecond) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("recovery failed to stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func TestWorkRecoveryClaimsOneLostAssignment(t *testing.T) {
	h, id, seq := lostDispatch(t)
	before := h.member("delivery", h.secondSeat)
	var calls atomic.Int32
	svc := recoveryService(t, h, &calls)
	svc.RunWorkRecovery(context.Background(), 0)
	svc.RunWorkRecovery(h.secondCtx, time.Millisecond)
	if calls.Load() != 0 {
		t.Fatal("recovery unexpectedly enabled")
	}
	var stops []func()
	for range 5 {
		stops = append(stops, runRecovery(t, svc))
	}
	eventually(t, func() bool { return calls.Load() > 0 })
	eventually(t, func() bool {
		rows, err := h.st.PendingWakes(context.Background())
		return err == nil && len(rows) == 1 && rows[0].Seq == seq && rows[0].State == store.WakeAttemptFinished
	})
	for _, stop := range stops {
		stop()
	}
	after := h.member("delivery", h.secondSeat)
	if after.LastReadSeq != before.LastReadSeq || after.LastDeliveredSeq != before.LastDeliveredSeq || h.version(id) != 1 {
		t.Fatal("recovery changed task or cursors")
	}
	svc.CloseWakeWorkers()
	db := h.st.Path()
	if err := h.st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.OpenWorkspace(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	h.st = reopened
	another := recoveryService(t, h, &calls)
	stop := runRecovery(t, another)
	time.Sleep(60 * time.Millisecond)
	stop()
	if calls.Load() != 1 {
		t.Fatalf("got %d launches for one notice", calls.Load())
	}
}

func TestWorkRecoveryWaitsForIdleAndLiveAccess(t *testing.T) {
	h, _, _ := lostDispatch(t)
	ctx := context.Background()
	var calls atomic.Int32
	svc := recoveryService(t, h, &calls)
	h.status(h.secondCtx, "general", h.secondElsewhere, domain.StatusWorking)
	var session atomic.Bool
	session.Store(true)
	svc.SetActiveSessionsProvider(func() map[string]bool { return map[string]bool{"s-second": session.Load()} })
	stop := runRecovery(t, svc)
	check := func(label string) {
		t.Helper()
		time.Sleep(55 * time.Millisecond)
		if calls.Load() != 0 {
			t.Fatalf("unexpected launch during %s", label)
		}
	}
	check("active turn")
	h.status(h.secondCtx, "general", h.secondElsewhere, domain.StatusIdle)
	check("live client")
	if _, err := svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	session.Store(false)
	check("pause")
	if _, err := h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return calls.Load() == 1 })
	stop()
}

func TestWorkRecoveryIgnoresIneligibleNotices(t *testing.T) {
	for _, mode := range []string{"ordinary chat", "delivered", "read", "full", "muted", "offline", "revoked role", "unknown session", "cancelled", "manual only", "failed", "timed shutdown"} {
		t.Run(mode, func(t *testing.T) {
			h, id, seq := lostDispatch(t)
			ctx := context.Background()
			var calls atomic.Int32
			svc := recoveryService(t, h, &calls)
			var err error
			switch mode {
			case "ordinary chat":
				_, err = h.svc.PostHumanMessage(ctx, "delivery", "Owner", "@Second Work request", domain.KindChat, nil, []string{h.secondSeat}, "", "", nil)
			case "delivered":
				_, err = h.st.MarkDelivered(ctx, "delivery", h.secondSeat, seq)
			case "read":
				_, err = h.st.MarkRead(ctx, "delivery", h.secondSeat, seq)
			case "full":
				_, err = h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{MaxAutoTurns: new(1)})
				if err == nil {
					h.post(h.leadCtx, domain.Scope(h.leadCtx), "delivery", "Checking.")
				}
			case "muted":
				_, err = h.svc.UpdateMember(ctx, "delivery", h.secondSeat, domain.UpdateMemberInput{Muted: new(true)})
			case "manual only":
				_, err = h.svc.UpdateMember(ctx, "delivery", h.secondSeat, domain.UpdateMemberInput{AutoWake: new(false)})
			case "offline":
				h.status(h.secondCtx, "delivery", h.secondSeat, domain.StatusOffline)
			case "revoked role":
				roles := []string{domain.WorkReview}
				_, err = h.svc.SaveGroup(ctx, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Review"}, Work: &roles, AccessIDs: []string{domain.Scope(h.secondCtx).ID}}, false)
			case "unknown session":
				svc.SetActiveSessionsProvider(nil)
			case "cancelled":
				h.act(ctx, "", "", map[string]any{"op": "cancel", "id": id, "version": 1})
			case "failed":
				m := h.member("delivery", h.secondSeat)
				ok, e := h.st.BeginWakeAttempt(ctx, m, seq, "former", "", false)
				if e != nil || !ok {
					t.Fatalf("attempt: %v %v", ok, e)
				}
				err = h.st.FinishWakeAttempt(ctx, m.MemberID, "former", true)
			case "timed shutdown":
				svc.CloseWakeWorkers()
			}
			if err != nil {
				t.Fatal(err)
			}
			stop := runRecovery(t, svc)
			time.Sleep(75 * time.Millisecond)
			stop()
			if calls.Load() != 0 {
				t.Fatalf("unexpected launch for %s", mode)
			}
		})
	}
}

func TestWorkRecoveryHonorsAnActiveListener(t *testing.T) {
	h, _, seq := lostDispatch(t)
	var calls atomic.Int32
	svc := recoveryService(t, h, &calls)
	ctx, cancel := context.WithCancel(h.secondCtx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = svc.WaitForMessages(ctx, domain.WaitForMessagesInput{Room: "delivery", MemberID: h.secondSeat, MCPSessionID: "s-second", AfterSeq: seq, TimeoutSec: 3})
	}()
	eventually(t, func() bool { return svc.Broker().ActiveWaiterCount() > 0 })
	stop := runRecovery(t, svc)
	time.Sleep(60 * time.Millisecond)
	stop()
	cancel()
	<-done
	if calls.Load() != 0 {
		t.Fatal("listener was duplicated")
	}
}

func TestWorkRecoveryDoesNotRetryAnUnconfirmedExit(t *testing.T) {
	h, _, _ := lostDispatch(t)
	var calls atomic.Int32
	svc := hub.NewService(h.st, hub.WithWakeTimings(5*time.Millisecond, 0), hub.WithWakeConflictRetry(5*time.Millisecond, 2),
		hub.WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
			calls.Add(1)
			return 1, func() error { return errors.New("thread-store conflict") }, nil
		}))
	svc.SetActiveSessionsProvider(func() map[string]bool { return map[string]bool{} })
	defer svc.CloseWakeWorkers()
	stop := runRecovery(t, svc)
	eventually(t, func() bool {
		rows, err := h.st.PendingWakes(context.Background())
		return err == nil && len(rows) == 1 && rows[0].State == store.WakeAttemptFailed
	})
	time.Sleep(90 * time.Millisecond)
	stop()
	if calls.Load() != 1 {
		t.Fatalf("a recovery run triggered %d launches", calls.Load())
	}
}

func TestWorkRecoveryOnlyResumesTheOutstandingStop(t *testing.T) {
	h, id, _ := lostDispatch(t)
	h.act(h.secondCtx, h.secondSeat, "s-second", map[string]any{"op": "start", "id": id, "version": 1})
	changed := h.act(context.Background(), "", "", map[string]any{"op": "cancel", "id": id, "version": 2})
	h.status(h.secondCtx, "delivery", h.secondSeat, domain.StatusIdle)
	var calls atomic.Int32
	svc := recoveryService(t, h, &calls)
	stop := runRecovery(t, svc)
	eventually(t, func() bool { return calls.Load() == 1 })
	eventually(t, func() bool {
		rows, err := h.st.PendingWakes(context.Background())
		return err == nil && len(rows) == 1 && rows[0].Seq == changed.Receipt.Seq && rows[0].State == store.WakeAttemptFinished
	})
	stop()
	if h.version(id) != 3 {
		t.Fatal("the wake must not acknowledge a stop")
	}
}

func TestWorkRecoveryRechecksBeforeClaim(t *testing.T) {
	h, _, seq := lostDispatch(t)
	ctx := context.Background()
	m := h.member("delivery", h.secondSeat)
	board, err := h.st.Company(ctx, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	claim := func(rev int64) bool {
		ok, err := h.st.ClaimWorkRecovery(ctx, m, seq, rev, domain.WorkExecute, "probe")
		if err != nil {
			t.Error(err)
		}
		return ok
	}
	if claim(board.Revision - 1) {
		t.Fatal("old revision")
	}
	var n atomic.Int32
	var g sync.WaitGroup
	for range 8 {
		g.Add(1)
		go func() {
			defer g.Done()
			if claim(board.Revision) {
				n.Add(1)
			}
		}()
	}
	g.Wait()
	if n.Load() != 1 {
		t.Fatalf("got %d claims", n.Load())
	}
	var calls atomic.Int32
	stop := runRecovery(t, recoveryService(t, h, &calls))
	time.Sleep(50 * time.Millisecond)
	stop()
	if calls.Load() != 0 {
		t.Fatal("unknown result was retried")
	}
}
