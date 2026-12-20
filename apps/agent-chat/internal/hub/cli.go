package hub

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/installer"
	"github.com/agent-chat/agent-chat/internal/profile"
)

type LocalClient struct {
	Client     string `json:"client"`
	Command    string `json:"command"`
	Path       string `json:"path,omitempty"`
	Resume     bool   `json:"resume"`
	Registered bool   `json:"registered"`
	Paired     bool   `json:"paired"`
}

type CLIRequest struct {
	Name          string `json:"name,omitempty"`
	Model         string `json:"model,omitempty"`
	Effort        string `json:"effort,omitempty"`
	Action        string `json:"action"`
	Original      string `json:"original_conversation,omitempty"`
	ConfirmImport bool   `json:"confirm_import,omitempty"`
	Client        string `json:"client"`
	MemberID      string `json:"member_id,omitempty"`
	Conversation  string `json:"conversation_ref,omitempty"`
	Workspace     string `json:"workspace,omitempty"`
}

type CLIResult struct {
	Member domain.Member            `json:"member"`
	Wake   *domain.WakeMemberResult `json:"wake,omitempty"`
	Switch *AntigravitySwitch       `json:"switch,omitempty"`
}

func inspectClient(name string) LocalClient {
	_, command, _ := canonicalHarness(name)
	_, _, supported := SupportsAutoResume(name)
	path, err := resolveHarnessExecutable(command)
	if err != nil || !filepath.IsAbs(path) {
		path = ""
	}
	registered, paired := installer.ClientRegistration(command)
	return LocalClient{Client: name, Command: command, Path: path, Resume: supported, Registered: registered, Paired: paired}
}

// Discovery checks file metadata and registration, never account or conversation data.
func LocalClients() []LocalClient {
	var result []LocalClient
	for _, name := range []string{"omp", "codex", "claude-code", "antigravity"} {
		result = append(result, inspectClient(name))
	}
	return result
}

func cliError(msg string) error { return domain.NewError(domain.ErrInvalidArgument, msg, "") }

var sessionUUID = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")

