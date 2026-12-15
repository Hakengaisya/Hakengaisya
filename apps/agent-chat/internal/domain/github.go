package domain

import (
	"slices"
	"strings"
)

type GitHubRule struct {
	Scope       string   `json:"scope"`
	Repository  string   `json:"repository,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	PullRequest int64    `json:"pull_request,omitempty"`
	Actions     []string `json:"actions"`
}

type GitHubOperation struct {
	Action      string `json:"action"`
	Repository  string `json:"repository"`
	Branch      string `json:"branch,omitempty"`
	PullRequest int64  `json:"pull_request,omitempty"`
}

type GitHubMatch struct {
	Tag
	Revision int64  `json:"revision"`
	Scope    string `json:"scope"`
}

type GitHubPolicy struct {
	GitHubOperation
	Allowed         bool          `json:"allowed"`
	FastForwardOnly bool          `json:"fast_forward_only,omitempty"`
	Groups          []GitHubMatch `json:"groups"`
}

var GitHubActions = []string{"read", "push", "pr_create", "pr_update", "pr_review", "pr_merge", "issues", "actions", "releases", "admin"}

func GitHubActionSupported(scope, action string) bool {
	if !slices.Contains(GitHubActions, action) {
		return false
	}
	switch scope {
	case "all", "repo":
		return true
	case "branch":
		return action == "read" || action == "push" || strings.HasPrefix(action, "pr_")
	case "pr":
		return action == "read" || action == "pr_update" || action == "pr_review" || action == "pr_merge"
	}
	return false
}

func (op GitHubOperation) Validate() error {
	if !slices.Contains(GitHubActions, op.Action) {
		return NewError(ErrInvalidArgument, "Choose a supported GitHub operation.", "")
	}
	if op.PullRequest < 0 || op.PullRequest > 9007199254740991 {
		return NewError(ErrInvalidArgument, "Enter a positive pull request number.", "")
	}
	if err := validRepo(op.Repository); err != nil {
		return err
	}
	if op.Branch != "" {
		if err := (PushTarget{Repository: op.Repository, Branch: op.Branch}).Validate(); err != nil {
			return err
		}
	}
	switch op.Action {
	case "read":
		if op.PullRequest == 0 || op.Branch != "" {
			return nil
		}
	case "push", "pr_create":
		if op.Branch != "" && op.PullRequest == 0 {
			return nil
		}
	case "pr_update", "pr_review", "pr_merge":
		if op.Branch != "" && op.PullRequest > 0 {
			return nil
		}
	default:
		if op.Branch == "" && op.PullRequest == 0 {
			return nil
		}
	}
	return NewError(ErrInvalidArgument, "Use a destination branch for a push, or the base branch and number of an existing pull request. Repository operations have no branch.", "")
}

func (r GitHubRule) Validate() error {
	if len(r.Actions) == 0 || len(r.Actions) > len(GitHubActions) {
		return NewError(ErrInvalidArgument, "Select operations for each GitHub rule.", "")
	}
	for i, action := range r.Actions {
		if !GitHubActionSupported(r.Scope, action) || slices.Contains(r.Actions[:i], action) {
			return NewError(ErrInvalidArgument, "Choose valid, distinct operations for this scope.", "")
		}
	}
	switch r.Scope {
	case "all":
		if r.Repository == "" && r.Branch == "" && r.PullRequest == 0 {
			return nil
		}
	case "repo":
		if r.Branch == "" && r.PullRequest == 0 {
			return validRepo(r.Repository)
		}
	case "branch", "pr":
		if r.Scope == "branch" && r.PullRequest == 0 || r.Scope == "pr" && r.PullRequest > 0 && r.PullRequest <= 9007199254740991 {
			return (PushTarget{Repository: r.Repository, Branch: r.Branch}).Validate()
		}
	}
	return NewError(ErrInvalidArgument, "Choose an explicit GitHub scope and supply only its required fields.", "")
}

func (r GitHubRule) Matches(op GitHubOperation) bool {
	if r.Validate() != nil || op.Validate() != nil || !slices.Contains(r.Actions, op.Action) {
		return false
	}
	if r.Scope == "all" {
		return true
	}
	if !strings.EqualFold(r.Repository, op.Repository) {
		return false
	}
	if r.Scope == "repo" {
		return true
	}
	if r.Branch != op.Branch {
		return false
	}
	return r.Scope == "branch" || r.Scope == "pr" && op.PullRequest == r.PullRequest
}

func (g AccessGroup) Rules() []GitHubRule {
	if g.GitPush == nil {
		return g.GitHub
	}
	return []GitHubRule{{Scope: "branch", Repository: g.GitPush.Repository, Branch: g.GitPush.Branch, Actions: []string{"push"}}}
}

func validRepo(repository string) error {
	_, repo, _ := strings.Cut(repository, "/")
	if !githubRepo.MatchString(repository) || repo == "." || repo == ".." || strings.HasSuffix(strings.ToLower(repo), ".git") {
		return NewError(ErrInvalidArgument, "Enter a GitHub repository as owner/repository.", "")
	}
	return nil
}
