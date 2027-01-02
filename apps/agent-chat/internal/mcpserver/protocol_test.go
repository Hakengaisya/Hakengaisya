package mcpserver

import (
	"runtime"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
)

func TestDesktopInstructionsUseInstalledLauncher(t *testing.T) {
	t.Setenv("LOCALAPPDATA", "private machine folder")
	body := InitializeResult("")["instructions"].(string)
	want := profile.Current.CLIName
	if runtime.GOOS == "windows" {
		want = `& "$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe"`
	}
	if !strings.Contains(body, want+" wait --all-channels") || !strings.Contains(body, want+" wait --room") || strings.Contains(body, "private machine folder") {
		t.Fatal("watch guidance must use the portable launcher for both scopes")
	}
	for _, hint := range []string{domain.InvitationWatchHint, domain.EtiquetteHint} {
		if !strings.Contains(hint, want+" wait ") || strings.Contains(hint, "private machine folder") || !strings.Contains(hint, "--follow") {
			t.Fatal("join responses must use the same launcher as initialization")
		}
	}
	if !strings.Contains(body, "--follow") || !strings.Contains(body, "--until-wake exits") || !strings.Contains(body, "--client") {
		t.Fatal("missing pairing, follow or one-shot guidance")
	}
}

func TestInitializeResultInstructionsCodexDesktopWatch(t *testing.T) {
	orig := profile.Current
	t.Cleanup(func() {
		profile.Current = orig
	})

	profile.Current = profile.Profile{
		AppName: "CustomChat",
		CLIName: "custom-cli",
	}

	res := InitializeResult("")
	instr, _ := res["instructions"].(string)
	for _, want := range []string{
		"CustomChat",
		"Codex Desktop",
		"not normal standalone Q&A",
		"wait_for_messages",
		"all_channels=true",
		"after_seqs",
		"channels_changed",
		"custom-cli wait --all-channels",
		"exec_command (custom-cli wait --all-channels --as <name> --follow --format jsonl --timeout 30)",
		"even if you have only one channel",
		"The next --room command is only for owner keys",
		"switch to all_channels=true",
		"write_stdin(chars='', yield_time_ms=55000)",
		"停下",
		"下班",
		"结束值守",
		"先下线",
		"status='offline'",
	} {
		if !strings.Contains(instr, want) {
			t.Fatalf("expected initialize instructions to contain %q, got %q", want, instr)
		}
	}
}

func TestEtiquetteHintCodexDesktopForegroundWatch(t *testing.T) {
	for _, want := range []string{
		"Codex Desktop",
		"normal standalone Q&A",
		"exec_command(yield_time_ms=30000)",
		"write_stdin(session_id, chars='', yield_time_ms=55000)",
		"Start-Sleep -Seconds 10",
		"停下",
		"下班",
		"结束值守",
		"先下线",
		"status='offline'",
	} {
		if !strings.Contains(domain.EtiquetteHint, want) {
			t.Fatalf("expected domain.EtiquetteHint to contain %q", want)
		}
	}
}
