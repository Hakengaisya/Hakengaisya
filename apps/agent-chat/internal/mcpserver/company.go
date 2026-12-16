package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func companyInboxTool() ToolDefinition {
	return ToolDefinition{
		Name:        "company_inbox",
		Description: "Read your actionable work after joining or reconnecting. No side effects. Process stopped first. To take eligible work, call company_action claim with the ID and version. Refresh after a conflict. Claiming does not authorize writes. Start an assignment through company_action and wait for the working state and dispatch. Resume only an active dispatch for your own seat. A review packet requires independent verification. Optional roadmap_sync_hint entries are suggestions only. Link relevant tasks with roadmap_to_task after verifying the intended checklist and task. When held, wait except for stop acknowledgements. Recheck before writing or submitting.",
		InputSchema: map[string]any{"type": "object", "required": []string{"room", "member_id"}, "properties": map[string]any{"room": map[string]string{"type": "string"}, "member_id": map[string]string{"type": "string"}}, "additionalProperties": false},
	}
}

func reviewPolicySchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mode", "required_count", "pass_ratio"}, "properties": map[string]any{
		"mode":                   map[string]any{"type": "string", "enum": []string{"cross_review", "human_only"}},
		"required_count":         map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
		"pass_ratio":             map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
		"require_owner_note":     map[string]any{"type": "boolean", "description": "Require a note when the workspace owner accepts. Default false."},
		"require_owner_evidence": map[string]any{"type": "boolean", "description": "Require separate evidence when the workspace owner accepts. Default false."},
		"reviewers":              map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": map[string]string{"type": "string"}},
	}}
}

