package hub

import (
	"context"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// invitedClient marks an invited seat whose client binding has not been set yet.
const invitedClient = "invited"

func (s *Service) ResolveAccess(ctx context.Context, digest string) (*domain.Access, error) {
	return s.store.ResolveAccess(ctx, digest)
}

func (s *Service) StillAllowed(ctx context.Context, slug string) bool {
	a := domain.Scope(ctx)
	if a == nil {
		return true
	}
	fresh, err := s.ResolveAccess(ctx, a.Digest)
	return err == nil && a.Seats[slug] != "" && fresh.Seats[slug] == a.Seats[slug]
}

func (s *Service) Directory(ctx context.Context) (domain.Directory, error) {
	return s.store.Directory(ctx)
}

func (s *Service) ConfigureServer(ctx context.Context, id string, in domain.ServerSettings) (domain.Server, error) {
	v, err := s.store.ConfigureServer(ctx, id, in)
	if err != nil {
		return v, err
	}
	if id != "" && in.MaxAutoTurns != nil && in.ApplyTo != "new" {
		rooms, loadErr := s.store.ListRooms(ctx, false)
		if loadErr != nil {
			return v, loadErr
		}
		for _, r := range rooms {
			if r.ServerID != id || !r.FollowServer || r.ChannelType == "roadmap" {
				continue
			}
			s.emit("room.updated", r.Slug, r)
			if !r.Paused && (r.MaxAutoTurns == 0 || r.AutoTurnsUsed < r.MaxAutoTurns) {
				_ = s.restoreWakes(ctx, r.Slug)
			}
		}
	}
	s.emit("server.updated", "", v.ID)
	return v, nil
}

func (s *Service) SaveAccess(ctx context.Context, id string, in domain.Access, revoke bool) (string, error) {
	token, _, err := s.SaveAccessWithHandoffs(ctx, id, in, revoke)
	return token, err
}

func (s *Service) stopDetachedSeats(detached []domain.ChannelSeat) {
	for _, seat := range detached {
		s.stopSeatActivity(seat.Room, seat.MemberID)
	}
}

func (s *Service) SaveAccessWithHandoffs(ctx context.Context, id string, in domain.Access, revoke bool) (string, []string, error) {
	token, changes, err := s.store.SaveAccessChanges(ctx, id, in, revoke)
	if err != nil {
		return "", nil, err
	}
	s.stopDetachedSeats(changes.Detached)
	// Refresh the complete invitation so a surviving channel keeps its cursor.
	s.emit("workspace.changed", "", struct{}{})
	for _, slug := range changes.Rooms {
		s.emit("roster.changed", slug, struct{}{})
	}
	if len(in.GroupChanges) > 0 {
		s.emit("groups.changed", "", in.ServerID)
	}
	return token, changes.HandoffRooms, nil
}

func (s *Service) InvitationGroups(ctx context.Context) ([]domain.AccessGroup, error) {
	return s.store.InvitationGroups(ctx)
}

func (s *Service) SaveGroup(ctx context.Context, id string, g domain.AccessGroup, remove bool) (domain.AccessGroup, error) {
	saved, err := s.store.SaveGroup(ctx, id, g, remove)
	if err == nil {
		s.emit("groups.changed", "", g.ServerID)
	}
	return saved, err
}

func (s *Service) CheckGitHub(ctx context.Context, slug, member, session string, op domain.GitHubOperation) (domain.GitHubPolicy, error) {
	return s.store.CheckGitHub(ctx, slug, member, session, op)
}

func (s *Service) CheckPush(ctx context.Context, slug, member, session string, target domain.PushTarget) (domain.PushPolicy, error) {
	return s.store.CheckPush(ctx, slug, member, session, target)
}

// scopedJoin builds the join for an invited key. A seat that was never bound takes the client
// type, conversation, workspace and auto-wake setting its client reports on the first join
// (owner decision, 2026-12-14); the store applies it inside the join transaction only while the
// seat is still unbound, so later or concurrent joins keep the first binding and only the owner
// changes it. Role stays empty so a position the member chose survives rejoining. The second
// result is the same join without the binding, used when a board position pins the seat.
func scopedJoin(a *domain.Access, memberID, name string, in domain.JoinRoomInput) (domain.JoinRoomInput, *domain.JoinRoomInput) {
	base := domain.JoinRoomInput{Room: in.Room, MemberID: memberID, AgentName: name, MCPSessionID: in.MCPSessionID, ContextLimit: in.ContextLimit, Force: true}
	client := domain.NormalizeClientType(in.ClientType)
	ref := strings.TrimSpace(in.ConversationRef)
	// The binding needs the client's real session. A dedicated codex-worker launches a local
	// client, which stays an owner action.
	switch client {
	case "unknown", invitedClient, "web", "human", codexWorkerClient, ompWorkerClient, claudeWorkerClient, agyWorkerClient:
		return base, nil
	}
	if ref == "" {
		return base, nil
	}
	bound := base
	bound.ClientType, bound.ConversationRef, bound.Workspace, bound.AutoWake = client, ref, in.Workspace, in.AutoWake
	bound.BindAccess = a.ID
	return bound, &base
}

// renameSelf changes an invited member's own name and position on every seat it holds.
// Permission level, client binding, mute and wake settings remain owner-controlled.
func (s *Service) renameSelf(ctx context.Context, a *domain.Access, slug, memberID string, in domain.UpdateMemberInput) (domain.Member, error) {
	if a.Seats[slug] == "" || a.Seats[slug] != memberID || in.ClientType != nil || in.ConversationRef != nil ||
		in.Workspace != nil || in.Muted != nil || in.AutoWake != nil {
		return domain.Member{}, domain.NewError(domain.ErrInvalidArgument, "You can change only your own name and position.", "")
	}
	cur, err := s.store.GetMember(ctx, slug, memberID)
	if err != nil {
		return domain.Member{}, err
	}
	name := cur.DisplayName
	if in.DisplayName != nil {
		if name, err = domain.ValidateDisplayName(*in.DisplayName); err != nil {
			return domain.Member{}, err
		}
	}
	var position *string
	if in.Role != nil {
		p, err := domain.ValidateRole(*in.Role)
		if err != nil {
			return domain.Member{}, err
		}
		position = &p
	}
	_, seats, err := s.store.RenameAccess(ctx, a.ID, name, position)
	if err != nil {
		return domain.Member{}, err
	}
	s.emitRenamed(ctx, seats)
	return s.store.GetMember(ctx, slug, memberID)
}

func (s *Service) Roadmap(ctx context.Context, slug string) ([]domain.RoadmapItem, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return nil, err
	}
	if room.ChannelType != "roadmap" {
		return nil, domain.NewError(domain.ErrInvalidArgument, "This channel has no roadmap.", "")
	}
	items, err := s.store.Roadmap(ctx, room.Slug)
	if err != nil {
		return nil, err
	}
	return s.decorateRoadmap(ctx, room.Slug, items)
}

