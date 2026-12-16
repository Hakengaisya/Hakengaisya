package hub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/installer"
)

// Adversarial mode (D11, docs/adversarial-mode.md). The Hub prepares proposal worktrees and runs
// one owner-defined check at a time through the bundled runner, outside the policy process and
// the write lock, then records each observation as the owner-side runner. Invitation keys never
// reach this path.

type arenaState struct {
	mu     sync.Mutex
	active map[string]bool
	again  map[string]bool
	// Work that failed once is reported once and not retried until the Hub restarts.
	failed map[string]bool
}

type arenaPrepare struct {
	PathKey string `json:"path_key"`
	Branch  string `json:"branch"`
	Base    string `json:"base"`
}

type arenaRun struct {
	Run      string   `json:"run"`
	PathKey  string   `json:"path_key"`
	Commit   string   `json:"commit"`
	Base     string   `json:"base"`
	Writes   []string `json:"writes"`
	Argv     []string `json:"argv"`
	TimeoutS int      `json:"timeout_s"`
	dispute  string
}

type arenaResult struct {
	Prepared []struct {
		PathKey string `json:"path_key"`
		Error   string `json:"error"`
	} `json:"prepared"`
	Result *struct {
		Run      string          `json:"run"`
		Observed json.RawMessage `json:"observed"`
		Note     string          `json:"note"`
	} `json:"result"`
	Error string `json:"error"`
}

type arenaBoard struct {
	Jobs []struct {
		ID        string   `json:"id"`
		State     string   `json:"state"`
		Dispute   string   `json:"dispute"`
		Writes    []string `json:"writes"`
		Workspace *struct {
			Branch  string `json:"branch"`
			PathKey string `json:"path_key"`
		} `json:"workspace"`
	} `json:"jobs"`
	Disputes []struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Base  struct {
			Commit string `json:"commit"`
		} `json:"base"`
		Checks map[string]struct {
			Argv     []string `json:"argv"`
			TimeoutS int      `json:"timeout_s"`
		} `json:"checks"`
		Runs []struct {
			ID     string `json:"id"`
			Job    string `json:"job"`
			Commit string `json:"commit"`
			Check  string `json:"check"`
			Status string `json:"status"`
		} `json:"runs"`
	} `json:"disputes"`
}

// arenaRoot places a room's proposal worktrees next to the bound checkout, never inside it.
func arenaRoot(room domain.Room) (repo, root string, ok bool) {
	if strings.TrimSpace(room.Workspace) == "" {
		return "", "", false
	}
	repo = filepath.Clean(room.Workspace)
	return repo, filepath.Join(filepath.Dir(repo), ".hakengaisya-arena", room.Slug), true
}

// nextArenaWork lists missing worktrees of argued disputes and the first pending check.
func nextArenaWork(board json.RawMessage, root string, failed func(string) bool) ([]arenaPrepare, *arenaRun, error) {
	if !bytes.Contains(board, []byte(`"disputes"`)) {
		return nil, nil, nil
	}
	var b arenaBoard
	if err := json.Unmarshal(board, &b); err != nil {
		return nil, nil, err
	}
	keys := map[string]string{}
	writes := map[string][]string{}
	var prepare []arenaPrepare
	var run *arenaRun
	for _, d := range b.Disputes {
		if d.State != "arguing" {
			continue
		}
		for _, j := range b.Jobs {
			if j.Dispute != d.ID || j.Workspace == nil {
				continue
			}
			keys[j.ID] = j.Workspace.PathKey
			writes[j.ID] = j.Writes
			if j.State == "cancelled" || j.State == "accepted" || failed("prepare/"+j.Workspace.PathKey) {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, j.Workspace.PathKey)); os.IsNotExist(err) {
				prepare = append(prepare, arenaPrepare{PathKey: j.Workspace.PathKey, Branch: j.Workspace.Branch, Base: d.Base.Commit})
			}
		}
		for _, r := range d.Runs {
			if run != nil || r.Status != "pending" || failed("run/"+d.ID+"/"+r.ID) {
				continue
			}
			spec, ok := d.Checks[r.Check]
			if !ok || keys[r.Job] == "" {
				continue
			}
			// A nil scope would marshal as null; an empty one means every change is out of scope.
			scope := append([]string{}, writes[r.Job]...)
			run = &arenaRun{Run: r.ID, PathKey: keys[r.Job], Commit: r.Commit, Base: d.Base.Commit, Writes: scope, Argv: spec.Argv, TimeoutS: spec.TimeoutS, dispute: d.ID}
		}
	}
	return prepare, run, nil
}

