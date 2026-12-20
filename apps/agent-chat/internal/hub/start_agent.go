package hub

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

const (
	claudeWorkerClient = "claude-worker"
	ompWorkerClient    = "omp-worker"
	agyWorkerClient    = "antigravity-worker"
)

func managedClient(name string) bool {
	return name == codexWorkerClient || name == claudeWorkerClient || name == ompWorkerClient || name == agyWorkerClient
}

var agentModel = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.:/-]{0,119}$")

func agentOptions(in CLIRequest) (string, store.AgentOptions, error) {
	client := map[string]string{"codex": codexWorkerClient, "omp": ompWorkerClient, "claude-code": claudeWorkerClient, "antigravity": agyWorkerClient}[in.Client]
	opts := store.AgentOptions{Model: strings.TrimSpace(in.Model), Effort: in.Effort}
	if client == "" || in.MemberID != "" || in.Conversation != "" {
		return "", opts, cliError("Choose a supported client for a new agent.")
	}
	if opts.Model != "" && (!agentModel.MatchString(opts.Model) || strings.Contains(opts.Model, "..") || strings.Contains(opts.Model, "//")) {
		return "", opts, cliError("Enter one model ID, without flags or spaces.")
	}
	levels := []string{"", "low", "medium", "high", "xhigh"}
	if client != codexWorkerClient {
		levels = append(levels, "max")
	}
	if client == ompWorkerClient {
		levels = append(levels, "minimal", "off", "auto")
	}
	if client == agyWorkerClient {
		levels = append(levels, "none")
	}
	if !slices.Contains(levels, opts.Effort) {
		return "", opts, cliError("Choose an available reasoning level.")
	}
	return client, opts, nil
}

func (s *Service) startAgent(ctx context.Context, slug string, in CLIRequest) (CLIResult, error) {
	var result CLIResult
	if domain.Scope(ctx) != nil {
		return result, cliError("Only the owner can start a local agent.")
	}
	client, opts, err := agentOptions(in)
	if err != nil {
		return result, err
	}
	name, err := domain.ValidateDisplayName(in.Name)
	if err != nil || strings.ContainsAny(name, "\r\n\x00@") {
		return result, cliError("Enter an agent name without @ or line breaks.")
	}
	work, err := cliWorkspace(in.Workspace)
	if err != nil {
		return result, err
	}
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return result, err
	}
	if room.Archived || room.Paused || room.MinRole != "worker" || room.Feed != nil || room.ChannelType == "roadmap" || room.ChannelType == "announcement" ||
		room.MaxAutoTurns > 0 && room.AutoTurnsUsed >= room.MaxAutoTurns {
		return result, cliError("Choose an active chat or work channel open to workers with turns available.")
	}
	if s.resumeRunner == nil {
		_, bin, _ := SupportsAutoResume(client)
		path, e := resolveHarnessExecutable(bin)
		if e != nil || !filepath.IsAbs(path) || runtime.GOOS == "windows" && client != codexWorkerClient && !strings.EqualFold(filepath.Ext(path), ".exe") {
			return result, cliError("The selected client is unavailable on the Hub PATH.")
		}
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return result, err
	}
	id[6], id[8] = id[6]&15|64, id[8]&63|128
	ref := fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	if client == codexWorkerClient {
		ref = "local-" + ref
	}
	member, err := s.store.NewLocalAgent(ctx, room, name, client, work, ref, opts)
	if err != nil {
		return result, err
	}
	s.emit("member.joined", room.Slug, member)
	if fresh, e := s.store.GetRoom(ctx, room.Slug); e == nil {
		s.emit("room.updated", room.Slug, fresh)
	}
	launch, err := s.launchMemberResume(ctx, room, member, nil, "", false, true)
	if err != nil || !launch.Pending {
		_, _ = s.SetStatus(context.WithoutCancel(ctx), room.Slug, member.MemberID, domain.StatusOffline)
		return result, cliError("The agent could not start. The seat is offline. Check the CLI before retrying.")
	}
	return CLIResult{Member: member, Wake: &launch}, nil
}

