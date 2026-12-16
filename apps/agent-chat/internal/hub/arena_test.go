package hub_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type arenaTestBoard struct {
	Jobs []struct {
		ID        string `json:"id"`
		Version   int    `json:"version"`
		State     string `json:"state"`
		Dispute   string `json:"dispute"`
		Workspace struct {
			PathKey string `json:"path_key"`
		} `json:"workspace"`
	} `json:"jobs"`
	Disputes []struct {
		ID     string `json:"id"`
		Phase  string `json:"phase"`
		Claims []struct {
			Proposal string `json:"proposal"`
			Status   string `json:"status"`
		} `json:"claims"`
		Runs []struct {
			Status string `json:"status"`
		} `json:"runs"`
	} `json:"disputes"`
}

func arenaGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Arena", "-c", "user.email=arena@example.invalid"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// waitFor polls a background result. The arena worker runs real processes in its own goroutine
// and publishes no event a test could await, so a bounded poll is the only signal.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestDisputeOpenMatchesFetchRemotesWithSpacesAndRefusesUncheckedCommits(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	ctx := context.Background()
	h := newChannelHub(t)
	repo := filepath.Join(t.TempDir(), "live")
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	arenaGit(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	base := arenaGit(t, repo, "rev-parse", "HEAD")
	spaced := "file:///C:/My Repos/app"
	arenaGit(t, repo, "remote", "add", "origin", spaced)
	arenaGit(t, repo, "remote", "add", "mirror", "https://example.invalid/mirror.git")
	arenaGit(t, repo, "remote", "set-url", "--push", "mirror", "https://example.invalid/push-only.git")
	if _, err := h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Workspace: &repo}); err != nil {
		t.Fatal(err)
	}
	open := func(repository, commit string) error {
		body, _ := json.Marshal(map[string]any{
			"op": "dispute_open", "title": "Digest", "acceptance": "Pick the faster digest",
			"base":   map[string]any{"repository": repository, "commit": commit},
			"checks": map[string]any{"pass": map[string]any{"argv": []string{"node", "-e", "0"}, "description": "Runs"}},
		})
		_, err := h.svc.CompanyAction(ctx, "delivery", "", "", true, body)
		return err
	}
	if err := open(spaced, "--output=x"); err == nil || !strings.Contains(err.Error(), "lowercase commit hash") {
		t.Fatalf("an option-like commit reached Git: %v", err)
	}
	if err := open("https://example.invalid/push-only", base); err == nil || !strings.Contains(err.Error(), "no remote named") {
		t.Fatalf("a push-only URL counted as the base repository: %v", err)
	}
	// Past the preflight the policy rejects the payload for its own reasons (no project, no
	// proposals); a remote mismatch would have stopped it before that.
	if err := open(spaced, base); err == nil || strings.Contains(err.Error(), "no remote named") || strings.Contains(err.Error(), "base commit") {
		t.Fatalf("a fetch URL with spaces was not recognised: %v", err)
	}
}

