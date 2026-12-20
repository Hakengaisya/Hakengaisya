package hub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func waitForAttempt(t *testing.T, st *store.Store, seq int64, state string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		pending, err := st.PendingWakes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(pending) == 1 && pending[0].Seq == seq && pending[0].State == state {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected notice %d state %q, got %+v", seq, state, pending)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestResumeReceiptAfterRestart(t *testing.T) {
	for _, mode := range []string{"start failure", "exit failure", "interrupted", "silent"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			db := filepath.Join(t.TempDir(), "resume.db")
			const private = "sensitive fixture detail"
			var id string
			expected := store.WakeAttemptFailed
			if mode == "interrupted" {
				expected = store.WakeAttemptRunning
			}
			if mode == "silent" {
				expected = store.WakeAttemptFinished
			}
			t.Run("original", func(t *testing.T) {
				st, err := store.Open(ctx, db)
				if err != nil {
					t.Fatal(err)
				}
				defer st.Close()
				svc := NewService(st, WithWakeTimings(time.Hour, 0), WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
					if mode == "start failure" {
						return 0, nil, errors.New(private)
					}
					return 10, func() error {
						if mode == "exit failure" {
							return errors.New(private)
						}
						return nil
					}, nil
				}))
				defer svc.CloseWakeWorkers()
				joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Reviewer", ClientType: "codex", ConversationRef: "session-1", AutoWake: true})
				if err != nil {
					t.Fatal(err)
				}
				id = joined.Member.MemberID
				m, err := svc.SetStatus(ctx, "general", id, domain.StatusIdle)
				if err != nil {
					t.Fatal(err)
				}
				msg, err := svc.PostHumanMessage(ctx, "general", "Owner", "@Reviewer Check the proof.", domain.KindChat, nil, nil, "", "", nil)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "interrupted" {
					ok, err := st.BeginWakeAttempt(ctx, m, msg.Message.Seq, "wake_interrupted", "", false)
					if !ok || err != nil {
						t.Fatalf("begin %v %v", ok, err)
					}
				} else {
					_, err = svc.launchMemberResume(ctx, joined.Room, m, msg.Message, "auto_wake", false)
					if (err != nil) != (mode == "start failure") {
						t.Fatalf("launch: %v", err)
					}
				}
				waitForAttempt(t, st, 1, expected)
			})
			bytes, err := os.ReadFile(db)
			if err != nil || strings.Contains(string(bytes), private) {
				t.Fatalf("unexpected stored diagnostic: %v", err)
			}
			st, err := store.Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			var launches atomic.Int32
			svc := NewService(st, WithWakeTimings(5*time.Millisecond, 0), WithResumeRunner(func(_ context.Context, _ string, _ domain.Room, m domain.Member, _ string) (int, func() error, error) {
				launches.Add(1)
				return 20, func() error { _, err := st.MarkRead(ctx, "general", m.MemberID, 2); return err }, nil
			}))
			defer svc.CloseWakeWorkers()
			for i := 0; i < 2; i++ {
				if err := svc.RestorePendingWakes(ctx); err != nil {
					t.Fatal(err)
				}
			}
			waitForAttempt(t, st, 1, expected)
			time.Sleep(50 * time.Millisecond)
			if launches.Load() != 0 {
				t.Fatal("restart repeated a previously attempted notice")
			}
			m, err := st.GetMember(ctx, "general", id)
			if err != nil {
				t.Fatal(err)
			}
			if m.LastReadSeq != 0 {
				t.Fatal("a receipt acknowledged the unread notice")
			}
			if _, err := svc.PostHumanMessage(ctx, "general", "Owner", "@Reviewer A new proof.", domain.KindChat, nil, nil, "", "", nil); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				p, err := st.PendingWakes(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if len(p) == 0 && launches.Load() == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("new trigger not delivered once: %+v, %d", p, launches.Load())
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}

func TestResumeAttemptExclusiveAndRetired(t *testing.T) {
	ctx := context.Background()
	for _, change := range []string{"read", "offline", "mute", "unbind", "new notice", "disabled"} {
		t.Run(change, func(t *testing.T) {
			svc, m := workerFixture(t, ":memory:")
			svc.wakeDebounce = time.Hour
			post := func() {
				if _, err := svc.PostHumanMessage(ctx, "general", "Owner", "@Reviewer Please inspect.", domain.KindChat, nil, nil, "", "", nil); err != nil {
					t.Fatal(err)
				}
			}
			post()
			id := m.MemberID
			winners := make(chan string, 8)
			for n := 0; n < 8; n++ {
				go func(n int) {
					tag := fmt.Sprintf("wake_%d", n)
					ok, err := svc.store.BeginWakeAttempt(ctx, m, 1, tag, "", false)
					if err != nil {
						t.Error(err)
					}
					if !ok {
						tag = ""
					}
					winners <- tag
				}(n)
			}
			winner := ""
			for n := 0; n < 8; n++ {
				if id := <-winners; id != "" {
					if winner != "" {
						t.Fatal("multiple launches for one trigger")
					}
					winner = id
				}
			}
			if winner == "" {
				t.Fatal("no winner")
			}
			if ok, err := svc.store.BeginWakeAttempt(ctx, m, 1, "wake_second", "", true); err != nil || ok {
				t.Fatalf("running receipt replaced: %v %v", ok, err)
			}
			if err := svc.store.FinishWakeAttempt(ctx, id, winner, true); err != nil {
				t.Fatal(err)
			}
			if ok, err := svc.store.BeginWakeAttempt(ctx, m, 1, "wake_retry", "other", false); err != nil || ok {
				t.Fatal("unrelated retry claimed receipt")
			}
			if ok, err := svc.store.BeginWakeAttempt(ctx, m, 1, "wake_retry", winner, false); err != nil || !ok {
				t.Fatalf("retry refused: %v %v", ok, err)
			}
			if err := svc.store.FinishWakeAttempt(ctx, id, winner, false); err != nil {
				t.Fatal(err)
			}
			waitForAttempt(t, svc.store, 1, store.WakeAttemptRunning)
			var err error
			switch change {
			case "read":
				_, err = svc.MarkRead(ctx, "general", id, 1)
			case "offline":
				_, err = svc.SetStatus(ctx, "general", id, domain.StatusOffline)
			case "mute":
				_, err = svc.UpdateMember(ctx, "general", id, domain.UpdateMemberInput{Muted: new(true)})
			case "unbind":
				_, _, err = svc.store.UpdateMember(ctx, "general", id, domain.UpdateMemberInput{ConversationRef: new("changed-session")})
			case "disabled":
				_, err = svc.UpdateMember(ctx, "general", id, domain.UpdateMemberInput{AutoWake: new(false)})
			case "new notice":
				post()
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.store.FinishWakeAttempt(ctx, id, "wake_retry", true); err != nil {
				t.Fatal(err)
			}
			if ok, err := svc.store.BeginWakeAttempt(ctx, m, 1, "wake_stale", "", true); err != nil || ok {
				t.Fatalf("retired attempt reused: %v %v", ok, err)
			}
			pending, err := svc.store.PendingWakes(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if change == "new notice" {
				waitForAttempt(t, svc.store, 2, "")
			} else if len(pending) != 0 {
				t.Fatalf("retired attempt still pending: %+v", pending)
			}
		})
	}
}