func companyTool(write bool) ToolDefinition {
	props := map[string]any{"room": map[string]string{"type": "string"}}
	required := []string{"room"}
	name := "company_board"
	description := "Read goals, department leads, employees, task IDs, current versions and handoffs. Chat presence alone does not mean a task started."
	if write {
		name = "company_action"
		description = "Use the joined seat. Before edits or tests inspect company_board. An invited Lead uses intake(title,acceptance,writes,request_id?,department?) for their own work, or open(title) to coordinate a team. " +
			"Supply a stable request_id per source and deliverable on intake/create/handoff. Check receipt.id, seq and reused. " +
			"A director or parent uses department(title,member,capacity,parent?), capacity(department,capacity) or remove_department(department). " +
			"A Lead can rename_department(department,title), staff/release(department,member), create(department,title,acceptance,writes,worker?), assign(id,version,worker), revise(id,version,title,acceptance,writes,worker?), cancel(id,version) or handoff(id,version,department,title,acceptance,writes). " +
			"A free department member may claim(id,version) a queued task. The first claim wins. " +
			"The assigned worker must start(id,version) and confirm working before writes. Follow the returned dispatch or recover it from company_inbox, then submit(id,version,result,evidence,usage?). Confirm stopped(id,version,evidence) only after yielding the write scope. " +
			"New work takes review_policy(mode,required_count,pass_ratio,reviewers?,require_owner_note?,require_owner_evidence?). Set human_only for owner signoff or cross_review for independent peer review. Percentages are whole numbers. Inspect company_inbox for vote requests. " +
			"Eligible peers use vote(id,version,decision,evidence,note,vote_revision?). Send your previous vote revision to change or withdraw it. The designated supervisor uses accept/return(id,version,evidence,note,review_revision?) after checking the current votes. Merge permission is separate. " +
			"In a dispute, the proposal worker or its lead works only in the worktree path from company_inbox and files with id = the proposal task: dispute_submit(dispute,id,commit,claims[{text,check,expect}]), dispute_rebut(dispute,id,rebuttals[{target,text,check,expect}]), dispute_respond(dispute,id,responses[{claim,action:defend|revise|withdraw,...}]) or dispute_withdraw(dispute,id). " +
			"Commit on the worktree's branch and leave it clean; change only the task's writes paths: any other changed file (a check script included) makes every check on that commit unverified. " +
			"expect is exactly one of {exit}, {exit_not} or {metric,op,value} with op one of < <= > >= == !=. The Hub runs every check itself on the target proposal's commit and only the Hub records results; citing its run IDs in chat is fine. " +
			"Each round: submit (every live proposal files once), then rebut (every live proposal files once; rebuttals:[] passes), then respond only for teams whose claims are contested. A phase ends once every team owing a filing has filed and its checks have run. " +
			"A rebuttal on the claim's own check is a re-measurement: it refutes the claim only if the claim's expect then fails, otherwise it is invalid. A rebuttal on another check must expect that check to fail ({exit_not:0} or a non-zero {exit}); if it holds it contests the claim, and its owner then defends {claim,action:defend,text,check,expect}, revises {claim,action:revise,revised:{text,check,expect}} or withdraws. " +
			"Between phases your inbox stays empty; wait with wait_for_messages. Ordinary submit is allowed only after the owner adopts the proposal."
		props["member_id"] = map[string]string{"type": "string"}
		fields := map[string]any{"op": map[string]any{"type": "string", "enum": []string{"open", "intake", "rename_department", "remove_department", "department", "capacity", "staff", "release", "create", "assign", "claim", "revise", "cancel", "start", "submit", "stopped", "accept", "return", "vote", "handoff", "dispute_submit", "dispute_rebut", "dispute_respond", "dispute_withdraw"}}}
		for _, k := range []string{"request_id", "id", "title", "department", "parent", "member", "worker", "acceptance", "result", "evidence", "note", "dispute", "commit"} {
			fields[k] = map[string]string{"type": "string"}
		}
		// Dispute filings, mirroring claimDraft and fileResponses in lib/company-dispute.ts.
		expect := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"exit": map[string]string{"type": "integer"}, "exit_not": map[string]string{"type": "integer"}, "metric": map[string]string{"type": "string"},
			"op": map[string]any{"type": "string", "enum": []string{"<", "<=", ">", ">=", "==", "!="}}, "value": map[string]string{"type": "number"},
		}}
		statement := func(required ...string) map[string]any {
			props := map[string]any{"text": map[string]string{"type": "string"}, "check": map[string]string{"type": "string"}, "expect": expect}
			for _, k := range required {
				props[k] = map[string]string{"type": "string"}
			}
			return map[string]any{"type": "object", "required": append([]string{"text", "check", "expect"}, required...), "properties": props, "additionalProperties": false}
		}
		fields["claims"] = map[string]any{"type": "array", "maxItems": 12, "items": statement()}
		fields["rebuttals"] = map[string]any{"type": "array", "maxItems": 12, "items": statement("target")}
		fields["responses"] = map[string]any{"type": "array", "maxItems": 12, "items": map[string]any{
			"type": "object", "required": []string{"claim", "action"}, "additionalProperties": false,
			"properties": map[string]any{
				"claim": map[string]string{"type": "string"}, "action": map[string]any{"type": "string", "enum": []string{"defend", "revise", "withdraw"}},
				"text": map[string]string{"type": "string"}, "check": map[string]string{"type": "string"}, "expect": expect, "revised": statement(),
			},
		}}
		for _, k := range []string{"version", "capacity", "vote_revision", "review_revision"} {
			fields[k] = map[string]string{"type": "integer"}
		}
		fields["decision"] = map[string]any{"type": "string", "enum": []string{"approve", "changes", "withdraw"}}
		fields["review_policy"] = reviewPolicySchema()
		fields["writes"] = map[string]any{"type": "array", "items": map[string]string{"type": "string"}}
		fields["usage"] = map[string]string{"type": "object", "description": "Observed input_tokens, output_tokens and optional cached_input_tokens, cost_usd, wall_seconds, evidence_reference. Unknown values stay null."}
		props["change"] = map[string]any{"type": "object", "required": []string{"op"}, "properties": fields, "additionalProperties": false}
		required = append(required, "member_id", "change")
	}
	return ToolDefinition{Name: name, Description: description, InputSchema: map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
func (s *Server) companyToolCall(ctx context.Context, sessionID, name string, args json.RawMessage) (any, error) {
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
	slug, err := domain.ValidateSlug(input.Room)
	if err != nil {
		return domain.CompanyView{}, err
	}
	if id := s.SessionSeat(sessionID, slug); id == "" || id != input.Member {
		return domain.CompanyView{}, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	if name == "company_inbox" {
		return s.svc.CompanyInbox(ctx, slug, input.Member, sessionID)
	}
	return s.svc.CompanyAction(ctx, slug, input.Member, sessionID, false, input.Change)
}
