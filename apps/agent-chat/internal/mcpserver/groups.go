package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/domain"
)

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
