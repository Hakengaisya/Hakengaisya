package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

// The channel worker exchanges text over pipes. Paired MCP conversations use
// the separate resume path and never inherit this private thread.
const agyChatSettings = `{"permissions":{"deny":["command(*)","unsandboxed(*)","read_file(*)","write_file(*)","read_url(*)","execute_url(*)","mcp(*)"]}}`

func agyChatArgs(opts store.AgentOptions, saved string) []string {
	args := []string{"--input-format", "stream-json", "--output-format", "stream-json", "--no-server", "--mode", "plan", "--disable-slash-commands", "--settings", agyChatSettings}
	if saved != "" {
		args = append(args, "--conversation", saved)
	}
	if opts.Model != "" {
		args = append(args, "--model", opts.Model)
	}
	if opts.Effort != "" {
		args = append(args, "--effort", opts.Effort)
	}
	return args
}

type agyResult struct {
	ConversationID string            `json:"conversation_id"`
	Status         string            `json:"status"`
	Response       string            `json:"response"`
	Error          string            `json:"error"`
	Denied         []json.RawMessage `json:"denied_actions"`
}

var (
	errAgyResult = errors.New("Antigravity did not return a valid CLI result. Check sign-in and stream-json support.")
	errAgyThread = errors.New("Antigravity returned a missing or different CLI conversation ID. Start a new channel session.")
	errAgyDenied = errors.New("Antigravity denied a tool. This channel worker can only reply in text. Use a paired CLI session for approved tools.")
	errAgyMCP    = errors.New("agy denied mcp access. Check the CLI pairing and permission rules for this server. No approval was granted.")
)

func agyPermissionDenied(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "mcp") && (strings.Contains(lower, "denied") || strings.Contains(lower, "not allowed") || strings.Contains(lower, "permission required"))
}

func parseAgyChat(raw []byte, saved string, seq int64) (agyResult, error) {
	var empty, result agyResult
	var initialized string
	complete := false
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event struct {
			Kind   string     `json:"event"`
			ID     string     `json:"conversation_id"`
			Result *agyResult `json:"result"`
			Update struct {
				ID string `json:"conversation_id"`
			} `json:"step_update"`
		}
		if complete || json.Unmarshal(line, &event) != nil {
			return empty, errAgyResult
		}
		switch event.Kind {
		case "init":
			if initialized != "" || !sessionUUID.MatchString(event.ID) || (saved != "" && !strings.EqualFold(event.ID, saved)) {
				return empty, errAgyThread
			}
			initialized = event.ID
		case "step_update":
			if initialized == "" || (event.Update.ID != "" && !strings.EqualFold(event.Update.ID, initialized)) {
				return empty, errAgyThread
			}
		case "result":
			if event.Result == nil {
				return empty, errAgyResult
			}
			result = *event.Result
			if len(result.Denied) > 0 || agyPermissionDenied(result.Error) {
				return empty, errAgyDenied
			}
			if result.Status != "SUCCESS" || result.Error != "" {
				return empty, errAgyResult
			}
			if initialized == "" || !strings.EqualFold(result.ConversationID, initialized) || result.ConversationID == "00000000-0000-0000-0000-000000000000" {
				return empty, errAgyThread
			}
			complete = true
		default:
			return empty, errAgyResult
		}
	}
	if !complete {
		return empty, errAgyResult
	}
	if _, err := parseWorkerReply(seq, result.Response); err != nil {
		return empty, err
	}
	return result, nil
}

func (s *Service) runAntigravityWorker(ctx context.Context, m domain.Member, opts store.AgentOptions, path, saved, prompt string, seq int64) (int, func() error, error) {
	if saved != "" && !sessionUUID.MatchString(saved) {
		return 0, nil, errAgyThread
	}
	if saved == "" && seq != 0 {
		return 0, nil, errors.New("Run the Antigravity readiness check before delivering messages.")
	}
	prompt += "\nRespond with one JSON object containing integer seq and string reply. Do not use tools or markdown fences."
	input, err := json.Marshal(map[string]any{"event": "user", "message": map[string]string{"content": prompt}})
	if err != nil {
		return 0, nil, errAgyResult
	}
	cmd := exec.CommandContext(ctx, path, agyChatArgs(opts, saved)...)
	cmd.Dir = m.Workspace
	cmd.Env = localAgentEnv()
	hideWindowAttr(cmd)
	cmd.Stdin = bytes.NewReader(append(input, '\n'))
	out := limitedBuffer{max: 2 << 20}
	diagnostics := limitedBuffer{max: 4096}
	cmd.Stdout = &out
	cmd.Stderr = &diagnostics
	cmd.WaitDelay = 5 * time.Second
	if err = cmd.Start(); err != nil {
		return 0, nil, cliError("Unable to launch agy. Check the native CLI installation.")
	}
	return cmd.Process.Pid, func() error {
		err := cmd.Wait()
		if agyPermissionDenied(diagnostics.String()) {
			return errAgyDenied
		}
		if err != nil {
			return errAgyResult
		}
		if out.buf.Len() >= out.max {
			return errors.New("Antigravity output exceeded the channel limit.")
		}
		result, err := parseAgyChat(out.buf.Bytes(), saved, seq)
		if err != nil {
			return err
		}
		if saved == "" {
			if err = s.store.BindWorkerThread(ctx, m, result.ConversationID); err != nil {
				return errors.New("Could not bind the private Antigravity conversation. Check the current employee.")
			}
		}
		return s.deliverWorkerReply(ctx, m, seq, result.Response)
	}, nil
}
