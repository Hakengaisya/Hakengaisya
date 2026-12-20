package hub_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestResumeReceiptFollowsItsWorkNotice(t *testing.T) {
	for _, state := range []struct{ mode, reason string }{
		{"fail", "wake_failed"}, {"interrupted", "wake_interrupted"}, {"silent", "wake_unanswered"},
	} {
		t.Run(state.mode, func(t *testing.T) {
			ctx := context.Background()
			s := newStallHub(t, time.Hour)
			s.status(s.secondCtx, "general", s.secondElsewhere, domain.StatusIdle)
			s.status(s.secondCtx, "delivery", s.secondSeat, domain.StatusIdle)
			if _, err := s.svc.UpdateMember(ctx, "delivery", s.secondSeat, domain.UpdateMemberInput{AutoWake: new(true)}); err != nil {
				t.Fatal(err)
			}
			id, seq := s.assign("report", s.secondSeat)
			m := s.member("delivery", s.secondSeat)
			if ok, err := s.st.BeginWakeAttempt(ctx, m, seq, "wake_before", "", false); err != nil || !ok {
				t.Fatalf("start: %v %v", ok, err)
			}
			if state.mode != "interrupted" {
				if err := s.st.FinishWakeAttempt(ctx, m.MemberID, "wake_before", state.mode == "fail"); err != nil {
					t.Fatal(err)
				}
			} else {
				s.status(s.secondCtx, "delivery", s.secondSeat, domain.StatusWorking)
			}
			db := s.st.Path()
			s.svc.CloseWakeWorkers()
			if err := s.st.Close(); err != nil {
				t.Fatal(err)
			}
			st, err := store.OpenWorkspace(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			var calls atomic.Int32
			svc := hub.NewService(st, hub.WithWakeTimings(5*time.Millisecond, 0), hub.WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
				calls.Add(1)
				return 0, nil, nil
			}))
			defer svc.CloseWakeWorkers()
			if err := svc.RestorePendingWakes(ctx); err != nil {
				t.Fatal(err)
			}
			for _, who := range []context.Context{ctx, s.leadCtx} {
				w := taskWait(t, svc, who, id)
				if w == nil || w.Reason != state.reason || w.Detail != "" || w.On != m.MemberID || w.NoticeSeq != seq || w.Notice != "pending" || w.Next == "" {
					t.Fatalf("recovered notice: %+v", w)
				}
			}
			for _, p := range []bool{true, false} {
				if _, err := svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Paused: &p}); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(50 * time.Millisecond)
			if calls.Load() != 0 {
				t.Fatal("a read or room update repeated the attempt")
			}
			if _, err := svc.MarkRead(ctx, "delivery", s.secondSeat, seq); err != nil {
				t.Fatal(err)
			}
			w := taskWait(t, svc, ctx, id)
			if w == nil || w.Notice != "read" || w.Reason != "read" {
				t.Fatalf("acknowledgement did not retire the receipt: %+v", w)
			}
		})
	}
}
