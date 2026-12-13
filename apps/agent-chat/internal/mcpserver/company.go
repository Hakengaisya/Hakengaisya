package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func companyTool(write bool) ToolDefinition {
	props := map[string]any{"room": map[string]string{"type": "string"}}
	required := []string{"room"}
	name := "company_board"
	description := "Read goals, department leads, employees, task IDs, current versions and handoffs. Chat presence alone does not mean a task started."
	if write {
		name = "company_action"
		description = "Use your joined seat. Director or parent: department(title,member,capacity,parent?), capacity(department,capacity). Lead: staff/release(department,member), create(department,title,acceptance,writes,worker?), assign(id,version,worker), revise(id,version,title,acceptance,writes,worker?), cancel(id,version), accept/return(id,version,evidence,note), handoff(id,version,department,title,acceptance,writes). Worker: start(id,version), stopped(id,version,evidence), submit(id,version,result,evidence,usage?). Re-read the board before writes. Only confirm stopped after yielding the write scope. Send group work to leads, not their employees."
		props["member_id"] = map[string]string{"type": "string"}
		fields := map[string]any{"op": map[string]any{"type": "string", "enum": []string{"department", "capacity", "staff", "release", "create", "assign", "revise", "cancel", "start", "submit", "stopped", "accept", "return", "handoff"}}}
		for _, k := range []string{"id", "title", "department", "parent", "member", "worker", "acceptance", "result", "evidence", "note"} {
			fields[k] = map[string]string{"type": "string"}
		}
		for _, k := range []string{"version", "capacity"} {
			fields[k] = map[string]string{"type": "integer"}
		}
		fields["writes"] = map[string]any{"type": "array", "items": map[string]string{"type": "string"}}
		fields["usage"] = map[string]string{"type": "object", "description": "Observed input_tokens, output_tokens and optional cached_input_tokens, cost_usd, wall_seconds, evidence_reference. Unknown values stay null."}
		props["change"] = map[string]any{"type": "object", "required": []string{"op"}, "properties": fields, "additionalProperties": false}
		required = append(required, "member_id", "change")
	}
	return ToolDefinition{Name: name, Description: description, InputSchema: map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
func (s *Server) companyToolCall(ctx context.Context, sessionID, name string, args json.RawMessage) (domain.CompanyView, error) {
	var input struct {
		Room   string          `json:"room"`
		Member string          `json:"member_id"`
		Change json.RawMessage `json:"change"`
	}
	if err := decodeStrict(args, &input); err != nil {
		return domain.CompanyView{}, err
	}
	if name == "company_board" {
		return s.svc.CompanyBoard(ctx, input.Room)
	}
	sess := s.getSession(sessionID)
	if sess == nil {
		return domain.CompanyView{}, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	sess.mu.Lock()
	id := sess.companySeats[input.Room]
	sess.mu.Unlock()
	if id == "" || id != input.Member {
		return domain.CompanyView{}, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	return s.svc.CompanyAction(ctx, input.Room, input.Member, sessionID, false, input.Change)
}
