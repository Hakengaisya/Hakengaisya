package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

// The helper is an isolated JSONL peer. Tests never launch the installed Codex.
func TestWorkerProtocolPeer(t *testing.T) {
	mode := os.Getenv("AGENTCHAT_TEST_WORKER")
	if mode == "" {
		return
	}
	in := bufio.NewScanner(os.Stdin)
	send := func(s string, args ...any) { fmt.Printf(s+"\n", args...) }
	var turns int
	for in.Scan() {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID string `json:"threadId"`
				Model    string `json:"model"`
				Effort   string `json:"effort"`
			} `json:"params"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil {
			os.Exit(2)
		}
		switch req.Method {
		case "initialize":
			send(`{"id":%d,"result":{}}`, req.ID)
		case "initialized":
		case "thread/start", "thread/resume":
			if mode == "resume" && (req.Method != "thread/resume" || req.Params.ThreadID != "private-worker") {
				os.Exit(3)
			}
			if mode != "resume" && (req.Method != "thread/start" || req.Params.ThreadID != "") {
				os.Exit(4)
			}
			send(`{"id":%d,"result":{"thread":{"id":"private-worker"}}}`, req.ID)
		case "model/list":
			if mode != "catalog" || turns != 1 {
				os.Exit(8)
			}
			send(`{"id":%d,"result":{"data":[{"id":"ignored"},{"id":"available","isDefault":true,"defaultReasoningEffort":"medium"}]}}`, req.ID)
		case "turn/start":
			if req.Params.ThreadID != "private-worker" {
				os.Exit(5)
			}
			turns++
			send(`{"id":%d,"result":{"turn":{"id":"t%d"}}}`, req.ID, turns)
			send(`{"method":"turn/completed","params":{"threadId":"unrelated","turn":{"id":"t%d","status":"failed"}}}`, turns)
			if mode == "hang" {
				continue
			}
			if mode == "eof" {
				os.Exit(0)
			}
			if mode == "catalog" {
				if turns == 1 {
					send(`{"method":"turn/completed","params":{"threadId":"private-worker","turn":{"id":"t1","status":"failed","error":{"message":%q}}}}`, `{"error":{"code":"model_not_found"}}`)
					continue
				}
				if req.Params.Model != "available" || req.Params.Effort != "medium" {
					os.Exit(9)
				}
			}
			send(`{"id":999,"method":"item/commandExecution/requestApproval","params":{}}`)
		case "":
			if req.ID != 999 || len(req.Error) == 0 {
				os.Exit(6)
			}
			status := "completed"
			send(`{"method":"item/completed","params":{"threadId":"private-worker","turnId":"t%d","item":{"type":"agentMessage","phase":"final_answer","text":%q}}}`, turns, `{"seq":0,"reply":""}`)
			if mode == "failed" {
				status = "failed"
			}
			send(`{"method":"turn/completed","params":{"threadId":"private-worker","turn":{"id":"t%d","status":%q}}}`, turns, status)
		default:
			os.Exit(7)
		}
	}
	os.Exit(0)
}

func workerFixture(t *testing.T, db string) (*Service, domain.Member) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, WithWakeTimings(10*time.Millisecond, 0))
	t.Cleanup(func() { svc.CloseWakeWorkers(); st.Close() })
	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Reviewer", ClientType: codexWorkerClient,
		Workspace: filepath.Dir(db), ConversationRef: "desktop-session", AutoWake: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.SetStatus(ctx, "general", joined.Member.MemberID, domain.StatusIdle)
	if err != nil {
		t.Fatal(err)
	}
	return svc, m
}

func attachTestWorker(t *testing.T, s *Service, m domain.Member, mode string) *codexWorker {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerProtocolPeer$")
	cmd.Env = append(os.Environ(), "AGENTCHAT_TEST_WORKER="+mode)
	w, err := startWorker(cmd, m)
	if err != nil {
		t.Fatal(err)
	}
	s.workerMu.Lock()
	s.workers[m.MemberID] = w
	s.workerMu.Unlock()
	return w
}

func TestWorkerReusesPrivateThreadAndResumesAfterRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db := filepath.Join(t.TempDir(), "wake.db")
	for _, mode := range []string{"fresh", "resume"} {
		t.Run(mode, func(t *testing.T) {
			svc, m := workerFixture(t, db)
			w := attachTestWorker(t, svc, m, mode)
			for i := 0; i < 2; i++ {
				pid, wait, err := svc.runCodexWorker(ctx, m, "test", 0)
				if err != nil {
					t.Fatal(err)
				}
				if pid != w.cmd.Process.Pid {
					t.Fatal("unexpected worker replacement")
				}
				if err = wait(); err != nil {
					t.Fatal(err)
				}
			}
			id, err := svc.store.WorkerThread(ctx, m)
			if err != nil || id != "private-worker" || w.requestID != 4 {
				t.Fatalf("id=%q err=%v requests=%d", id, err, w.requestID)
			}
			if _, err = svc.SetStatus(ctx, m.RoomSlug, m.MemberID, domain.StatusOffline); err != nil {
				t.Fatal(err)
			}
			select {
			case <-w.stopped:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}

func TestWorkerFallsBackOnlyOnModelRejection(t *testing.T) {
	svc, m := workerFixture(t, filepath.Join(t.TempDir(), "wake.db"))
	w := attachTestWorker(t, svc, m, "catalog")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		_, wait, err := svc.runCodexWorker(ctx, m, "test", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err = wait(); err != nil {
			t.Fatal(err)
		}
	}
	if w.requestID != 6 || w.model != "available" {
		t.Fatalf("model=%q RPC count=%d", w.model, w.requestID)
	}
}

func TestWorkerFailureAndCancellation(t *testing.T) {
	for _, mode := range []string{"failed", "eof", "hang"} {
		t.Run(mode, func(t *testing.T) {
			svc, m := workerFixture(t, filepath.Join(t.TempDir(), "wake.db"))
			w := attachTestWorker(t, svc, m, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, wait, err := svc.runCodexWorker(ctx, m, "test", 0)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "hang" {
				time.AfterFunc(150*time.Millisecond, cancel)
			}
			if err = wait(); err == nil {
				t.Fatal("failed turn reported success")
			}
			select {
			case <-w.stopped:
			case <-time.After(time.Second):
				t.Fatal("failed process still running")
			}
		})
	}
}

func TestWorkerPendingIsNotConfirmation(t *testing.T) {
	svc, m := workerFixture(t, filepath.Join(t.TempDir(), "wake.db"))
	attachTestWorker(t, svc, m, "fresh")
	sub, events := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(sub)
	res, err := svc.WakeMember(context.Background(), domain.WakeMemberInput{Room: m.RoomSlug, MemberID: m.MemberID})
	if err != nil || !res.Pending || res.Woken {
		t.Fatalf("premature confirmation: %+v %v", res, err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-events:
			if e.Type == "member.wake_failed" {
				t.Fatal(e.Payload)
			}
			if e.Type == "member.wake_confirmed" {
				return
			}
		case <-deadline:
			t.Fatal("no confirmed turn")
		}
	}
}

func TestWorkerUnreadTriggerSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "pending.db")
	var memberID string
	t.Run("queue", func(t *testing.T) {
		svc, m := workerFixture(t, db)
		memberID = m.MemberID
		svc.wakeDebounce = time.Hour
		for _, text := range []string{"@Reviewer one", "@Reviewer two"} {
			if _, err := svc.PostHumanMessage(ctx, "general", "Tester", text, domain.KindChat, nil, nil, "", "", nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.store.MarkRead(ctx, "general", memberID, 1); err != nil {
			t.Fatal(err)
		}
	})
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pending, err := st.PendingWakes(ctx)
	if err != nil || len(pending) != 1 || pending[0].Seq != 2 {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
	var calls int
	svc := NewService(st, WithWakeTimings(5*time.Millisecond, 0), WithResumeRunner(func(_ context.Context, _ string, _ domain.Room, m domain.Member, prompt string) (int, func() error, error) {
		calls++
		return 101, func() error {
			if !strings.Contains(prompt, "trigger seq 2") || m.MemberID != memberID {
				return fmt.Errorf("wrong trigger")
			}
			_, err := st.MarkRead(ctx, "general", memberID, 2)
			return err
		}, nil
	}))
	defer svc.CloseWakeWorkers()
	sub, events := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(sub)
	if err = svc.RestorePendingWakes(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case e := <-events:
			if e.Type == "member.wake_failed" {
				t.Fatal(e.Payload)
			}
			if e.Type == "member.wake_confirmed" {
				p, err := st.PendingWakes(ctx)
				if err != nil || len(p) != 0 || calls != 1 {
					t.Fatalf("pending=%v calls=%d err=%v", p, calls, err)
				}
				return
			}
		case <-deadline:
			t.Fatal("lost trigger across restart")
		}
	}
}
