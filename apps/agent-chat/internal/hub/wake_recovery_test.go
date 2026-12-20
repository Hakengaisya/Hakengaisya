package hub

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestWorkRecoveryActionAndGates(t *testing.T) {
	var board taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[
		{"id":"T1","state":"assigned","worker":"employee"},
		{"id":"T2","state":"review","worker":"employee","reviewer":"lead"},
		{"id":"T3","state":"stopping","worker":"employee"},
		{"id":"T4","state":"review","reviewer":"peer_review","review_policy":{"mode":"cross_review"}},
		{"id":"T5","state":"working","worker":"employee"},
		{"id":"T6","state":"assigned","worker":"employee","dispute":"D1"}]}`), &board); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, entry := range []struct{ job, member, want string }{
		{"T1", "employee", domain.WorkExecute}, {"T1", "lead", ""}, {"T2", "employee", ""}, {"T2", "lead", domain.WorkReview},
		{"T3", "employee", "stop"}, {"T4", "peer_review", ""}, {"T5", "employee", ""}, {"T6", "employee", ""},
	} {
		notices := map[string]store.TaskNotice{entry.job: {Seq: 6, At: now.Add(-time.Minute)}}
		row := store.PendingWake{MemberID: entry.member, Room: "delivery", Seq: 6}
		if got := recoveryRole(&board, notices, row, now); got != entry.want {
			t.Errorf("%s %s: %s", entry.job, entry.member, got)
		}
		if recoveryRole(&board, notices, row, now.Add(-time.Hour)) != "" {
			t.Error("premature retry")
		}
		row.Seq++
		if recoveryRole(&board, notices, row, now) != "" {
			t.Error("notice mismatch")
		}
	}
	svc := NewService(nil, WithWakeTimings(time.Minute, time.Minute))
	defer svc.CloseWakeWorkers()
	const key = "codex:fixture"
	if svc.recoveryBusy(key) {
		t.Fatal("idle session unavailable")
	}
	svc.wakeLastRun[key] = now
	if !svc.recoveryBusy(key) {
		t.Fatal("cooldown")
	}
	delete(svc.wakeLastRun, key)
	svc.wakeInFlight[key] = true
	if !svc.recoveryBusy(key) {
		t.Fatal("in flight")
	}
	delete(svc.wakeInFlight, key)
	svc.wakeConflictRetries[key] = 1
	if !svc.recoveryBusy(key) {
		t.Fatal("backoff")
	}
	delete(svc.wakeConflictRetries, key)
	svc.wakeTimers[key] = time.NewTimer(time.Hour)
	if !svc.recoveryBusy(key) {
		t.Fatal("normal timer")
	}
}

func TestInterruptedWorkerRequiresConfirmedRecovery(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "interrupted.db")
	var id string
	t.Run("before restart", func(t *testing.T) {
		svc, m := workerFixture(t, db)
		svc.wakeDebounce = time.Hour
		id = m.MemberID
		if _, err := svc.PostHumanMessage(ctx, "general", "Owner", "@Reviewer Please inspect", domain.KindChat, nil, nil, "", "", nil); err != nil {
			t.Fatal(err)
		}
		if ok, err := svc.store.BeginWakeAttempt(ctx, m, 1, "wake_before", "", false); err != nil || !ok {
			t.Fatalf("begin: %v %v", ok, err)
		}
	})
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var calls atomic.Int32
	finish := make(chan struct{})
	svc := NewService(st, WithWakeTimings(5*time.Millisecond, 0), WithResumeRunner(func(ctx context.Context, _ string, _ domain.Room, m domain.Member, _ string) (int, func() error, error) {
		calls.Add(1)
		return 1, func() error { <-finish; _, err := st.MarkRead(ctx, "general", id, 1); return err }, nil
	}))
	defer svc.CloseWakeWorkers()
	if err := svc.RestorePendingWakes(ctx); err != nil {
		t.Fatal(err)
	}
	wake := domain.WakeMemberInput{Room: "general", MemberID: id}
	for _, force := range []bool{false, true} {
		wake.Force = force
		res, err := svc.WakeMember(ctx, wake)
		if err != nil || res.UnconfirmedAttempt != "wake_before" || res.Status != "unconfirmed" || calls.Load() != 0 {
			t.Fatalf("blind retry: %+v %v", res, err)
		}
	}
	wake.Force = false
	wake.RetryAttempt = "wrong"
	if _, err := svc.WakeMember(ctx, wake); err == nil {
		t.Fatal("stale retry accepted")
	}
	wake.RetryAttempt = "wake_before"
	if _, err := svc.WakeMember(domain.WithAccess(ctx, &domain.Access{Role: "lead"}), wake); err == nil {
		t.Fatal("non-owner retry accepted")
	}
	if _, err := svc.UpdateRoom(ctx, "general", domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WakeMember(ctx, wake); err == nil {
		t.Fatal("retry in paused channel")
	}
	if _, err := svc.UpdateRoom(ctx, "general", domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.WakeMember(ctx, wake); err != nil || !res.Pending || calls.Load() != 1 {
		t.Fatalf("recovery: %+v %v calls=%d", res, err, calls.Load())
	}
	if res, _ := svc.WakeMember(ctx, wake); res.Pending || res.Woken || calls.Load() != 1 {
		t.Fatal("duplicate confirmed attempt")
	}
	wake.Force = true
	wake.RetryAttempt = ""
	if res, _ := svc.WakeMember(ctx, wake); res.Pending || res.Woken || res.UnconfirmedAttempt != "" || calls.Load() != 1 {
		t.Fatalf("live run was duplicated: %+v", res)
	}
	close(finish)
	waitWakeCondition(t, func() bool {
		m, _ := st.GetMember(ctx, "general", id)
		return m.LastReadSeq == 1 && m.Status == domain.StatusIdle
	})
	wake.Force = false
	wake.RetryAttempt = "wake_before"
	if _, err := svc.WakeMember(ctx, wake); err == nil || calls.Load() != 1 {
		t.Fatal("stale retry started a new turn")
	}
}

func waitWakeCondition(t *testing.T, ok func() bool) {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for !ok() {
		if time.Now().After(until) {
			t.Fatal("expected wake transition did not occur")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestResumeAttemptLateExitAndNewNotice(t *testing.T) {
	for _, rebind := range []bool{false, true} {
		name := "same seat"
		if rebind {
			name = "new binding"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			st, err := store.Open(ctx, ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			var calls atomic.Int32
			a, b := make(chan struct{}), make(chan struct{})
			svc := NewService(st, WithWakeTimings(10*time.Millisecond, 0), WithResumeRunner(func(ctx context.Context, _ string, _ domain.Room, m domain.Member, _ string) (int, func() error, error) {
				n := calls.Add(1)
				return int(n), func() error {
					if n == 1 {
						<-a
						return errors.New("first attempt failed")
					}
					<-b
					_, err := st.MarkRead(ctx, m.RoomSlug, m.MemberID, 2)
					return err
				}, nil
			}))
			defer svc.CloseWakeWorkers()
			join, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Proof", ClientType: "codex", ConversationRef: "binding-a", AutoWake: true})
			if err != nil {
				t.Fatal(err)
			}
			id := join.Member.MemberID
			post := func(content string) {
				t.Helper()
				if _, err := svc.PostHumanMessage(ctx, "general", "Owner", content, domain.KindChat, nil, []string{id}, "", "", nil); err != nil {
					t.Fatal(err)
				}
			}
			idle := func() {
				t.Helper()
				if _, err := svc.SetStatus(ctx, "general", id, domain.StatusIdle); err != nil {
					t.Fatal(err)
				}
			}
			working := func() bool {
				m, err := st.GetMember(ctx, "general", id)
				return err == nil && m.Status == domain.StatusWorking
			}
			idle()
			post("First proof")
			waitWakeCondition(t, func() bool { return calls.Load() == 1 && working() })
			if rebind {
				if _, err := svc.UpdateMember(ctx, "general", id, domain.UpdateMemberInput{ConversationRef: new("binding-b")}); err != nil {
					t.Fatal(err)
				}
				idle()
			}
			post("Second proof")
			if rebind {
				waitWakeCondition(t, func() bool { return calls.Load() == 2 && working() })
			}
			close(a)
			waitWakeCondition(t, func() bool {
				svc.wakeMu.Lock()
				defer svc.wakeMu.Unlock()
				return (!rebind || !svc.wakeInFlight[sessionWakeKey("codex", "binding-a")]) && calls.Load() >= 2
			})
			waitForAttempt(t, st, 2, store.WakeAttemptRunning)
			waitWakeCondition(t, working)
			if calls.Load() != 2 {
				t.Fatalf("unexpected calls: %d", calls.Load())
			}
			close(b)
			waitWakeCondition(t, func() bool {
				m, _ := st.GetMember(ctx, "general", id)
				return m.LastReadSeq == 2 && m.Status == domain.StatusIdle
			})
			time.Sleep(60 * time.Millisecond)
			if calls.Load() != 2 {
				t.Fatal("replayed the failure or lost an acknowledgement")
			}
		})
	}
}
