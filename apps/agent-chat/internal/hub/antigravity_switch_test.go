package hub

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/installer"
	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/agent-chat/agent-chat/internal/store"
)

func installAgySwitchFixture(t *testing.T, home, key string) {
	t.Helper()
	for _, k := range []string{"LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "PATH"} {
		t.Setenv(k, home)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := installer.InstallRoot()
	must(err)
	must(os.MkdirAll(root, 0700))
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	launcher := filepath.Join(root, profile.Current.CLIName+ext)
	must(os.WriteFile(launcher, []byte("fixture"), 0700))
	must(os.WriteFile(filepath.Join(home, "agy"+ext), []byte("fixture"), 0700))
	config := filepath.Join(home, ".gemini", "config")
	must(os.MkdirAll(config, 0700))
	reg, err := json.Marshal(map[string]any{"mcpServers": map[string]any{profile.Current.ServiceName: map[string]any{
		"command": launcher, "args": []string{"mcp-stdio", "--client", "agy", "--hub", profile.Current.DefaultHubURL},
	}}})
	must(err)
	must(os.WriteFile(filepath.Join(config, "mcp_config.json"), reg, 0600))
	input, output, err := os.Pipe()
	must(err)
	_, err = output.WriteString(key + "\n")
	must(err)
	must(output.Close())
	must(installer.Pair("agy", input))
	must(input.Close())
}

func TestAntigravitySwitchUsesOnlyTheSelectedCLIThread(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(map[bool]string{true: "same", false: "imported"}[same], func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("USERPROFILE", home)
			t.Setenv("HOME", home)
			ctx := context.Background()
			st, err := store.OpenWorkspace(ctx, filepath.Join(home, "room.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			s := NewService(st, WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
				t.Error("binding started an unexpected CLI run")
				return 0, nil, nil
			}))
			defer s.CloseWakeWorkers()
			key, err := s.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "worker", Channels: []string{"general"}, Name: "Editor"}, false)
			if err != nil {
				t.Fatal(err)
			}
			a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
			if err != nil {
				t.Fatal(err)
			}
			installAgySwitchFixture(t, home, key)
			s.SetRuntimeInfo(profile.Current.DefaultHubURL, "")
			id := a.Seats["general"]
			original := "11111111-1111-4111-8111-111111111111"
			target := "22222222-2222-4222-8222-222222222222"
			if same {
				target = original
			}
			stub := func(app, ref string) {
				t.Helper()
				dir := filepath.Join(home, ".gemini", app, "conversations")
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ref+".db"), []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			stub("antigravity", original)
			stub("antigravity-cli", "99999999-9999-4999-8999-999999999999")
			_, err = s.JoinRoom(domain.WithAccess(ctx, a), domain.JoinRoomInput{Room: "general", MemberID: id, AgentName: "Editor", ClientType: "antigravity", ConversationRef: original, Workspace: home})
			if err != nil {
				t.Fatal(err)
			}
			input := CLIRequest{Client: "antigravity", Action: "inspect_switch", MemberID: id, Original: original, Workspace: home}
			call := func(in CLIRequest) (CLIResult, error) { return s.LocalCLI(ctx, "general", in) }
			state, err := call(input)
			if err != nil || state.Switch == nil || state.Switch.State != "import_required" {
				t.Fatalf("missing import state: %v", err)
			}
			input.Action = "switch_cli"
			if _, err = call(input); err == nil {
				t.Fatal("selected the latest conversation")
			}
			stub("antigravity-cli", target)
			input.Conversation = target
			if _, err = call(input); err == nil {
				t.Fatal("active member switched")
			}
			if _, err = s.SetStatus(ctx, "general", id, domain.StatusIdle); err != nil {
				t.Fatal(err)
			}
			if !same {
				if _, err = call(input); err == nil {
					t.Fatal("different ID switched without confirmation")
				}
				input.ConfirmImport = true
			}
			invalid := input
			invalid.Original = "stale"
			if _, err = call(invalid); err == nil {
				t.Fatal("stale member switched")
			}
			invalid = input
			invalid.Conversation = "../wrong"
			if _, err = call(invalid); err == nil {
				t.Fatal("invalid conversation accepted")
			}
			if _, err = s.connectCLI(domain.WithAccess(ctx, a), a, "general", input); err == nil {
				t.Fatal("invited caller switched a seat")
			}
			s.wakeMu.Lock()
			s.wakeInFlight[sessionWakeKey("antigravity", target)] = true
			s.wakeMu.Unlock()
			if _, err = call(input); err == nil {
				t.Fatal("active CLI turn switched")
			}
			s.wakeMu.Lock()
			delete(s.wakeInFlight, sessionWakeKey("antigravity", target))
			s.wakeMu.Unlock()
			switched, err := call(input)
			if err != nil || switched.Switch == nil || switched.Switch.State != "connected" || switched.Member.MemberID != id || switched.Member.ConversationRef != target || switched.Wake != nil {
				t.Fatalf("switch failed: %v", err)
			}
			input.Original = target
			input.Conversation = target
			again, err := call(input)
			if err != nil || again.Switch.State != "connected" {
				t.Fatal("retry failed")
			}
			input.Conversation = original
			if !same {
				if _, err = call(input); err == nil {
					t.Fatal("reverse switch was allowed")
				}
			}
		})
	}
}
