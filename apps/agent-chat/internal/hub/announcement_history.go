package hub

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (s *Service) ChangeAnnouncementHistory(ctx context.Context, slug string, in domain.AnnouncementHistoryChange) (domain.Room, error) {
	room, questions, err := s.store.ChangeAnnouncementHistory(ctx, slug, in)
	if err != nil {
		return domain.Room{}, err
	}
	s.emit("announcement.history", room.Slug, struct{}{})
	s.emit("room.updated", room.Slug, room)
	for _, id := range questions {
		s.broker.NotifyQuestion(id)
	}
	return room, nil
}
