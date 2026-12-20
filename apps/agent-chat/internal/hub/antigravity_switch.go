package hub

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type AntigravitySwitch struct {
	State   string `json:"state"`
	Desktop bool   `json:"desktop_present"`
	CLI     bool   `json:"cli_present"`
}

func agySessionExists(home, app, id string) bool {
	if !sessionUUID.MatchString(id) || id == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	for _, ext := range []string{".db", ".pb"} {
		file := filepath.Join(home, ".gemini", app, "conversations", strings.ToLower(id)+ext)
		info, err := os.Lstat(file)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return true
		}
	}
	return false
}

// Inspect only the specified UUID. Never infer a destination from recency,
// enumerate private conversations or copy a live Desktop database.
func (s *Service) switchAntigravityCLI(ctx context.Context, a *domain.Access, room domain.Room, m domain.Member, in CLIRequest) (CLIResult, error) {
	var empty CLIResult
	if domain.Scope(ctx) != nil || a == nil || !a.CanWrite(room) || in.Client != "antigravity" || m.ClientType != in.Client || in.MemberID != m.MemberID || a.Seats[room.Slug] != m.MemberID ||
		m.RoomSlug != room.Slug || in.Original != m.ConversationRef || in.Workspace != m.Workspace || !sessionUUID.MatchString(in.Original) || in.Name != "" || in.Effort != "" || in.Model != "" {
		return empty, cliError("Select the original Antigravity member and refresh its workspace and conversation.")
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return empty, cliError("The local CLI conversation folder is unavailable.")
	}
	ref := strings.ToLower(in.Conversation)
	if ref == "" {
		ref = strings.ToLower(m.ConversationRef)
	}
	if !sessionUUID.MatchString(ref) || ref == "00000000-0000-0000-0000-000000000000" {
		return empty, cliError("Use a full CLI conversation UUID.")
	}
	bound, err := s.store.HasAntigravityCLI(ctx, m)
	if err != nil {
		return empty, err
	}
	status := &AntigravitySwitch{State: "import_required", Desktop: agySessionExists(home, "antigravity", m.ConversationRef), CLI: agySessionExists(home, "antigravity-cli", ref)}
	result := CLIResult{Member: m, Switch: status}
	if bound {
		if !strings.EqualFold(ref, m.ConversationRef) {
			return empty, cliError("This seat is already connected to a CLI conversation.")
		}
		status.State = "connected"
		if !status.CLI {
			status.State = "unavailable"
		}
		return result, nil
	}
	if status.CLI {
		status.State = "ready"
	}
	if in.Action == "inspect_switch" {
		return result, nil
	}
	if in.Action != "switch_cli" || !status.CLI {
		return empty, cliError("Import the selected conversation with agy /resume, then check its CLI UUID.")
	}
	if !strings.EqualFold(ref, m.ConversationRef) && !in.ConfirmImport {
		return empty, cliError("Confirm the imported CLI copy belongs to this employee.")
	}
	if !status.Desktop && !strings.EqualFold(ref, m.ConversationRef) {
		return empty, cliError("The original Desktop conversation is unavailable. Keep the current seat binding.")
	}
	if room.Archived || room.Paused || room.Feed != nil || m.Muted || m.Removed || m.IsHuman || room.MaxAutoTurns > 0 && room.AutoTurnsUsed >= room.MaxAutoTurns {
		return empty, cliError("Check channel access, the turn limit and the employee's status.")
	}
	if _, err := cliWorkspace(m.Workspace); err != nil {
		return empty, err
	}
	if m.MCPSessionID != "" && s.snapshotActiveSessions()[m.MCPSessionID] {
		return empty, cliError("Disconnect the original MCP conversation before switching.")
	}
	for _, id := range []string{m.ConversationRef, ref} {
		candidate := m
		candidate.ConversationRef = id
		if active, _ := s.isSessionActiveAcrossRooms(ctx, candidate); active {
			return empty, cliError("Stop the original listener and wait until this conversation is idle or offline.")
		}
	}
	if !agySessionExists(home, "antigravity-cli", ref) {
		return empty, cliError("The selected CLI conversation is no longer available.")
	}
	s.wakeMu.Lock()
	if s.stopping || s.wakeInFlight[sessionWakeKey("antigravity", m.ConversationRef)] || s.wakeInFlight[sessionWakeKey("antigravity", ref)] {
		s.wakeMu.Unlock()
		return empty, cliError("A CLI turn is still running. Wait for it to finish.")
	}
	updated, err := s.store.SwitchAntigravityCLI(ctx, a, m, ref)
	s.wakeMu.Unlock()
	if err != nil {
		return empty, err
	}
	s.resetListener(m.MemberID)
	s.emit("member.updated", room.Slug, updated)
	status.State = "connected"
	result.Member = updated
	return result, nil
}
