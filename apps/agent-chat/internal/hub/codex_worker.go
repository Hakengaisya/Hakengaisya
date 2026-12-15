package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
)

// A worker has an exclusive Codex thread. Its conversation_ref is the logical
// AgentChat binding, never the thread ID sent to the app server.
const codexWorkerClient = "codex-worker"

type codexWorker struct {
	binding  domain.Member
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	events   chan rpcMessage
	stopped  chan struct{}
	stopOnce sync.Once
	// The session-level wake gate admits a single turn at a time.
	threadID  string
	requestID int
	model     string
	effort    string
	answer    string
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
	Result struct {
		Data []struct {
			ID      string `json:"id"`
			Default bool   `json:"isDefault"`
			Effort  string `json:"defaultReasoningEffort"`
		} `json:"data"`
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	} `json:"result"`
	Params struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		Item     struct {
			Type  string `json:"type"`
			Text  string `json:"text"`
			Phase string `json:"phase"`
		} `json:"item"`
		Turn struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	} `json:"params"`
}

func startWorker(cmd *exec.Cmd, m domain.Member) (*codexWorker, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, fmt.Errorf("start Codex app-server: %w", err)
	}
	w := &codexWorker{binding: m, cmd: cmd, stdin: stdin, stopped: make(chan struct{}), events: make(chan rpcMessage, 16)}
	go w.read(stdout)
	return w, nil
}

func (w *codexWorker) stop() {
	w.stopOnce.Do(func() {
		close(w.stopped)
		_ = w.cmd.Process.Kill()
		_ = w.stdin.Close()
	})
}

// Drain notifications while idle, avoiding a full stdout pipe. Never log model
// output, request parameters, credentials or launch environment.
func (w *codexWorker) read(out io.Reader) {
	defer func() {
		w.stop()
		_ = w.cmd.Wait()
		close(w.events)
	}()
	lines := bufio.NewScanner(out)
	lines.Buffer(make([]byte, 64*1024), 64<<20)
	for lines.Scan() {
		var e rpcMessage
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			return
		}
		if len(e.ID) == 0 && e.Method != "turn/completed" &&
			!(e.Method == "item/completed" && e.Params.Item.Type == "agentMessage" && e.Params.Item.Phase != "commentary") {
			continue
		}
		select {
		case w.events <- e:
		case <-w.stopped:
			return
		}
	}
}

func (w *codexWorker) receive() (rpcMessage, error) {
	for e := range w.events {
		if e.Method != "" && len(e.ID) != 0 {
			// This is a non-interactive client. A required approval must never
			// be silently granted or replaced with a less restrictive policy.
			err := json.NewEncoder(w.stdin).Encode(map[string]any{
				"id": e.ID, "error": map[string]any{"code": -32601, "message": profile.Current.AppName + " worker cannot answer interactive requests"},
			})
			if err != nil {
				return rpcMessage{}, err
			}
			continue
		}
		return e, nil
	}
	return rpcMessage{}, errors.New("Codex app-server disconnected before confirming the turn")
}

func (w *codexWorker) call(method string, params any) (rpcMessage, error) {
	w.requestID++
	err := json.NewEncoder(w.stdin).Encode(map[string]any{"id": w.requestID, "method": method, "params": params})
	if err != nil {
		return rpcMessage{}, err
	}
	e, err := w.receive()
	if err != nil {
		return rpcMessage{}, err
	}
	if string(e.ID) != strconv.Itoa(w.requestID) {
		return rpcMessage{}, fmt.Errorf("unexpected Codex response to %s", method)
	}
	if e.Error != nil {
		return rpcMessage{}, fmt.Errorf("Codex %s failed (RPC %d)", method, e.Error.Code)
	}
	return e, nil
}

func (w *codexWorker) openThread(saved string) (string, error) {
	clientInfoName := strings.ReplaceAll(profile.Current.ServiceName, "-", "_")
	_, err := w.call("initialize", map[string]any{"clientInfo": map[string]string{"name": clientInfoName, "title": profile.Current.AppName, "version": "1"}})
	if err != nil {
		return "", err
	}
	if err = json.NewEncoder(w.stdin).Encode(map[string]string{"method": "initialized"}); err != nil {
		return "", err
	}
	method := "thread/start"
	opts := map[string]any{"cwd": w.binding.Workspace}
	if saved != "" {
		if strings.EqualFold(saved, w.binding.ConversationRef) {
			return "", errors.New("refusing to resume the desktop thread as a worker")
		}
		method = "thread/resume"
		opts["threadId"] = saved
	}
	reply, err := w.call(method, opts)
	if err != nil {
		return "", err
	}
	id := reply.Result.Thread.ID
	if id == "" || strings.EqualFold(id, w.binding.ConversationRef) || (saved != "" && saved != id) {
		return "", errors.New("Codex returned a mismatched worker thread")
	}
	return id, nil
}

var errModelUnavailable = errors.New("configured model is unavailable for the Codex CLI account")

func (w *codexWorker) turn(prompt string) error {
	err := w.startTurn(prompt)
	if !errors.Is(err, errModelUnavailable) || w.model != "" || w.effort != "" {
		return err
	}
	// Desktop and CLI accounts can have different catalogs. Only retry a
	// structured model rejection. Never replay a timeout or generic turn error.
	catalog, err := w.call("model/list", map[string]int{"limit": 100})
	if err != nil {
		return err
	}
	for _, candidate := range catalog.Result.Data {
		if candidate.Default && candidate.ID != "" {
			w.model, w.effort = candidate.ID, candidate.Effort
			fmt.Fprintf(os.Stderr, "[%s Wake] configured model unavailable, using Codex CLI default %q for this worker\n", profile.Current.AppName, w.model)
			return w.startTurn(prompt)
		}
	}
	return errModelUnavailable
}

