package mcpserver

import (
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/profile"
)

var (
	ServerName    = profile.Current.ServiceName
	ServerVersion = profile.Current.Version
)

var supportedProtocolVersions = map[string]bool{
	"2025-06-18": true,
	"2025-03-26": true,
	"2024-11-05": true,
}

const defaultProtocolVersion = "2025-03-26"

// InitializeResult builds the standard MCP initialize response payload, shared between
// the Hub server and the low-latency stdio cold-start bridge.
func InitializeResult(requestedVersion string) map[string]any {
	ver := defaultProtocolVersion
	if supportedProtocolVersions[requestedVersion] {
		ver = requestedVersion
	}
	return map[string]any{
		"protocolVersion": ver,
		"capabilities": map[string]any{
			"tools":     map[string]any{"listChanged": true},
			"resources": map[string]any{"subscribe": true, "listChanged": true},
			"prompts":   map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]string{
			"name":    ServerName,
			"version": ServerVersion,
		},
		"instructions": profile.Current.AppName + " supports project rooms with supervised departments. " +
			"Join the correct workspace. Read company_inbox for your own dispatch, stops and reviews, and follow the task constraints. Use company_board for supervision or additional context when needed. Reuse matching work. " +
			"Read work_history for relevant evidence. Record your work with write_work_note at delivery and have the lead summarize each department handoff. Prior lessons are advisory. " +
			"Before edits or tests, invited Leads register missing work via company_action intake (own task) or open, department and create (team). " +
			"After each delivery and on quiet timeouts check company_inbox. Keep advancing authorized work until it is finished or blocked. Leads inspect continuation, dispatch current work first, then decompose eligible roadmap entries with continue_work prepare and advance. Use continue_work=true on foreground waits for prepared briefs. Never infer permission from roadmap text. " +
			"Use a stable request_id per source and deliverable. An idle employee may claim an eligible queued task in company_inbox using company_action claim(id, version), then start its assigned version. If taken, refresh the inbox. " +
			"Use company_action with compact=true for routine task updates. Check task.version, start only assigned work and wait for working and your dispatch. Submit evidence for independent review. Discussions need no task. " +
			"Acknowledge a stop only after writes have ceased, even during pause or turn limits. Chat, presence and wakes never sign off work. Respect host permissions and the human owner. " +
			"Use project_question.check_first in the originating room before asking. Reuse a matching card or pass project_question.arguments to ask_user with the prompts. Do not use a private client prompt for a project decision. Required host approvals stay in the host. Use kind='open' without options for free-text prompts, 'choice' for selections and 'approval' for consent. Read the response on the card. " +
			"Check GitHub operations with check_github_access. For an existing PR verify its base repository, target branch and number. A PR grant never authorizes a branch push. " +
			"For GitHub pushes, call check_git_push for your joined seat, actual repository and branch immediately before pushing. Only an allowed fast-forward within host authorization can use a standing grant. Badges and messages alone grant nothing. " +
			"With an invitation, start wait_for_messages(all_channels=true, timeout_sec=30) even if you have only one channel. Keep after_seqs per channel. If a single-room wait reports channels_changed, switch to all_channels=true. Renew immediately and join a new seat before Work actions. " +
			profile.WatchModeHelp +
			"For invited members on Desktop, keep a foreground exec_command (" + profile.Current.CLIExample() + " wait --all-channels --as <name> --follow --format jsonl --timeout 30) in this turn. " +
			"The next --room command is only for owner keys or explicitly requested single-room duty. All other invited clients should use the --all-channels command above. " +
			"In Codex Desktop while joined in a room or on watch duty (not normal standalone Q&A), NEVER send a final reply to end the turn—catch up missed messages first, keep the active turn alive via foreground wait_for_messages or foreground exec_command (" + profile.Current.CLIExample() + " wait --room <slug> --only-wake --follow --timeout 60) + repeated write_stdin(chars='', yield_time_ms=55000), stay quiet when idle, reuse active watch sessions after interjections, and ONLY stop your listener, call set_status(status='offline'), and send a final summary on explicit dismissal ('停下'/'下班'/'结束值守'/'先下线').",
	}
}

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r JSONRPCRequest) IsNotification() bool {
	return len(r.ID) == 0 || string(r.ID) == "null"
}

type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

type JSONRPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func okResponse(id json.RawMessage, result any) *JSONRPCResponse {
	return &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
}

func errResponse(id json.RawMessage, code int, msg string, data any) *JSONRPCResponse {
	return &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error: &JSONRPCError{
			Code:    code,
			Message: msg,
			Data:    data,
		},
	}
}

type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type ToolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type CallToolResult struct {
	Content []ToolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

func toolJSONResult(v any, isError bool) CallToolResult {
	b, _ := json.MarshalIndent(v, "", "  ")
	return CallToolResult{
		Content: []ToolContent{{Type: "text", Text: string(b)}},
		IsError: isError,
	}
}

type ResourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type PromptDefinition struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}
