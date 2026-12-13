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

func (s *Service) SaveServer(ctx context.Context, id, name string) (domain.Server, error) {
	v, err := s.store.SaveServer(ctx, id, name)
	if err == nil {
		s.emit("workspace.changed", "", v.ID)
	}
	return v, err
}

func (s *Service) SaveAccess(ctx context.Context, id string, in domain.Access, revoke bool) (string, error) {
	token, err := s.store.SaveAccess(ctx, id, in, revoke)
	if err == nil {
		s.emit("workspace.changed", "", struct{}{})
	}
	return token, err
}

// claimName names an unclaimed invitation after the name its client reports on first join.
func (s *Service) claimName(ctx context.Context, a *domain.Access, reported string) (string, error) {
	name, err := domain.ValidateDisplayName(reported)
	if err != nil {
		return "", domain.NewError(domain.ErrInvalidArgument, "This invitation has no name yet.", "Join with agent_name set to the name you want to use.")
	}
	stored, seats, err := s.store.RenameAccess(ctx, a.ID, name, nil, true)
	if err != nil {
		return "", err
	}
	s.emitRenamed(ctx, seats)
	return stored, nil
}

// scopedJoin builds the join for an invited key. A seat that was never bound takes the client
// type, conversation, workspace and auto-wake setting its client reports on the first join
// (owner decision, 2026-12-14); afterwards the stored binding is kept and only the owner
// changes it. Role stays empty so a position the member chose survives rejoining. The second
// result is the same join without the binding, used when a board position pins the seat.
func (s *Service) scopedJoin(ctx context.Context, a *domain.Access, memberID, name string, in domain.JoinRoomInput) (domain.JoinRoomInput, *domain.JoinRoomInput, error) {
	base := domain.JoinRoomInput{Room: in.Room, MemberID: memberID, AgentName: name, MCPSessionID: in.MCPSessionID, ContextLimit: in.ContextLimit, Force: true}
	cur, err := s.store.GetMember(ctx, in.Room, memberID)
	if err != nil {
		return base, nil, err
	}
	if cur.ClientType != invitedClient {
		return base, nil, nil
	}
	unbound := base
	unbound.ClientType, unbound.ConversationRef = invitedClient, a.ID
	client := domain.NormalizeClientType(in.ClientType)
	switch client {
	case "unknown", invitedClient, "web", "human":
		return unbound, nil, nil
	}
	ref := strings.TrimSpace(in.ConversationRef)
	if ref == "" {
		ref = a.ID
	} else if taken, err := s.store.ConversationBoundElsewhere(ctx, ref, a.ID); err != nil {
		return base, nil, err
	} else if taken {
		return base, nil, domain.NewError(domain.ErrInvalidArgument, "This conversation is already bound to another member.", "Join with your own conversation_ref.")
	}
	bound := base
	bound.ClientType, bound.ConversationRef, bound.Workspace, bound.AutoWake = client, ref, in.Workspace, in.AutoWake
	return bound, &unbound, nil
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
	_, seats, err := s.store.RenameAccess(ctx, a.ID, name, position, false)
	if err != nil {
		return domain.Member{}, err
	}
	s.emitRenamed(ctx, seats)
	return s.store.GetMember(ctx, slug, memberID)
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