func TestDisputeChecksRunInProposalWorktreesAndOnlyTheHubRecordsThem(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	ctx := context.Background()
	h := newChannelHub(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "live")
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "check.js"), []byte("console.log('METRIC ops=7')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	arenaGit(t, repo, "add", ".")
	arenaGit(t, repo, "commit", "-q", "-m", "base")
	arenaGit(t, repo, "remote", "add", "origin", "https://example.invalid/app.git")
	base := arenaGit(t, repo, "rev-parse", "HEAD")

	open := map[string]any{
		"op": "dispute_open", "title": "Digest", "acceptance": "Pick the faster digest", "writes": []string{"src"},
		"base":   map[string]any{"repository": "https://example.invalid/app", "commit": base},
		"checks": map[string]any{"pass": map[string]any{"argv": []string{"node", "check.js"}, "description": "Throughput", "metric": "ops"}, "fail": map[string]any{"argv": []string{"node", "-e", "process.exit(2)"}, "description": "Fails"}},
	}
	body, _ := json.Marshal(open)
	if _, err := h.svc.CompanyAction(ctx, "delivery", "", "", true, body); err == nil || !strings.Contains(err.Error(), "Bind this channel") {
		t.Fatalf("a dispute opened without a bound checkout: %v", err)
	}
	if _, err := h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Workspace: &repo}); err != nil {
		t.Fatal(err)
	}

	ctxA, a := h.grant("", "Alpha", "lead", "delivery")
	ctxB, b := h.grant("", "Beta", "lead", "delivery")
	for _, j := range []struct {
		ctx           context.Context
		name, session string
	}{{ctxA, "Alpha", "s-a"}, {ctxB, "Beta", "s-b"}} {
		if _, err := h.svc.JoinRoom(j.ctx, domain.JoinRoomInput{Room: "delivery", AgentName: j.name, MCPSessionID: j.session}); err != nil {
			t.Fatal(err)
		}
	}
	seatA, seatB := a.Seats["delivery"], b.Seats["delivery"]
	act := func(ctx context.Context, seat, session string, change map[string]any) error {
		body, _ := json.Marshal(change)
		_, err := h.svc.CompanyAction(ctx, "delivery", seat, session, seat == "", body)
		return err
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(act(ctx, "", "", map[string]any{"op": "open", "title": "Payments", "member": seatA}))
	must(act(ctx, "", "", map[string]any{"op": "department", "title": "Alpha", "member": seatA, "capacity": 1}))
	must(act(ctx, "", "", map[string]any{"op": "department", "title": "Beta", "member": seatB, "capacity": 1}))
	open["proposals"] = []map[string]any{{"department": "D2", "title": "a", "worker": seatA}, {"department": "D3", "title": "b", "worker": seatB}}
	must(act(ctx, "", "", open))

	board := func() arenaTestBoard {
		t.Helper()
		view, err := h.svc.CompanyBoard(ctx, "delivery")
		if err != nil {
			t.Fatal(err)
		}
		var b arenaTestBoard
		if err := json.Unmarshal(view.Board, &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	root := filepath.Join(dir, ".hakengaisya-arena", "delivery")
	jobs := map[string]string{}
	for _, j := range board().Jobs {
		if j.Dispute != "" {
			jobs[j.ID] = j.Workspace.PathKey
		}
	}
	if len(jobs) != 2 {
		t.Fatalf("expected two proposal jobs, got %v", jobs)
	}
	waitFor(t, "both worktrees", func() bool {
		for _, key := range jobs {
			if _, err := os.Stat(filepath.Join(root, key, "check.js")); err != nil {
				return false
			}
		}
		return true
	})

	b0 := board()
	disputeID := b0.Disputes[0].ID
	ids := []string{}
	for _, j := range b0.Jobs {
		if j.Dispute == disputeID {
			ids = append(ids, j.ID)
		}
	}
	alpha, beta := ids[0], ids[1]
	version := func(id string) int {
		for _, j := range board().Jobs {
			if j.ID == id {
				return j.Version
			}
		}
		return 0
	}
	must(act(ctxA, seatA, "s-a", map[string]any{"op": "start", "id": alpha, "version": version(alpha)}))
	must(act(ctxB, seatB, "s-b", map[string]any{"op": "start", "id": beta, "version": version(beta)}))

	inbox, err := h.svc.CompanyInbox(ctxA, "delivery", seatA, "s-a")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.ToSlash(filepath.Join(root, jobs[alpha]))
	if !strings.Contains(string(inbox), `"action":"dispute_submit"`) || !strings.Contains(string(inbox), want) {
		t.Fatalf("the inbox does not point the worker at its worktree %s: %s", want, inbox)
	}

	// Alpha changes only its write scope. Beta rewrites the owner's check script to grade itself.
	commitIn := func(key, file, content string) string {
		t.Helper()
		wt := filepath.Join(root, key)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(wt, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		arenaGit(t, wt, "add", ".")
		arenaGit(t, wt, "commit", "-q", "-m", file)
		return arenaGit(t, wt, "rev-parse", "HEAD")
	}
	alphaCommit := commitIn(jobs[alpha], "src/digest.js", "module.exports = 1;\n")
	betaCommit := commitIn(jobs[beta], "check.js", "console.log('METRIC ops=99')\n")
	must(act(ctxA, seatA, "s-a", map[string]any{"op": "dispute_submit", "dispute": disputeID, "id": alpha, "commit": alphaCommit,
		"claims": []map[string]any{
			{"text": "Fast", "check": "pass", "expect": map[string]any{"metric": "ops", "op": ">=", "value": 7}},
			{"text": "Passes", "check": "fail", "expect": map[string]any{"exit": 0}},
		}}))
	must(act(ctxB, seatB, "s-b", map[string]any{"op": "dispute_submit", "dispute": disputeID, "id": beta, "commit": betaCommit,
		"claims": []map[string]any{{"text": "Faster", "check": "pass", "expect": map[string]any{"metric": "ops", "op": ">=", "value": 7}}}}))

	// An invited seat can never record a result, even for its own proposal.
	forged := map[string]any{"op": "dispute_check_result", "dispute": disputeID, "run": "R1",
		"observed": map[string]any{"exit": 0, "timed_out": false, "stdout_sha256": strings.Repeat("0", 64), "duration_ms": 1}}
	if err := act(ctxA, seatA, "s-a", forged); err == nil {
		t.Fatal("an invited seat recorded a check result")
	}

	waitFor(t, "runner results", func() bool {
		for _, r := range board().Disputes[0].Runs {
			if r.Status == "pending" {
				return false
			}
		}
		return true
	})
	d := board().Disputes[0]
	got := map[string][]string{}
	for _, c := range d.Claims {
		got[c.Proposal] = append(got[c.Proposal], c.Status)
	}
	if !slices.Equal(got[alpha], []string{"supported", "refuted"}) || !slices.Equal(got[beta], []string{"unverified"}) || d.Phase != "rebut" {
		t.Fatalf("unexpected claims %v in phase %s", got, d.Phase)
	}
	found, err := h.svc.SearchMessages(ctx, domain.SearchMessagesInput{Room: "delivery", Query: "outside the write scope: check.js"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Messages) != 1 {
		t.Fatalf("the runner did not name the out-of-scope file once: %+v", found.Messages)
	}
	// Run results come from the Hub's runner, not from the owner, so an agent's human guard holds.
	read, err := h.svc.ReadMessages(ctx, domain.ReadMessagesInput{Room: "delivery", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var firstResult int64
	for _, m := range read.Messages {
		if strings.Contains(m.Content, " on "+alpha+"@") || strings.Contains(m.Content, " on "+beta+"@") {
			if m.MemberID != "runner_delivery" || m.AuthorIsHuman || m.AuthorName != "Check runner" {
				t.Fatalf("a run result is not authored by the check runner: %+v", m)
			}
			if firstResult == 0 {
				firstResult = m.Seq
			}
		}
	}
	if firstResult == 0 {
		t.Fatal("no run result message")
	}
	before := firstResult - 1
	posted, err := h.svc.PostMessage(ctxA, domain.PostMessageInput{Room: "delivery", MemberID: seatA, Content: "Reviewing the runs",
		ExpectedLastSeq: &before, AbortIfHuman: true})
	if err != nil || !posted.Posted || posted.HasHumanInterjection {
		t.Fatalf("run results counted as the owner interjecting: %+v %v", posted, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".logs")); err != nil {
		t.Fatalf("missing runner logs: %v", err)
	}
}
