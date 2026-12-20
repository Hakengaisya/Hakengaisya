package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

const testWorkerFolder = "TEST_ROOM_LOCAL_WORKER_DIR"

func init() {
	dir := os.Getenv(testWorkerFolder)
	if dir == "" {
		return
	}
	if os.Getenv("HAKENGAISYA_TOKEN") != "" || os.Getenv("PI_SESSION_ID") != "" || os.Getenv("AGENTCHAT_TOKEN") != "" {
		os.Exit(3)
	}
	prompt, _ := io.ReadAll(os.Stdin)
	if slices.Contains(os.Args, "--input-format") {
		runAgyFixture(dir, prompt)
		os.Exit(0)
	}
	if !strings.Contains(string(prompt), "Return exactly one JSON object") || strings.Contains(string(prompt), "join_code") {
		os.Exit(4)
	}
	seq := 0
	reply := ""
	if slices.Contains(os.Args, "--resume") {
		if !strings.Contains(string(prompt), "Please check") || strings.Contains(string(prompt), "Before activation") {
			os.Exit(5)
		}
		seq = 2
		reply = "Checked"
	}
	raw, _ := json.Marshal(os.Args[1:])
	if os.WriteFile(filepath.Join(dir, fmt.Sprintf("call-%d", seq)), raw, 0600) != nil {
		os.Exit(6)
	}
	if os.Getenv("TEST_ROOM_FAULT") == "wrong" {
		seq++
	}
	if os.Getenv("TEST_ROOM_FAULT") == "bad" {
		fmt.Print("bad")
		os.Exit(0)
	}
	fmt.Printf(`{"seq":%d,"reply":%q}`, seq, reply)
	os.Exit(0)
}

func TestCancelledStartStillOfflinesFailedWorker(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st, err := store.OpenWorkspace(ctx, filepath.Join(t.TempDir(), "agents.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := NewService(st, WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
		cancel()
		return 23, func() error { return fmt.Errorf("test startup failure") }, nil
	}))
	defer svc.CloseWakeWorkers()
	sub, events := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(sub)
	started, err := svc.LocalCLI(ctx, "general", CLIRequest{Action: "start", Client: "omp", Name: "Reader", Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Type != "member.wake_failed" {
				continue
			}
			member, err := st.GetMember(t.Context(), "general", started.Member.MemberID)
			if err != nil || member.Status != domain.StatusOffline {
				t.Fatal("cancelled request left failed worker idle")
			}
			return
		case <-deadline:
			t.Fatal("no failure receipt")
		}
	}
}

func TestNewAgentCommandValidation(t *testing.T) {
	for _, in := range []CLIRequest{
		{Client: "codex", Model: "--unsafe"}, {Client: "omp", Model: "x y"}, {Client: "omp", Effort: "--foo"},
		{Client: "claude-code", Effort: "off"}, {Client: "codex", Effort: "max"}, {Client: "omp", Conversation: "previous"},
		{Client: "claude-code", MemberID: "existing"}, {Client: "antigravity", Conversation: "existing"}, {Client: "antigravity", Effort: "auto"}, {Client: "unknown"},
	} {
		if _, _, err := agentOptions(in); err == nil {
			t.Fatal("accepted invalid start settings")
		}
	}
}

