package sessionlog

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const session = "01234567-89ab-4cde-8123-456789abcdef"

var start = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func at(minutes int) string {
	return start.Add(time.Duration(minutes) * time.Minute).Format("2006-01-02T15:04:05.000Z")
}

func codexLine(minutes int, total, last string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s}}}`, at(minutes), total, last)
}

func tokens(input, cached, output int) string {
	return fmt.Sprintf(`{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d}`, input, cached, output)
}

func claudeLine(minutes int, id, usage string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"content":[{"type":"text","text":"usage"}],"usage":%s}}`, at(minutes), id, usage)
}

func claudeUsage(input, output, read, creation int) string {
	return fmt.Sprintf(`{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}`, input, output, read, creation)
}

func ompLine(minutes int, id, role, usage string) string {
	return fmt.Sprintf(`{"type":"message","id":%q,"timestamp":%q,"message":{"role":%q,"content":%q,"usage":%s}}`, id, at(minutes), role, strings.Repeat("x", 300), usage)
}

func ompUsage(input, output, read, write int, cost float64) string {
	return fmt.Sprintf(`{"input":%d,"output":%d,"cacheRead":%d,"cacheWrite":%d,"cost":{"total":%g}}`, input, output, read, write, cost)
}

func writeLog(t *testing.T, home, rel string, lines ...string) string {
	t.Helper()
	path := filepath.Join(home, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	codexFile  = ".codex/sessions/2026/12/01/rollout-2026-12-01T09-00-00-" + session + ".jsonl"
	claudeFile = ".claude/projects/C--work/" + session + ".jsonl"
	ompFile    = ".omp/agent/sessions/-work/2026-12-01T09-00-00-000Z_" + session + ".jsonl"
)

func TestReadSumsOnlyTheWindowOfEachClientLog(t *testing.T) {
	// A small step forces lines to span several reads.
	defer func(n int) { chunk = n }(chunk)
	chunk = 64
	type files map[string][]string
	cases := []struct {
		name, client string
		files        files
		want         Usage
		cached       int64
		cost         float64
		// outcome is "", "unknown" (nothing to record) or "invalid" (an error).
		outcome string
	}{
		{name: "codex differences of the running total", client: "codex", files: files{".codex/sessions/2026/12/01/rollout-2026-12-01T09-00-00-" + session + "_extra.jsonl": {
			`{"timestamp":"` + at(-30) + `","type":"session_meta","payload":{"id":"` + session + `"}}`,
			codexLine(-20, tokens(60, 10, 5), tokens(60, 10, 5)),
			codexLine(-10, tokens(100, 40, 10), tokens(40, 30, 5)),
			`{"timestamp":"` + at(5) + `","type":"response_item","payload":{"type":"message","content":"the word \"token_count\" in a reply"}}`,
			`{"timestamp":"` + at(6) + `","type":"event_msg","payload":{"type":"token_count","info":null}}`,
			codexLine(10, tokens(300, 200, 30), tokens(200, 160, 20)),
			codexLine(20, tokens(700, 500, 70), tokens(400, 300, 40)),
			codexLine(70, tokens(900, 600, 90), tokens(200, 100, 20)),
		}}, want: Usage{Input: 600, Output: 60}, cached: 460},
		{name: "codex total that was reset", client: "codex", files: files{codexFile: {
			codexLine(-10, tokens(1000, 400, 100), tokens(10, 4, 1)),
			codexLine(10, tokens(50, 20, 5), tokens(50, 20, 5)),
			codexLine(20, tokens(80, 30, 9), tokens(30, 10, 4)),
		}}, want: Usage{Input: 80, Output: 9}, cached: 30},
		{name: "codex reset without the call's own count", client: "codex", files: files{codexFile: {
			codexLine(-10, tokens(1000, 400, 100), tokens(10, 4, 1)),
			codexLine(10, tokens(50, 20, 5), "null"),
		}}, outcome: "invalid"},
		{name: "codex log without a record before the window counts the first call alone", client: "codex", files: files{codexFile: {
			codexLine(10, tokens(1000, 400, 100), tokens(70, 0, 7)),
			codexLine(20, tokens(1080, 460, 108), tokens(80, 60, 8)),
		}}, want: Usage{Input: 150, Output: 15}, cached: 60},
		{name: "codex more cached than input", client: "codex", files: files{codexFile: {
			codexLine(10, tokens(70, 90, 7), tokens(70, 90, 7)),
		}}, outcome: "invalid"},
		{name: "the same session in two files", client: "codex", files: files{
			codexFile: {codexLine(10, tokens(70, 0, 7), tokens(70, 0, 7))},
			".codex/sessions/2026/12/02/rollout-2026-12-02T09-00-00-" + session + ".jsonl": {codexLine(20, tokens(70, 0, 7), tokens(70, 0, 7))},
		}, outcome: "unknown"},
		{name: "claude code counts a repeated message once, at its final line", client: "claude-code", files: files{claudeFile: {
			claudeLine(-5, "msg_before", claudeUsage(9, 9, 9, 9)),
			`{"type":"user","timestamp":"` + at(1) + `","message":{"content":"report your usage"}}`,
			claudeLine(10, "msg_a", claudeUsage(4, 5, 1000, 200)),
			claudeLine(10, "msg_a", claudeUsage(4, 50, 1000, 200)),
			claudeLine(30, "msg_b", claudeUsage(6, 20, 1200, 0)),
			claudeLine(90, "msg_after", claudeUsage(9, 9, 9, 9)),
		}}, want: Usage{Input: 2410, Output: 70}, cached: 2200},
		{name: "claude code without cache figures leaves the cached part unknown", client: "claude-code", files: files{claudeFile: {
			claudeLine(10, "msg_a", `{"input_tokens":40,"output_tokens":5}`),
			claudeLine(20, "msg_b", claudeUsage(6, 20, 1200, 0)),
		}}, want: Usage{Input: 1246, Output: 25}, cached: -1},
		{name: "claude code negative count", client: "claude-code", files: files{claudeFile: {
			claudeLine(10, "msg_a", claudeUsage(-4, 5, 0, 0)),
		}}, outcome: "invalid"},
		{name: "claude code negative part hidden by a larger one", client: "claude-code", files: files{claudeFile: {
			claudeLine(10, "msg_a", claudeUsage(-50, 5, 0, 100)),
		}}, outcome: "invalid"},
		{name: "claude code count written as text", client: "claude-code", files: files{claudeFile: {
			claudeLine(10, "msg_a", `{"input_tokens":"4","output_tokens":5}`),
		}}, outcome: "invalid"},
		{name: "claude code usage without its counts", client: "claude-code", files: files{claudeFile: {
			claudeLine(10, "msg_a", `{}`),
		}}, outcome: "invalid"},
		{name: "omp adds cache reads and writes to input and sums cost", client: "omp", files: files{ompFile: {
			`{"type":"title","title":"usage"}`,
			ompLine(-1, "m0", "assistant", ompUsage(9, 9, 9, 9, 9)),
			ompLine(5, "m1", "user", ompUsage(0, 0, 0, 0, 0)),
			ompLine(10, "m2", "assistant", ompUsage(2, 117, 296039, 1006, 0.08)),
			ompLine(60, "m3", "assistant", ompUsage(2, 3314, 297045, 902, 0.2)),
			ompLine(61, "m4", "assistant", ompUsage(9, 9, 9, 9, 9)),
		}}, want: Usage{Input: 594996, Output: 3431}, cached: 593084, cost: 0.28},
		{name: "omp call without a cost leaves the cost unknown", client: "omp", files: files{ompFile: {
			ompLine(10, "m2", "assistant", ompUsage(2, 117, 1000, 0, 0.08)),
			ompLine(20, "m3", "assistant", `{"input":3,"output":10,"cacheRead":500,"cacheWrite":0}`),
		}}, want: Usage{Input: 1505, Output: 127}, cached: 1500},
		{name: "omp negative part hidden by a larger one", client: "omp", files: files{ompFile: {
			ompLine(10, "m2", "assistant", ompUsage(-50, 117, 0, 100, 0.08)),
		}}, outcome: "invalid"},
		{name: "omp negative cost", client: "omp", files: files{ompFile: {
			ompLine(10, "m2", "assistant", ompUsage(2, 117, 0, 0, -1)),
		}}, outcome: "invalid"},
		{name: "a window with only empty calls", client: "omp", files: files{ompFile: {
			ompLine(10, "m2", "assistant", ompUsage(0, 0, 0, 0, 0)),
		}}, outcome: "unknown"},
		{name: "a window without a usage record", client: "omp", files: files{ompFile: {
			ompLine(-1, "m0", "assistant", ompUsage(9, 9, 9, 9, 9)),
		}}, outcome: "unknown"},
		{name: "another session's file", client: "claude-code", files: files{".claude/projects/C--work/11111111-89ab-4cde-8123-456789abcdef.jsonl": {
			claudeLine(10, "msg_a", claudeUsage(4, 5, 6, 7)),
		}}, outcome: "unknown"},
		{name: "a client without a token log", client: "antigravity", files: files{".gemini/antigravity-cli/" + session + ".jsonl": {
			claudeLine(10, "msg_a", claudeUsage(4, 5, 6, 7)),
		}}, outcome: "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			for rel, lines := range c.files {
				writeLog(t, home, rel, lines...)
			}
			got, found, err := Read(home, c.client, session, start, start.Add(time.Hour))
			if (err != nil) != (c.outcome == "invalid") || found != (c.outcome == "") {
				t.Fatalf("found=%v err=%v, want outcome %q", found, err, c.outcome)
			}
			if c.outcome != "" {
				return
			}
			if got.Input != c.want.Input || got.Output != c.want.Output {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			if (got.Cached == nil) != (c.cached < 0) || got.Cached != nil && *got.Cached != c.cached {
				t.Fatalf("cached %v, want %d", got.Cached, c.cached)
			}
			if (got.Cost != nil) != (c.cost != 0) || got.Cost != nil && (*got.Cost < c.cost-1e-9 || *got.Cost > c.cost+1e-9) {
				t.Fatalf("cost %v, want %v", got.Cost, c.cost)
			}
		})
	}
}

func TestReadStaysInsideTheClientsSessionDirectory(t *testing.T) {
	home := t.TempDir()
	usage := claudeLine(10, "m", claudeUsage(1, 1, 0, 0))
	writeLog(t, home, ".claude/projects/p/notes.jsonl", usage)
	for _, ref := range []string{"*", "notes", "../p/notes", "access_abc", session + "/../notes", ""} {
		if _, found, err := Read(home, "claude-code", ref, start, start.Add(time.Hour)); found || err != nil {
			t.Fatalf("%q was read: found=%v err=%v", ref, found, err)
		}
	}
	// A project directory that is a link, or on Windows a junction, to a directory elsewhere.
	outside := filepath.Dir(writeLog(t, home, "elsewhere/"+session+".jsonl", usage))
	link := filepath.Join(home, ".claude", "projects", "linked")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS != "windows" || exec.Command("cmd", "/c", "mklink", "/J", link, outside).Run() != nil {
			t.Skipf("this account cannot create a link: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(link, session+".jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, found, err := Read(home, "claude-code", session, start, start.Add(time.Hour)); found || err != nil {
		t.Fatalf("a link out of the session directory was followed: found=%v err=%v", found, err)
	}
}
