package hub

import (
	"context"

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
	return s.store.WorkHistory(ctx, q, actor, session)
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
