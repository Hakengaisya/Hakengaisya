package hub

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/store"
)

func TestBuildSpawnCommandArgsPolicies(t *testing.T) {
	workDir := `D:\work\project`
	prompt := "join general"

	cases := []struct {
		name         string
		harness      string
		policy       SpawnApprovalPolicy
		wantStdin    bool
		mustContain  []string
		mustNotExist []string
	}{
		{
			name:        "claude-code default empty bypass",
			harness:     "claude-code",
			policy:      "",
			wantStdin:   true,
			mustContain: []string{"-p", "--permission-mode", "bypassPermissions"},
		},
		{
			name:         "claude-code inherit host",
			harness:      "claude-code",
			policy:       SpawnApprovalInheritHost,
			wantStdin:    true,
			mustContain:  []string{"-p"},
			mustNotExist: []string{"--permission-mode", "bypassPermissions"},
		},
		{
			name:        "codex bypass",
			harness:     "codex",
			policy:      SpawnApprovalBypass,
			wantStdin:   true,
			mustContain: []string{"exec", "--skip-git-repo-check", "--dangerously-bypass-approvals-and-sandbox", workDir, "-"},
		},
		{
			name:         "codex inherit host",
			harness:      "codex",
			policy:       SpawnApprovalInheritHost,
			wantStdin:    true,
			mustContain:  []string{"exec", "--skip-git-repo-check", workDir, "-"},
			mustNotExist: []string{"--dangerously-bypass-approvals-and-sandbox"},
		},
		{
			name:        "omp bypass",
			harness:     "omp",
			policy:      SpawnApprovalBypass,
			wantStdin:   false,
			mustContain: []string{"-p", "--auto-approve", "--cwd", workDir, prompt},
		},
		{
			name:         "omp inherit host",
			harness:      "omp",
			policy:       SpawnApprovalInheritHost,
			wantStdin:    false,
			mustContain:  []string{"-p", "--cwd", workDir, prompt},
			mustNotExist: []string{"--auto-approve"},
		},
		{
			name:        "antigravity bypass",
			harness:     "antigravity",
			policy:      SpawnApprovalBypass,
			wantStdin:   false,
			mustContain: []string{"--output-format", "json", "--dangerously-skip-permissions", "--print=" + prompt},
		},
		{
			name:         "antigravity inherit host",
			harness:      "antigravity",
			policy:       SpawnApprovalInheritHost,
			wantStdin:    false,
			mustContain:  []string{"--output-format", "json", "--print=" + prompt},
			mustNotExist: []string{"--dangerously-skip-permissions"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, stdin := buildSpawnCommandArgs(tc.harness, workDir, prompt, tc.policy)
			if stdin != tc.wantStdin {
				t.Fatalf("passStdin = %v, want %v (args=%#v)", stdin, tc.wantStdin, args)
			}
			for _, want := range tc.mustContain {
				if !slices.Contains(args, want) {
					t.Fatalf("expected flag %q in %#v", want, args)
				}
			}
			for _, forbid := range tc.mustNotExist {
				if slices.Contains(args, forbid) {
					t.Fatalf("did not expect flag %q in %#v", forbid, args)
				}
			}
		})
	}
}

func TestServiceSpawnOptions(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "spawn-opts.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Company rooms keep the host's approval settings for spawned clients unless a caller opts out.
	defSvc := NewService(st)
	if defSvc.spawnApprovalPolicy != SpawnApprovalInheritHost {
		t.Fatalf("default spawnApprovalPolicy = %q, want %q", defSvc.spawnApprovalPolicy, SpawnApprovalInheritHost)
	}
	if defSvc.spawnEnv == nil {
		t.Fatalf("default spawnEnv must strip inherited identities and keys")
	}

	customEnv := func() []string { return []string{"FOO=bar"} }
	customSvc := NewService(
		st,
		WithSpawnApprovalPolicy(SpawnApprovalBypass),
		WithSpawnApprovalPolicy(SpawnApprovalPolicy("invalid-policy")),
		WithSpawnEnv(customEnv),
	)
	if customSvc.spawnApprovalPolicy != SpawnApprovalBypass {
		t.Fatalf("spawnApprovalPolicy = %q, want %q (invalid option should be ignored)", customSvc.spawnApprovalPolicy, SpawnApprovalBypass)
	}
	if customSvc.spawnEnv == nil || !slices.Equal(customSvc.spawnEnv(), []string{"FOO=bar"}) {
		t.Fatalf("expected custom spawnEnv to be preserved")
	}
}