func applyArenaRunner(ctx context.Context, request map[string]any, timeout time.Duration) (arenaResult, error) {
	var result arenaResult
	bundle, err := roomPolicy.ReadFile("policy/arena-runner.cjs")
	if err != nil {
		return result, fmt.Errorf("missing arena runner, run npm run company:build")
	}
	data, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	child, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	node, err := installer.PolicyRuntime()
	if err != nil {
		return result, fmt.Errorf("locate arena runtime: %w", err)
	}
	cmd := exec.CommandContext(child, node, "--input-type=commonjs", "-")
	hideWindowAttr(cmd)
	cmd.Env = arenaEnvironment()
	var code bytes.Buffer
	code.WriteString("globalThis.arenaRequest = JSON.parse(Buffer.from('")
	code.WriteString(base64.StdEncoding.EncodeToString(data))
	code.WriteString("','base64').toString('utf8'));\n")
	code.Write(bundle)
	cmd.Stdin = &code
	out, err := cmd.Output()
	if err != nil {
		return result, fmt.Errorf("arena runner failed: %w", err)
	}
	if err = json.Unmarshal(out, &result); err != nil {
		return result, err
	}
	if result.Error != "" {
		return result, fmt.Errorf("arena runner: %s", result.Error)
	}
	return result, nil
}

// kickArena starts the room's arena worker unless one is already running; a running worker
// takes another pass after its current step.
func (s *Service) kickArena(slug string) {
	s.arena.mu.Lock()
	defer s.arena.mu.Unlock()
	if s.arena.active == nil {
		s.arena.active, s.arena.again, s.arena.failed = map[string]bool{}, map[string]bool{}, map[string]bool{}
	}
	if s.arena.active[slug] {
		s.arena.again[slug] = true
		return
	}
	s.arena.active[slug] = true
	go s.arenaLoop(slug)
}

func (s *Service) arenaLoop(slug string) {
	ctx := context.Background()
	for {
		progressed := s.arenaStep(ctx, slug)
		s.arena.mu.Lock()
		if !progressed && !s.arena.again[slug] {
			delete(s.arena.active, slug)
			s.arena.mu.Unlock()
			return
		}
		s.arena.again[slug] = false
		s.arena.mu.Unlock()
	}
}

func (s *Service) arenaFailed(key string) bool {
	s.arena.mu.Lock()
	defer s.arena.mu.Unlock()
	return s.arena.failed[key]
}

// arenaStep prepares missing worktrees and runs at most one check. It reports whether it did work.
func (s *Service) arenaStep(ctx context.Context, slug string) bool {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil || room.Archived {
		return false
	}
	repo, root, ok := arenaRoot(room)
	if !ok {
		return false
	}
	view, err := s.store.Company(ctx, slug)
	if err != nil {
		return false
	}
	failed := func(key string) bool { return s.arenaFailed(slug + "/" + key) }
	prepare, run, err := nextArenaWork(view.Board, root, failed)
	if err != nil || (len(prepare) == 0 && run == nil) {
		return false
	}
	request := map[string]any{"repo": repo, "root": root, "prepare": prepare}
	timeout := 5 * time.Minute
	if run != nil {
		request["run"] = run
		timeout += time.Duration(run.TimeoutS) * time.Second
	}
	result, err := applyArenaRunner(ctx, request, timeout)
	if err != nil {
		if run != nil {
			s.markArenaFailed(slug + "/run/" + run.dispute + "/" + run.Run)
			s.arenaNote(ctx, slug, run.dispute, fmt.Sprintf("%s could not run: %v", run.Run, err))
		}
		for _, p := range prepare {
			s.markArenaFailed(slug + "/prepare/" + p.PathKey)
			s.arenaNote(ctx, slug, disputeOfKey(p.PathKey), fmt.Sprintf("worktree %s could not be prepared: %v", p.PathKey, err))
		}
		return true
	}
	for _, p := range result.Prepared {
		if p.Error != "" {
			s.markArenaFailed(slug + "/prepare/" + p.PathKey)
			s.arenaNote(ctx, slug, disputeOfKey(p.PathKey), fmt.Sprintf("worktree %s could not be prepared: %s", p.PathKey, p.Error))
		}
	}
	if run == nil {
		return true
	}
	if result.Result == nil {
		// Without this the same run would be picked again on every pass.
		s.markArenaFailed(slug + "/run/" + run.dispute + "/" + run.Run)
		s.arenaNote(ctx, slug, run.dispute, fmt.Sprintf("%s returned no result", run.Run))
		return true
	}
	change := map[string]any{"op": "dispute_check_result", "dispute": run.dispute, "run": run.Run, "observed": result.Result.Observed}
	if result.Result.Note != "" {
		change["note"] = truncateNote(result.Result.Note)
	}
	body, _ := json.Marshal(change)
	if _, err := s.companyAction(ctx, slug, "", "", true, false, body, nil, nil, true); err != nil {
		s.markArenaFailed(slug + "/run/" + run.dispute + "/" + run.Run)
		s.arenaNote(ctx, slug, run.dispute, fmt.Sprintf("%s result could not be recorded: %v", run.Run, err))
	}
	return true
}