func cliWorkspace(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") ||
		strings.ContainsAny(path, "\x00\n\r") || len(path) > 500 {
		return "", cliError("Choose an absolute local workspace folder.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", cliError("The workspace folder is unavailable on this computer.")
	}
	return filepath.Clean(path), nil
}

func (s *Service) TaskUsageSources(ctx context.Context, slug string) ([]domain.TaskUsageSource, error) {
	return s.store.TaskUsageSources(ctx, slug)
}

func (s *Service) SetTaskUsage(ctx context.Context, slug string, input domain.TaskUsageSetting) error {
	if input.Enabled != nil && *input.Enabled && s.sessionHome == "" {
		return cliError("No local session folder is available.")
	}
	return s.store.SetTaskUsage(ctx, slug, input)
}

func (s *Service) LocalCLI(ctx context.Context, slug string, in CLIRequest) (CLIResult, error) {
	empty := CLIResult{}
	client, _, err := canonicalHarness(in.Client)
	if err != nil || client != in.Client || domain.Scope(ctx) != nil {
		return empty, cliError("Select a supported local CLI as the owner.")
	}
	if in.Action == "start" {
		return s.startAgent(ctx, slug, in)
	}
	s.mu.RLock()
	url := s.hubURL
	s.mu.RUnlock()
	if url != profile.Current.DefaultHubURL {
		return empty, cliError("Client pairings require the default local Hub address.")
	}
	info := inspectClient(client)
	if info.Path == "" || !info.Resume {
		return empty, cliError("This Hub cannot resume the selected CLI. Check the installed version and PATH.")
	}
	if runtime.GOOS == "windows" && client == "antigravity" && !strings.EqualFold(filepath.Ext(info.Path), ".exe") {
		return empty, cliError("Antigravity requires a native CLI executable.")
	}
	if !info.Registered || !info.Paired {
		return empty, cliError("Register and pair the client with this Hub before connecting.")
	}
	key, err := installer.ClientToken(info.Command)
	if err != nil {
		return empty, cliError("The saved client pairing is unreadable. Pair this client again.")
	}
	a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil || a.Seats[slug] == "" || !a.Writable[slug] {
		return empty, cliError("The paired invitation has no writable seat in this channel. Check its server and channel access.")
	}
	return s.connectCLI(ctx, a, slug, in)
}

func (s *Service) connectCLI(ctx context.Context, a *domain.Access, slug string, in CLIRequest) (CLIResult, error) {
	var result CLIResult
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return result, err
	}
	if !a.CanWrite(room) || room.Feed != nil || room.ChannelType == "roadmap" || room.ChannelType == "announcement" {
		return result, cliError("Select a writable chat channel for this client.")
	}
	m, err := s.store.GetMember(ctx, slug, a.Seats[slug])
	if err != nil || m.IsHuman || m.Removed {
		return result, cliError("This client no longer has an agent seat here.")
	}
	if in.Action == "inspect" {
		return CLIResult{Member: m}, nil
	}
	if in.Action == "switch_cli" || in.Action == "inspect_switch" {
		return s.switchAntigravityCLI(ctx, a, room, m, in)
	}
	if in.Action != "connect" && in.Action != "wake" || in.MemberID != m.MemberID {
		return result, cliError("The selected member has changed. Check this pairing again.")
	}
	if room.Paused || m.Muted || room.MaxAutoTurns > 0 && room.AutoTurnsUsed >= room.MaxAutoTurns {
		return result, cliError("Resume the channel, check its turn limit and unmute the member first.")
	}
	if !sessionUUID.MatchString(in.Conversation) {
		return result, cliError("Enter the complete CLI session UUID. Names, paths and partial IDs are not supported.")
	}
	ref := strings.ToLower(in.Conversation)
	workspace, err := cliWorkspace(in.Workspace)
	if err != nil {
		return result, err
	}
	if in.Client == "antigravity" && diagnoseAntigravityDesktopSession(ref, "") != "" {
		return result, cliError("This session exists only in Antigravity Desktop. Select a CLI session.")
	}
	if err = s.validateAutoWakeConfig(in.Client, ref); err != nil {
		return result, err
	}
	if m.ClientType != invitedClient && (m.ClientType != in.Client || !strings.EqualFold(m.ConversationRef, ref) || filepath.Clean(m.Workspace) != workspace) {
		return result, cliError("This seat is already bound. Select the original conversation or another paired seat.")
	}
	if m.MCPSessionID != "" && s.snapshotActiveSessions()[m.MCPSessionID] {
		return result, cliError("This member is connected to an active MCP client.")
	}
	next := m
	next.ClientType, next.ConversationRef, next.Workspace = in.Client, ref, workspace
	if active, _ := s.isSessionActiveAcrossRooms(ctx, next); active {
		return result, cliError("This member or conversation is active. Wait until it is idle.")
	}
	if in.Action == "connect" {
		if m.ClientType != invitedClient || m.AutoWake {
			return result, cliError("Only an unbound, idle invitation can be connected.")
		}
		result.Member, err = s.store.ConnectCLI(ctx, a, m, next)
		if err == nil {
			s.emit("member.updated", slug, result.Member)
		}
		return result, err
	}
	if m.ClientType == invitedClient {
		return result, cliError("Connect this session before waking it.")
	}
	siblings, err := s.store.ListMembersByConversationRef(ctx, ref)
	if err != nil {
		return result, err
	}
	for _, sibling := range siblings {
		if a.Seats[sibling.RoomSlug] != sibling.MemberID || sibling.ClientType != m.ClientType || filepath.Clean(sibling.Workspace) != workspace {
			return result, cliError("This session has a conflicting member or workspace binding.")
		}
	}
	// An explicit owner wake may start a sleeping seat without bypassing the cooldown.
	wake, err := s.WakeMember(ctx, domain.WakeMemberInput{Room: room.Slug, MemberID: m.MemberID, Reason: "Owner requested a CLI resume from App settings.", Force: m.Status == domain.StatusOffline})
	if err != nil {
		return result, err
	}
	return CLIResult{Member: m, Wake: &wake}, nil
}
