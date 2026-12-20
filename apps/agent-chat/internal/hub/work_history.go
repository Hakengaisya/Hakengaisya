package hub

import (
	"context"
	"maps"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (s *Service) WorkHistory(ctx context.Context, q domain.HistoryQuery, actor, session string) (domain.WorkHistory, error) {
	if q.Room != "" {
		room, err := s.store.GetRoom(ctx, q.Room)
		if err != nil {
			return domain.WorkHistory{}, err
		}
		if err := checkWorkChannel(room); err != nil {
			return domain.WorkHistory{}, err
		}
		q.Room = room.Slug
		if domain.Scope(ctx) == nil {
			if q.Server != "" && q.Server != room.ServerID {
				return domain.WorkHistory{}, domain.NewError(domain.ErrRoomMismatch, "Select a room in this server.", "")
			}
			q.Server = room.ServerID
		}
	}
	out, err := s.store.WorkHistory(ctx, q, actor, session)
	if err != nil {
		return domain.WorkHistory{}, err
	}
	if a := domain.Scope(ctx); a != nil && (q.IncludeProjects || q.Project != "") {
		fresh, err := s.ResolveAccess(ctx, a.Digest)
		if err != nil || fresh.ID != a.ID || fresh.Role != a.Role || fresh.ServerID != a.ServerID ||
			!maps.Equal(fresh.Seats, a.Seats) || !maps.Equal(fresh.Writable, a.Writable) || !slices.Equal(fresh.Work, a.Work) {
			return domain.WorkHistory{}, domain.NewError(domain.ErrPermissionDenied, "Your project access changed. Refresh history.", "")
		}
	}
	return out, nil
}

func (s *Service) AppendWorkNote(ctx context.Context, room, actor, session string, in domain.NoteInput) (domain.WorkNote, error) {
	slug, err := domain.ValidateSlug(room)
	if err != nil {
		return domain.WorkNote{}, err
	}
	note, err := s.store.AppendWorkNote(ctx, slug, actor, session, in)
	if err == nil && !note.Reused {
		// No note text or role-specific details go into channel broadcasts.
		s.emit("work_history.updated", slug, struct{}{})
	}
	return note, err
}