func TestNewLocalWorkerLifecycle(t *testing.T) {
	for _, client := range []string{"omp", "claude-code", "antigravity"} {
		t.Run(client, func(t *testing.T) {
			dir := t.TempDir()
			_, bin, _ := SupportsAutoResume(client)
			if runtime.GOOS == "windows" {
				bin += ".exe"
			}
			self, err := os.ReadFile(os.Args[0])
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, bin), self, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			t.Setenv(testWorkerFolder, dir)
			t.Setenv("HAKENGAISYA_TOKEN", "test-only")
			t.Setenv("AGENTCHAT_TOKEN", "test-only")
			t.Setenv("PI_SESSION_ID", "parent")
			ctx := context.Background()
			db := filepath.Join(dir, "hub.db")
			var svc *Service
			var events <-chan domain.WSEvent
			open := func() {
				st, err := store.OpenWorkspace(ctx, db)
				if err != nil {
					t.Fatal(err)
				}
				svc = NewService(st, WithWakeTimings(15*time.Millisecond, 0))
				_, events = svc.Broker().SubscribeEvents()
			}
			closeHub := func() { svc.CloseWakeWorkers(); svc.store.Close() }
			open()
			defer closeHub()
			await := func(kind string) map[string]any {
				t.Helper()
				timeout := time.After(20 * time.Second)
				for {
					select {
					case evt := <-events:
						if evt.Type == kind {
							return evt.Payload.(map[string]any)
						}
						if evt.Type == "member.wake_failed" {
							t.Fatalf("unexpected failure: %v", evt.Payload)
						}
					case <-timeout:
						t.Fatal("missing receipt")
					}
				}
			}
			post := func(text string) {
				t.Helper()
				if _, err := svc.PostHumanMessage(ctx, "general", "Owner", text, domain.KindChat, nil, nil, "", "", nil); err != nil {
					t.Fatal(err)
				}
			}
			post("Before activation")
			in := CLIRequest{Action: "start", Client: client, Name: "Reader", Model: "provider/sample-2", Effort: "high", Workspace: dir}
			if _, err := svc.LocalCLI(domain.WithAccess(ctx, &domain.Access{}), "general", in); err == nil {
				t.Fatal("member started a local agent")
			}
			started, err := svc.LocalCLI(ctx, "general", in)
			if err != nil {
				t.Fatal(err)
			}
			if started.Wake == nil || !started.Wake.Pending || started.Wake.Woken || started.Member.LastReadSeq != 1 || !started.Member.AutoWake || !sessionUUID.MatchString(started.Member.ConversationRef) {
				t.Fatal("invalid worker creation")
			}
			if _, err = svc.LocalCLI(ctx, "general", in); err == nil {
				t.Fatal("reused seat on duplicate submission")
			}
			if ev := await("member.wake_confirmed"); ev["wake_id"] != started.Wake.WakeID {
				t.Fatal("wrong receipt")
			}
			if _, err = svc.UpdateMember(ctx, "general", started.Member.MemberID, domain.UpdateMemberInput{Workspace: new(dir + "x")}); err == nil {
				t.Fatal("changed a dedicated session")
			}
			if client == "antigravity" {
				if thread, err := svc.store.WorkerThread(ctx, started.Member); err != nil || thread != agyTestID || thread == started.Member.ConversationRef {
					t.Fatal("expected a private CLI-issued session")
				}
			}
			closeHub()
			open()
			post("Please check")
			await("member.wake_confirmed")
			messages, err := svc.store.ReadMessages(ctx, domain.ReadMessagesInput{Room: "general", AfterSeq: 2, Limit: 5})
			if err != nil || len(messages.Messages) != 1 || messages.Messages[0].Content != "Checked" || messages.Messages[0].MemberID != started.Member.MemberID {
				t.Fatalf("missing member reply: %v", err)
			}
			for _, seq := range []int{0, 2} {
				b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("call-%d", seq)))
				var args []string
				if err != nil || json.Unmarshal(b, &args) != nil {
					t.Fatal("missing args")
				}
				if client == "antigravity" {
					saved := ""
					if seq != 0 {
						saved = agyTestID
					}
					if !slices.Equal(args, agyChatArgs(store.AgentOptions{Model: in.Model, Effort: in.Effort}, saved)) || slices.Contains(args, started.Member.ConversationRef) {
						t.Fatal("unexpected agy arguments")
					}
					continue
				}
				expected := agentArgs(started.Member, store.AgentOptions{Model: in.Model, Effort: in.Effort}, seq == 0)
				if !slices.Equal(args, expected) || !slices.Contains(args, in.Model) || !slices.Contains(args, in.Effort) || !slices.Contains(args, started.Member.ConversationRef) {
					t.Fatal("agent options were lost")
				}
				if client == "omp" && (!slices.Contains(args, "--no-tools") || !slices.Contains(args, "--thinking")) {
					t.Fatal("unexpected OMP flags")
				}
				if client == "claude-code" && (!slices.Contains(args, "--strict-mcp-config") || !slices.Contains(args, "--effort")) {
					t.Fatal("unexpected Claude flags")
				}
			}
			faults := []string{"bad", "wrong"}
			if client == "antigravity" {
				faults = append(faults, "denied", "unexpected-id", "missing-init", "oversize")
			}
			for _, fault := range faults {
				t.Setenv("TEST_ROOM_FAULT", fault)
				in.Name = "Failed-" + fault
				failed, err := svc.LocalCLI(ctx, "general", in)
				if err != nil {
					t.Fatal(err)
				}
				if ev := await("member.wake_failed"); ev["wake_id"] != failed.Wake.WakeID {
					t.Fatal("wrong failure receipt")
				}
				m, err := svc.store.GetMember(ctx, "general", failed.Member.MemberID)
				if err != nil || m.Status != domain.StatusOffline {
					t.Fatal("failed agent remained eligible for launches")
				}
				if id, err := svc.store.WorkerThread(ctx, m); err != nil || id != "" {
					t.Fatal("unverified response bound a thread")
				}
			}
		})
	}
}