func (w *codexWorker) startTurn(prompt string) error {
	w.answer = ""
	params := map[string]any{
		"threadId": w.threadID, "input": []map[string]string{{"type": "text", "text": prompt}},
		"outputSchema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"seq", "reply"},
			"properties": map[string]any{"seq": map[string]string{"type": "integer"}, "reply": map[string]string{"type": "string"}},
		},
	}
	if w.model != "" {
		params["model"] = w.model
	}
	if w.effort != "" {
		params["effort"] = w.effort
	}
	reply, err := w.call("turn/start", params)
	if err != nil {
		return err
	}
	turnID := reply.Result.Turn.ID
	if turnID == "" {
		return errors.New("Codex did not return a turn ID")
	}
	for {
		e, err := w.receive()
		if err != nil {
			return err
		}
		if e.Method == "item/completed" && e.Params.ThreadID == w.threadID && e.Params.TurnID == turnID {
			w.answer = e.Params.Item.Text
			continue
		}
		if e.Method != "turn/completed" || e.Params.ThreadID != w.threadID || e.Params.Turn.ID != turnID {
			continue
		}
		if e.Params.Turn.Status != "completed" {
			var apiError struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(e.Params.Turn.Error.Message), &apiError) == nil && apiError.Error.Code == "model_not_found" {
				return errModelUnavailable
			}
			return fmt.Errorf("Codex worker turn ended with status %q", e.Params.Turn.Status)
		}
		return nil
	}
}

func (s *Service) closeWorker(id string) {
	s.workerMu.Lock()
	w := s.workers[id]
	delete(s.workers, id)
	s.workerMu.Unlock()
	if w != nil {
		w.stop()
	}
}

// CloseWakeWorkers releases only child processes and timers owned by this Hub.
func (s *Service) CloseWakeWorkers() {
	s.wakeMu.Lock()
	s.stopping = true
	for _, t := range s.wakeTimers {
		t.Stop()
	}
	s.wakeMu.Unlock()
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	for id, w := range s.workers {
		w.stop()
		delete(s.workers, id)
	}
	s.workers = nil
}

func (s *Service) workerFor(m domain.Member) (*codexWorker, error) {
	if !filepath.IsAbs(m.Workspace) {
		return nil, errors.New("codex-worker requires an absolute workspace directory")
	}
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	if s.workers == nil {
		return nil, errors.New(profile.Current.AppName + " is stopping")
	}
	if w := s.workers[m.MemberID]; w != nil {
		select {
		case <-w.stopped:
		default:
			if w.binding.ConversationRef == m.ConversationRef && w.binding.Workspace == m.Workspace {
				return w, nil
			}
			w.stop()
		}
		delete(s.workers, m.MemberID)
	}
	exe, err := resolveHarnessExecutable("codex")
	if err != nil {
		return nil, errors.New("codex executable not found on PATH")
	}
	s.mu.RLock()
	hubURL := s.hubURL
	s.mu.RUnlock()
	args := []string{"app-server", "--listen", "stdio://"}
	if strings.HasPrefix(m.ConversationRef, "local-") {
		args = append(args, "-c", "mcp_servers.hakengaisya-room.enabled=false", "-c", "mcp_servers.agent-chat.enabled=false")
	}
	cmd := wrapBatchCommandIfNeeded(context.Background(), exe, args)
	cmd.Dir = m.Workspace
	hideWindowAttr(cmd)
	hubEnvKey := profile.Current.EnvKey("HUB")
	tokenEnvKey := profile.Current.TokenEnvVar()
	// Never reuse the launching desktop client's identity, hub selection or owner key in nested tools.
	for _, v := range localAgentEnv() {
		key, _, _ := strings.Cut(v, "=")
		switch strings.ToUpper(key) {
		case "CODEX_THREAD_ID", "CODEX_SESSION_ID", hubEnvKey, tokenEnvKey, "AGENTCHAT_HUB":
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	if hubURL != "" {
		cmd.Env = append(cmd.Env, hubEnvKey+"="+hubURL)
	}
	w, err := startWorker(cmd, m)
	if err != nil {
		return nil, err
	}
	s.workers[m.MemberID] = w
	return w, nil
}

func (s *Service) runCodexWorker(ctx context.Context, m domain.Member, prompt string, seq int64) (int, func() error, error) {
	w, err := s.workerFor(m)
	if err != nil {
		return 0, nil, err
	}
	wait := func() (err error) {
		cancel := context.AfterFunc(ctx, w.stop)
		defer func() {
			cancel()
			if err != nil {
				w.stop()
			}
		}()
		saved, err := s.store.WorkerThread(ctx, m)
		if err != nil {
			return err
		}
		if w.threadID == "" {
			id, err := w.openThread(saved)
			if err != nil {
				return err
			}
			if saved == "" {
				if err = s.store.BindWorkerThread(ctx, m, id); err != nil {
					return err
				}
			}
			w.threadID = id
		} else if w.threadID != saved {
			return errors.New("Codex worker binding changed during wake")
		}
		if seq > 0 {
			events, err := s.workerInbox(ctx, m, seq)
			if err != nil {
				return err
			}
			if events == "" {
				return nil
			}
			prompt += "\n" + events
		}
		opts, managed, err := s.store.LocalAgentOptions(ctx, m)
		if err != nil {
			return err
		}
		if managed {
			w.model, w.effort = opts.Model, opts.Effort
		}
		if err := w.turn(prompt); err != nil {
			return err
		}
		return s.deliverWorkerReply(ctx, m, seq, w.answer)
	}
	return w.cmd.Process.Pid, wait, nil
}
