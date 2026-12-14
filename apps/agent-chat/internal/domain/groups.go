package domain

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const ErrGroupConflict ErrorCode = "GROUP_CONFLICT"

type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type PushTarget struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
}

type GroupChange struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Assign   bool   `json:"assign"`
}

type AccessGroup struct {
	Tag
	ServerID  string      `json:"server_id"`
	Revision  int64       `json:"revision"`
	GitPush   *PushTarget `json:"git_push,omitempty"`
	AccessIDs []string    `json:"access_ids,omitempty"`
}

type PushPolicy struct {
	PushTarget
	Allowed         bool  `json:"allowed"`
	FastForwardOnly bool  `json:"fast_forward_only"`
	Groups          []Tag `json:"groups"`
}

var githubRepo = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?/[A-Za-z0-9_.-]{1,100}$`)
var gitBranch = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._/-]{0,199}$`)

func (p PushTarget) Validate() error {
	_, repo, _ := strings.Cut(p.Repository, "/")
	if !githubRepo.MatchString(p.Repository) || repo == "." || repo == ".." || strings.HasSuffix(strings.ToLower(repo), ".git") {
		return NewError(ErrInvalidArgument, "Enter a GitHub repository as owner/repository.", "")
	}
	invalid := NewError(ErrInvalidArgument, "Enter one short branch name, such as main.", "")
	if !gitBranch.MatchString(p.Branch) || strings.HasPrefix(p.Branch, "refs/") || p.Branch == "HEAD" || strings.Contains(p.Branch, "..") || strings.HasSuffix(p.Branch, ".") {
		return invalid
	}
	for _, part := range strings.Split(p.Branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return invalid
		}
	}
	return nil
}

func (g *AccessGroup) Validate() error {
	g.Name = strings.TrimSpace(g.Name)
	if g.ServerID == "" || g.Name == "" || utf8.RuneCountInString(g.Name) > 32 || strings.IndexFunc(g.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return NewError(ErrInvalidArgument, "Choose a server and a group name of 1 to 32 characters.", "")
	}
	switch g.Color {
	case "":
		g.Color = "violet"
	case "violet", "blue", "green", "amber", "rose":
	default:
		return NewError(ErrInvalidArgument, "Choose a group color from the palette.", "")
	}
	if g.GitPush != nil {
		return g.GitPush.Validate()
	}
	return nil
}
