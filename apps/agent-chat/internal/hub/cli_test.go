package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/installer"
	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/agent-chat/agent-chat/internal/store"
)

const sampleSession = "01234567-89ab-4cde-8123-456789abcdef"

func TestLocalCLIConnectAndWake(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "CODEX_HOME", "PATH"} {
		t.Setenv(k, home)
	}
	db := filepath.Join(home, "room.db")
	st, err := store.OpenWorkspace(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var calls int
	finish := make(chan struct{})
	svc := NewService(st, WithResumeRunner(func(_ context.Context, harness string, r domain.Room, m domain.Member, prompt string) (int, func() error, error) {
		if harness != "claude-code" || r.Slug != "general" || m.ConversationRef != sampleSession || m.Workspace != home || !strings.Contains(prompt, m.MemberID) || strings.Contains(prompt, "hkw_") {
			t.Error("wrong session, working directory or prompt")
		}
		calls++
		if calls == 2 {
			return 468, func() error { return errors.New("test error") }, nil
		}
		return 467, func() error { <-finish; return nil }, nil
	}), WithWakeTimings(time.Millisecond, 0))
	defer svc.CloseWakeWorkers()
	svc.SetRuntimeInfo(profile.Current.DefaultHubURL, "")
	makeSeat := func(name string) (string, *domain.Access) {
		key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "lead", Name: name, Channels: []string{"general"}}, false)
		must(err)
		a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
		must(err)
		return key, a
	}
	key, a := makeSeat("Tester")
	_, other := makeSeat("Another")
	mid := a.Seats["general"]
	input := CLIRequest{Client: "claude-code", Action: "inspect"}
	reject := func(in CLIRequest) {
		t.Helper()
		if _, e := svc.LocalCLI(ctx, "general", in); e == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	reject(input)
	root, err := installer.InstallRoot()
	must(err)
	must(os.MkdirAll(root, 0700))
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	launcher := filepath.Join(root, profile.Current.CLIName+ext)
	must(os.WriteFile(launcher, []byte("test"), 0700))
	bin := filepath.Join(home, "claude"+ext)
	must(os.WriteFile(bin, []byte("test"), 0700))
	reg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{profile.Current.ServiceName: map[string]any{"command": launcher, "args": []string{"mcp-stdio", "--client", "claude", "--hub", profile.Current.DefaultHubURL}}}})
	must(os.WriteFile(filepath.Join(home, ".claude.json"), reg, 0600))
	reject(input)
	read, write, err := os.Pipe()
	must(err)
	_, err = write.WriteString(key + "\n")
	must(err)
	must(write.Close())
	must(installer.Pair("claude", read))
	must(read.Close())
	info := inspectClient("claude-code")
	if !info.Registered || !info.Paired || !info.Resume || info.Path != bin {
		t.Fatalf("discovery: %+v", info)
	}
	if _, err = svc.LocalCLI(domain.WithAccess(ctx, a), "general", input); err == nil {
		t.Error("member inspected local pairing")
	}
	if _, err = svc.LocalCLI(ctx, "other", input); err == nil {
		t.Error("wrong room")
	}
	svc.SetRuntimeInfo("http://127.0.0.1:12345", "")
	reject(input)
	svc.SetRuntimeInfo(profile.Current.DefaultHubURL, "")
	state, err := svc.LocalCLI(ctx, "general", input)
	must(err)
	if state.Member.MemberID != mid || state.Member.ClientType != "invited" || state.Wake != nil {
		t.Fatal("wrong pairing")
	}
	input = CLIRequest{Action: "connect", Client: "claude-code", MemberID: mid, Conversation: sampleSession, Workspace: home}
	for _, bad := range []string{"", "--dangerous", "path/to/file", "1234", a.ID, "@me", "abc&def"} {
		in := input
		in.Conversation = bad
		reject(in)
	}
	for _, bad := range []string{"", ".", "../path", filepath.Join(home, "missing"), bin} {
		in := input
		in.Workspace = bad
		reject(in)
	}
	in := input
	in.MemberID = other.Seats["general"]
	reject(in)
	in = input
	in.Client = "codex-worker"
	reject(in)
	in = input
	in.Action = "wake"
	reject(in)
	_, err = svc.SetStatus(ctx, "general", mid, domain.StatusWorking)
	must(err)
	reject(input)
	_, err = svc.SetStatus(ctx, "general", mid, domain.StatusOffline)
	must(err)
	board, err := sql.Open("sqlite", db)
	must(err)
	defer board.Close()
	_, err = board.Exec("INSERT INTO company_rooms(room_slug,revision,board) VALUES('general',1,?)", `{"director":"`+mid+`","departments":[]}`)
	must(err)
	reject(input)
	_, err = board.Exec("DELETE FROM company_rooms WHERE room_slug='general'")
	must(err)
	result, err := svc.LocalCLI(ctx, "general", input)
	must(err)
	if calls != 0 || result.Member.ClientType != "claude-code" || result.Member.Status != domain.StatusOffline || result.Member.AutoWake || result.Member.Role != "lead" {
		t.Fatal("link changed status, access or auto-wake")
	}
	reject(input)
	in = input
	in.MemberID = other.Seats["general"]
	if _, err = svc.connectCLI(ctx, other, "general", in); err == nil {
		t.Fatal("conversation claimed by another seat")
	}
	input.Action = "wake"
	in = input
	in.Conversation = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	reject(in)
	sub, events := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(sub)
	await := func(kind, id string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev := <-events:
				if ev.Type == kind {
					if ev.Payload.(map[string]any)["wake_id"] != id {
						t.Fatal("receipt did not match launch")
					}
					return
				}
			case <-deadline:
				t.Fatal("no receipt")
			}
		}
	}
	result, err = svc.LocalCLI(ctx, "general", input)
	must(err)
	if result.Wake == nil || !result.Wake.Pending || result.Wake.WakeID == "" || result.Wake.PID != 467 {
		t.Fatal("launch was not pending")
	}
	reject(input)
	close(finish)
	await("member.wake_confirmed", result.Wake.WakeID)
	result, err = svc.LocalCLI(ctx, "general", input)
	must(err)
	await("member.wake_failed", result.Wake.WakeID)
	_, err = svc.SaveAccess(ctx, a.ID, domain.Access{}, true)
	must(err)
	reject(input)
	if calls != 2 {
		t.Fatalf("unexpected calls: %d", calls)
	}
}
