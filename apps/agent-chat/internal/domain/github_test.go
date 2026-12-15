package domain

import "testing"

func TestGitHubTargetsAndActions(t *testing.T) {
	const repo = "studio/tools"
	pr := GitHubOperation{Repository: "Studio/Tools", Branch: "release/v2", PullRequest: 42, Action: "pr_review"}
	narrow := GitHubRule{Scope: "pr", Repository: repo, Branch: pr.Branch, PullRequest: 42, Actions: []string{"pr_review", "read"}}
	for _, rule := range []GitHubRule{
		{Scope: "all", Actions: []string{"pr_review"}},
		{Scope: "repo", Repository: repo, Actions: []string{"pr_review"}},
		{Scope: "branch", Repository: repo, Branch: pr.Branch, Actions: []string{"pr_review"}},
		narrow,
	} {
		if !rule.Matches(pr) {
			t.Fatalf("valid target denied for %s", rule.Scope)
		}
	}
	for _, op := range []GitHubOperation{
		{Repository: repo, Branch: pr.Branch, PullRequest: 43, Action: "pr_review"},
		{Repository: repo, Branch: "Release/v2", PullRequest: 42, Action: "pr_review"},
		{Repository: "fork/tools", Branch: pr.Branch, PullRequest: 42, Action: "pr_review"},
		{Repository: repo, Branch: pr.Branch, PullRequest: 42, Action: "pr_merge"},
		{Repository: repo, Branch: pr.Branch, Action: "push"},
		{Repository: repo, Branch: pr.Branch, Action: "read"},
		{Repository: repo, Action: "read"},
	} {
		if op.Validate() != nil || narrow.Matches(op) {
			t.Fatalf("unexpected decision for %+v", op)
		}
	}
	broad := GitHubRule{Scope: "all", Actions: GitHubActions}
	for _, op := range []GitHubOperation{
		{Repository: repo, Action: "push"},
		{Repository: repo, Branch: "*", Action: "push"},
		{Repository: repo, Branch: "main", Action: "admin"},
		{Repository: repo, Action: "read", PullRequest: 42},
		{Repository: repo, Branch: "main", Action: "pr_update"},
		{Repository: repo, Branch: "main", Action: "pr_create", PullRequest: 42},
		{Repository: repo, Branch: "main", Action: "push", PullRequest: 42},
		{Repository: repo, Branch: "main", Action: "pr_review", PullRequest: 9007199254740992},
		{Repository: repo, Action: "force"},
	} {
		if op.Validate() == nil || broad.Matches(op) {
			t.Fatalf("unexpected target allowed %+v", op)
		}
	}
}

func TestGitHubGroupRejectsAmbiguousRules(t *testing.T) {
	const repo = "studio/tools"
	one := GitHubRule{Scope: "repo", Repository: repo, Actions: []string{"read"}}
	group := AccessGroup{Tag: Tag{Name: "Maintainers"}, ServerID: "home"}
	for _, invalid := range []GitHubRule{
		{Scope: "repo", Repository: repo},
		{Scope: "repo", Repository: "studio/*", Actions: []string{"push"}},
		{Scope: "repo", Repository: "STUDIO/tools", Actions: []string{"push"}},
		{Scope: "all", Repository: repo, Actions: []string{"read"}},
		{Scope: "all", Actions: []string{"read", "read"}},
		{Scope: "branch", Repository: repo, Branch: "main", Actions: []string{"releases"}},
		{Scope: "pr", Repository: repo, Branch: "main", Actions: []string{"pr_merge"}},
		{Scope: "pr", Repository: repo, Branch: "main", PullRequest: 1, Actions: []string{"push"}},
		{Scope: "pr", Repository: repo, Branch: "main", PullRequest: 1, Actions: []string{"pr_create"}},
		{Scope: "pr", Repository: repo, PullRequest: 1, Actions: []string{"pr_merge"}},
	} {
		group.GitHub = []GitHubRule{one, invalid}
		if group.Validate() == nil {
			t.Fatalf("invalid group accepted %+v", invalid)
		}
	}
	group.GitPush = &PushTarget{Repository: repo, Branch: "main"}
	group.GitHub = []GitHubRule{one}
	if group.Validate() == nil {
		t.Fatal("ambiguous legacy and modern grant")
	}
	group.GitHub = nil
	legacy := group.Rules()[0]
	if !legacy.Matches(GitHubOperation{Repository: repo, Branch: "main", Action: "push"}) || legacy.Matches(GitHubOperation{Repository: repo, Branch: "main", Action: "read"}) {
		t.Fatal("legacy grant changed")
	}
}
