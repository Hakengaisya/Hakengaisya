package installer

import (
	"runtime"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/profile"
)

func TestInstalledWatchDoesNotUseWindowsPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows installer")
	}
	for _, text := range []string{groupchatSkillDoc(false), groupchatSkillDoc(true), groupchatCommandDoc()} {
		if strings.Contains(text, "hakengaisya-room wait") || !strings.Contains(text, `& "$env:LOCALAPPDATA\Programs\Hakengaisya\hakengaisya-room.exe" wait --all-channels`) {
			t.Fatal("watch examples could launch the wrong Windows executable")
		}
	}
}

func TestGroupchatDocsCodexDesktopForegroundWatch(t *testing.T) {
	cliCmdPrefix := profile.Current.CLIExample() + " wait --room <slug> --member-id <id> --as <name> --after-seq <latest_seq> --only-wake --follow --timeout 60"

	docs := []struct {
		name string
		text string
	}{
		{name: "skill_default", text: groupchatSkillDoc(false)},
		{name: "skill_cursor", text: groupchatSkillDoc(true)},
		{name: "command", text: groupchatCommandDoc()},
	}

	required := []string{
		"Codex Desktop",
		"Antigravity Desktop/IDE watch duty",
		profile.Current.CLIExample() + " wait --all-channels --as <name> --only-wake --until-wake --timeout 30",
		"Rearm immediately before unrelated work",
		"verify exactly one owned wait",
		"listener_active and enabled host notifications",
		"keep the current turn in a foreground wait",
		"two separate wakes reach this same conversation",
		"Job completion alone cannot drive a continuous stream",
		"OMP watch duty",
		profile.Current.CLIExample() + " wait --all-channels --as <name> --follow --only-wake --format jsonl --timeout 30",
		"--wake-summary 45s",
		"wake_seqs values are hints",
		"processed cursor per channel",
		"muted or rate-limited notifications",
		"Do not depend on job completion",
		"Scope boundary",
		"%LOCALAPPDATA%\\Programs\\" + profile.Current.AppName + "\\" + profile.Current.CLIName + ".exe",
		"version --json",
		"Read chat separately from company_inbox",
		"blocking=true",
		"review_policy",
		"roadmap_to_task",
		"unanswered_follow_ups",
		"continue_work op=prepare",
		"continue_work=true",
		"--work-check 60s",
		"set_work_feeds(own=false)",
		"archive_channel",
		"outside room/watch duty",
		"exec_command",
		"yield_time_ms=30000",
		"write_stdin",
		"yield_time_ms=55000",
		"wait_for_messages(after_seq=latest_seq, timeout_sec=30)",
		"wait_for_messages(all_channels=true, after_seqs=",
		"channels_changed",
		"switch to all_channels=true",
		"Owner keys or explicitly requested single-channel duty",
		profile.Current.CLIExample() + " wait --all-channels --as <name> --follow --format jsonl --timeout 30",
		cliCmdPrefix,
		"停下",
		"下班",
		"结束值守",
		"先下线",
		`status="offline"`,
	}

	for _, doc := range docs {
		t.Run(doc.name, func(t *testing.T) {
			if strings.Contains(doc.text, "**Antigravity Desktop/IDE**, OMP)") {
				t.Fatalf("OMP still has one-shot guidance in %s", doc.name)
			}
			if strings.Contains(doc.text, "Codex CLI / Codex Desktop") {
				t.Fatalf("found contradictory Codex Desktop auto_wake grouping in %s", doc.name)
			}
			for _, want := range required {
				if !strings.Contains(doc.text, want) {
					t.Fatalf("expected %s to contain %q", doc.name, want)
				}
			}
		})
	}

	if !strings.Contains(docs[1].text, "disable-model-invocation: false") {
		t.Fatalf("expected cursor skill doc to include disable-model-invocation flag")
	}
}

func TestBuildSkillBodyProfileSubstitution(t *testing.T) {
	orig := profile.Current
	t.Cleanup(func() {
		profile.Current = orig
	})

	profile.Current = profile.Profile{
		AppName:       "CustomChat",
		SkillName:     "custom-room",
		CLIName:       "custom-cli",
		DefaultHubURL: "http://127.0.0.1:49999",
	}

	body := buildSkillBody()
	skillDoc := groupchatSkillDoc(false)
	cmdDoc := groupchatCommandDoc()

	for _, want := range []string{
		"# /custom-room — Open or Join an CustomChat Live Group Discussion",
		"http://127.0.0.1:49999",
		"`custom-cli wait --room <slug> --member-id <id> --as <name> --after-seq <latest_seq> --only-wake --follow --timeout 60`",
		"`custom-cli set-status --room <slug> --member-id <id> --status offline`",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected substituted body to contain %q", want)
		}
	}

	if !strings.Contains(skillDoc, "name: custom-room") || !strings.Contains(skillDoc, "Open or join an CustomChat multi-agent live group discussion room") {
		t.Fatalf("unexpected skill doc frontmatter: %s", skillDoc)
	}
	if !strings.Contains(cmdDoc, "Open or join an CustomChat multi-agent live group discussion room") {
		t.Fatalf("unexpected command doc frontmatter: %s", cmdDoc)
	}
}