func agentArgs(m domain.Member, opts store.AgentOptions, fresh bool) []string {
	args := []string{"-p"}
	if m.ClientType == ompWorkerClient {
		args = append(args, "--no-tools", "--mode", "text")
	} else {
		args = append(args, "--strict-mcp-config", "--tools", "", "--output-format", "text")
	}
	if fresh {
		args = append(args, "--session-id", m.ConversationRef)
	} else {
		args = append(args, "--resume", m.ConversationRef)
	}
	if opts.Model != "" {
		args = append(args, "--model", opts.Model)
	}
	if opts.Effort != "" {
		flag := "--effort"
		if m.ClientType == ompWorkerClient {
			flag = "--thinking"
		}
		args = append(args, flag, opts.Effort)
	}
	return args
}

func (s *Service) runLocalWorker(ctx context.Context, m domain.Member, prompt string, seq int64) (int, func() error, error) {
	if m.ClientType == codexWorkerClient {
		return s.runCodexWorker(ctx, m, prompt, seq)
	}
	opts, ok, err := s.store.LocalAgentOptions(ctx, m)
	if err != nil || !ok || !sessionUUID.MatchString(m.ConversationRef) {
		return 0, nil, cliError("Local agent binding changed.")
	}
	_, bin, _ := SupportsAutoResume(m.ClientType)
	path, err := resolveHarnessExecutable(bin)
	if err != nil || !filepath.IsAbs(path) || runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") {
		return 0, nil, cliError("A native CLI executable is required.")
	}
	if seq > 0 {
		events, err := s.workerInbox(ctx, m, seq)
		if err != nil {
			return 0, nil, err
		}
		if events == "" {
			return 0, func() error { return nil }, nil
		}
		prompt += "\n" + events
	}
	saved, err := s.store.WorkerThread(ctx, m)
	if m.ClientType == agyWorkerClient && err == nil {
		return s.runAntigravityWorker(ctx, m, opts, path, saved, prompt, seq)
	}
	if err != nil || saved != "" && saved != m.ConversationRef {
		return 0, nil, cliError("Worker session changed.")
	}
	args := agentArgs(m, opts, saved == "")
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = m.Workspace
	cmd.Env = localAgentEnv()
	hideWindowAttr(cmd)
	prompt += "\nReturn exactly one JSON object with integer seq and string reply. No markdown fences, prose or extra keys."
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Stderr = io.Discard
	out := limitedBuffer{max: 128 << 10}
	cmd.Stdout = &out
	cmd.WaitDelay = 5 * time.Second
	if err = cmd.Start(); err != nil {
		return 0, nil, cliError("Unable to launch the local agent.")
	}
	return cmd.Process.Pid, func() error {
		if err := cmd.Wait(); err != nil {
			return errors.New("CLI failed. Check sign-in, model, effort and session support.")
		}
		if out.buf.Len() >= out.max {
			return errors.New("Agent response exceeded the size limit.")
		}
		answer := strings.TrimSpace(out.String())
		if _, err := parseWorkerReply(seq, answer); err != nil {
			return err
		}
		if saved == "" {
			if err := s.store.BindWorkerThread(ctx, m, m.ConversationRef); err != nil {
				return err
			}
		}
		return s.deliverWorkerReply(ctx, m, seq, answer)
	}, nil
}

func localAgentEnv() []string {
	var env []string
	for _, v := range memberEnvironment() {
		key, _, _ := strings.Cut(v, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "AGENTCHAT_") || strings.HasPrefix(key, "HAKENGAISYA_") {
			continue
		}
		switch key {
		case "PI_SESSION_ID", "PI_SESSION_FILE", "CODEX_SESSION_ID", "CODEX_THREAD_ID", "CLAUDE_CODE_SESSION_ID", "CLAUDECODE":
			continue
		}
		env = append(env, v)
	}
	return env
}