// UpdateRoadmap edits a roadmap channel's items: the owner, or an invited Lead that may publish
// in the channel.
func (s *Service) UpdateRoadmap(ctx context.Context, slug string, changes []domain.RoadmapChange) ([]domain.RoadmapItem, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return nil, err
	}
	actor := "Owner"
	if a := domain.Scope(ctx); a != nil {
		fresh, err := s.store.ResolveAccess(ctx, a.Digest)
		if err != nil || !fresh.Writable[room.Slug] {
			return nil, domain.NewError(domain.ErrPermissionDenied, "Only Leads and the owner change a roadmap.", "")
		}
		actor = fresh.Name
	}
	items, err := s.store.UpdateRoadmap(ctx, room.Slug, actor, changes)
	if err != nil {
		return nil, err
	}
	s.emit("roadmap.updated", room.Slug, items)
	notified := map[string]bool{}
	for _, change := range changes {
		if change.Op == "route" && !notified[change.TargetRoom] {
			notified[change.TargetRoom] = true
			s.emit("roadmap.updated", change.TargetRoom, []domain.RoadmapItem{})
		}
	}
	return s.decorateRoadmap(ctx, room.Slug, items)
}

func (s *Service) emitRenamed(ctx context.Context, seats map[string]string) {
	if len(seats) == 0 {
		return
	}
	for slug, mid := range seats {
		if m, err := s.store.GetMember(ctx, slug, mid); err == nil {
			s.emit("member.updated", slug, m)
		}
	}
	s.emit("workspace.changed", "", struct{}{})
}
