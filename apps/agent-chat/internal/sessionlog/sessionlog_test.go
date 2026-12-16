package sessionlog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const session = "01234567-89ab-4cde-8123-456789abcdef"

func TestReadSumsOnlyTheWindowOfEachClientLog(t *testing.T) {
	// A small step forces lines to span several reads.
	defer func(n int) { chunk = n }(chunk)
	chunk = 64
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	at := func(minutes int) string {
		return start.Add(time.Duration(minutes) * time.Minute).Format("2006-01-02T15:04:05.000Z")
	}
	codex := func(minutes int, total, last string) string {
		return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s}}}`, at(minutes), total, last)
	}
	tokens := func(input, cached, output int) string {
		return fmt.Sprintf(`{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d}`, input, cached, output)
	}
	claude := func(minutes int, id string, input, output, read, creation int) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"content":[{"type":"text","text":"usage"}],"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`, at(minutes), id, input, output, read, creation)
	}
	omp := func(minutes int, id, role string, input, output, read, write int, cost float64) string {
		return fmt.Sprintf(`{"type":"message","id":%q,"timestamp":%q,"message":{"role":%q,"content":%q,"usage":{"input":%d,"output":%d,"cacheRead":%d,"cacheWrite":%d,"cost":{"total":%g}}}}`, id, at(minutes), role, strings.Repeat("x", 300), input, output, read, write, cost)
	}
	cases := []struct {
		name, client, path string
		lines              []string
		want               Usage
		cost               float64
		missing            bool
	}{
		{name: "codex differences of the running total", client: "codex", path: ".codex/sessions/2026/12/01/rollout-2026-12-01T09-00-00-" + session + "_extra.jsonl", lines: []string{
			`{"timestamp":"` + at(-30) + `","type":"session_meta","payload":{"id":"` + session + `"}}`,
			codex(-20, tokens(60, 10, 5), tokens(60, 10, 5)),
			codex(-10, tokens(100, 40, 10), tokens(40, 30, 5)),
			`{"timestamp":"` + at(5) + `","type":"response_item","payload":{"type":"message","content":"the word \"token_count\" in a reply"}}`,
			`{"timestamp":"` + at(6) + `","type":"event_msg","payload":{"type":"token_count","info":null}}`,
			codex(10, tokens(300, 200, 30), tokens(200, 160, 20)),
			codex(20, tokens(700, 500, 70), tokens(400, 300, 40)),
			codex(70, tokens(900, 600, 90), tokens(200, 100, 20)),
		}, want: Usage{Input: 600, Cached: 460, Output: 60}},
		{name: "codex total that was reset", client: "codex", path: ".codex/sessions/2026/12/01/rollout-2026-12-01T09-00-00-" + session + ".jsonl", lines: []string{
			codex(-10, tokens(1000, 400, 100), tokens(10, 4, 1)),
			codex(10, tokens(50, 20, 5), tokens(50, 20, 5)),
			codex(20, tokens(80, 30, 9), tokens(30, 10, 4)),
		}, want: Usage{Input: 80, Cached: 30, Output: 9}},
		{name: "codex session that began inside the window", client: "codex", path: ".codex/sessions/2026/12/01/rollout-2026-12-01T10-05-00-" + session + ".jsonl", lines: []string{
			codex(10, tokens(70, 0, 7), tokens(70, 0, 7)),
			codex(20, tokens(150, 60, 15), tokens(80, 60, 8)),
		}, want: Usage{Input: 150, Cached: 60, Output: 15}},
		{name: "claude code counts a repeated message once, at its final line", client: "claude-code", path: ".claude/projects/C--work/" + session + ".jsonl", lines: []string{
			claude(-5, "msg_before", 9, 9, 9, 9),
			`{"type":"user","timestamp":"` + at(1) + `","message":{"content":"report your usage"}}`,
			claude(10, "msg_a", 4, 5, 1000, 200),
			claude(10, "msg_a", 4, 50, 1000, 200),
			claude(30, "msg_b", 6, 20, 1200, 0),
			claude(90, "msg_after", 9, 9, 9, 9),
		}, want: Usage{Input: 2410, Cached: 2200, Output: 70}},
		{name: "omp adds cache reads and writes to input and sums cost", client: "omp", path: ".omp/agent/sessions/-work/2026-12-01T09-00-00-000Z_" + session + ".jsonl", lines: []string{
			`{"type":"title","title":"usage"}`,
			omp(-1, "m0", "assistant", 9, 9, 9, 9, 9),
			omp(5, "m1", "user", 0, 0, 0, 0, 0),
			omp(10, "m2", "assistant", 2, 117, 296039, 1006, 0.08),
			omp(60, "m3", "assistant", 2, 3314, 297045, 902, 0.2),
			omp(61, "m4", "assistant", 9, 9, 9, 9, 9),
		}, want: Usage{Input: 594996, Cached: 593084, Output: 3431}, cost: 0.28},
		{name: "a window without a usage record", client: "omp", path: ".omp/agent/sessions/-work/2026-12-01T09-00-00-000Z_" + session + ".jsonl", lines: []string{
			omp(-1, "m0", "assistant", 9, 9, 9, 9, 9),
		}, missing: true},
		{name: "another session's file", client: "claude-code", path: ".claude/projects/C--work/11111111-89ab-4cde-8123-456789abcdef.jsonl", lines: []string{
			claude(10, "msg_a", 4, 5, 6, 7),
		}, missing: true},
		{name: "a client without a token log", client: "antigravity", path: ".gemini/antigravity-cli/" + session + ".jsonl", lines: []string{
			claude(10, "msg_a", 4, 5, 6, 7),
		}, missing: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, filepath.FromSlash(c.path))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(strings.Join(c.lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, found, err := Read(home, c.client, session, start, end)
			if err != nil || found == c.missing {
				t.Fatalf("found=%v err=%v", found, err)
			}
			if c.missing {
				return
			}
			if got.Input != c.want.Input || got.Cached != c.want.Cached || got.Output != c.want.Output {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			if (got.Cost != nil) != (c.cost != 0) || got.Cost != nil && (*got.Cost < c.cost-1e-9 || *got.Cost > c.cost+1e-9) {
				t.Fatalf("cost %v, want %v", got.Cost, c.cost)
			}
		})
	}
}

func TestReadRefusesAReferenceThatIsNotASessionID(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "p")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"assistant","timestamp":"2026-12-01T10:10:00.000Z","message":{"id":"m","usage":{"input_tokens":1,"output_tokens":1}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "notes.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, ref := range []string{"*", "notes", "../p/notes", "access_abc", session + "/../notes", ""} {
		if _, found, err := Read(home, "claude-code", ref, start, start.Add(time.Hour)); found || err != nil {
			t.Fatalf("%q was read: found=%v err=%v", ref, found, err)
		}
	}
}
