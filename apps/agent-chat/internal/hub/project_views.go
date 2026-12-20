package hub

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (s *Service) SaveProjectView(ctx context.Context, id string, in domain.ProjectViewInput) (domain.ProjectView, error) {
	affected := map[string]bool{}
	if id != "" {
		previous, err := s.store.ProjectViews(ctx, in.ServerID)
		if err != nil {
			return domain.ProjectView{}, err
		}
		for _, p := range previous {
			if p.ID == id {
				for _, slug := range p.Rooms {
					affected[slug] = true
				}
			}
		}
	}
	saved, err := s.store.SaveProjectView(ctx, id, in)
	if err != nil {
		return domain.ProjectView{}, err
	}
	// Use a content-free invalidation. Removed channels also need to drop the previous selection.
	for _, slug := range saved.Rooms {
		affected[slug] = true
	}
	for slug := range affected {
		s.emit("company.updated", slug, map[string]any{"revision": 0})
	}
	return saved, nil
}
