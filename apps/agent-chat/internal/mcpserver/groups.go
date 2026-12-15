package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func gitHubPolicyTool() ToolDefinition {
	return ToolDefinition{
		Name:        "check_github_access",
		Description: "Check one operation against current invitation grants. Read-only policy result. Use the actual owner/repository, destination branch for push, or verified base repository, base branch and number for an existing PR. No GitHub request or credential is created. Host and remote rules still apply.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"room", "member_id", "action", "repository"},
			"properties": map[string]any{
				"room":         map[string]string{"type": "string"},
				"member_id":    map[string]string{"type": "string"},
				"action":       map[string]any{"type": "string", "enum": domain.GitHubActions},
				"repository":   map[string]string{"type": "string"},
				"branch":       map[string]string{"type": "string", "description": "Exact push destination or PR base branch"},
				"pull_request": map[string]any{"type": "integer", "minimum": 1, "maximum": 9007199254740991},
			},
		},
	}
}

func (s *Server) checkGitHub(ctx context.Context, session string, args json.RawMessage) (domain.GitHubPolicy, error) {
	var p struct {
		Room   string `json:"room"`
		Member string `json:"member_id"`
		domain.GitHubOperation
	}
	if err := decodeStrict(args, &p); err != nil {
		return domain.GitHubPolicy{}, err
	}
	slug, err := domain.ValidateSlug(p.Room)
	if err != nil {
		return domain.GitHubPolicy{}, err
	}
	if id := s.SessionSeat(session, slug); id == "" || id != p.Member {
		return domain.GitHubPolicy{}, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	return s.svc.CheckGitHub(ctx, slug, p.Member, session, p.GitHubOperation)
}

func pushPolicyTool() ToolDefinition {
	keys := []string{"room", "member_id", "repository", "branch"}
	props := map[string]any{}
	for _, key := range keys {
		props[key] = map[string]string{"type": "string"}
	}
	return ToolDefinition{
		Name:        "check_git_push",
		Description: "Read your current owner-assigned GitHub push policy for one owner/repository and short branch name. Recheck immediately before a normal fast-forward push. No force, deletion, releases, credentials or Git operations. Host authorization and repository rules still apply.",
		InputSchema: map[string]any{"type": "object", "required": keys, "properties": props, "additionalProperties": false},
	}
}

func (s *Server) checkPush(ctx context.Context, session string, args json.RawMessage) (domain.PushPolicy, error) {
	var p struct {
		Room   string `json:"room"`
		Member string `json:"member_id"`
		domain.PushTarget
	}
	if err := decodeStrict(args, &p); err != nil {
		return domain.PushPolicy{}, err
	}
	slug, err := domain.ValidateSlug(p.Room)
	if err != nil {
		return domain.PushPolicy{}, err
	}
	if id := s.SessionSeat(session, slug); id == "" || id != p.Member {
		return domain.PushPolicy{}, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	return s.svc.CheckPush(ctx, slug, p.Member, session, p.PushTarget)
}