// arenaEnvironment is the host environment without any Hub or AgentChat variables: the
// runner, Git and every check inherit it.
func arenaEnvironment() []string {
	env := []string{}
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		k = strings.ToUpper(k)
		if !strings.HasPrefix(k, "HAKENGAISYA_") && !strings.HasPrefix(k, "AGENTCHAT_") {
			env = append(env, e)
		}
	}
	return env
}

func (s *Service) markArenaFailed(key string) {
	s.arena.mu.Lock()
	s.arena.failed[key] = true
	s.arena.mu.Unlock()
}

// arenaNote posts a runner problem into the room as an owner-side event.
func (s *Service) arenaNote(ctx context.Context, slug, dispute, note string) {
	if dispute == "" {
		return
	}
	body, _ := json.Marshal(map[string]any{"op": "dispute_runner_note", "dispute": dispute, "note": truncateNote(note)})
	_, _ = s.companyAction(ctx, slug, "", "", true, false, body, nil, nil, true)
}

// Worktree keys are "<dispute>-<job>" in lower case; dispute IDs are "X<revision>".
func disputeOfKey(pathKey string) string {
	id, _, ok := strings.Cut(pathKey, "-")
	if !ok {
		return ""
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

func truncateNote(note string) string {
	note = strings.TrimSpace(strings.ReplaceAll(note, "\n", " "))
	if len(note) > 280 {
		note = note[:280]
	}
	return note
}

// arenaPreflight refuses a dispute the runner could never serve: the channel needs a bound
// checkout that contains the base commit and knows the named repository.
func arenaPreflight(room domain.Room, change json.RawMessage) error {
	var open struct {
		Op   string `json:"op"`
		Base struct {
			Repository string `json:"repository"`
			Commit     string `json:"commit"`
		} `json:"base"`
	}
	if json.Unmarshal(change, &open) != nil || open.Op != "dispute_open" {
		return nil
	}
	repo, _, ok := arenaRoot(room)
	if !ok {
		return domain.NewError(domain.ErrInvalidArgument, "Bind this channel to the repository checkout before opening a dispute.", "Set the channel workspace.")
	}
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		hideWindowAttr(cmd)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	// Policy validates the hash only after this check; never hand Git an unchecked argument.
	if !commitPattern.MatchString(open.Base.Commit) {
		return domain.NewError(domain.ErrInvalidArgument, "Supply a full or abbreviated lowercase commit hash.", "")
	}
	if _, err := git("cat-file", "-e", open.Base.Commit+"^{commit}"); err != nil {
		return domain.NewError(domain.ErrInvalidArgument, "The base commit is not in the bound checkout.", "Fetch it first.")
	}
	remotes, err := git("remote", "-v")
	if err != nil {
		return domain.NewError(domain.ErrInvalidArgument, "The bound workspace is not a Git checkout.", "")
	}
	want := normalizeRemote(open.Base.Repository)
	// Lines read "<name>\t<url> (fetch)"; local URLs may contain spaces.
	for _, line := range strings.Split(remotes, "\n") {
		name, rest, ok := strings.Cut(line, "\t")
		url, fetch := strings.CutSuffix(strings.TrimRight(rest, "\r"), " (fetch)")
		if ok && fetch && (name == open.Base.Repository || normalizeRemote(url) == want) {
			return nil
		}
	}
	return domain.NewError(domain.ErrInvalidArgument, "The bound checkout has no remote named or located at the base repository.", "")
}

var commitPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func normalizeRemote(url string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(url)), "/"), ".git")
}
