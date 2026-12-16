package mcpserver

import (
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
)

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
