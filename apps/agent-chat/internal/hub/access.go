package hub

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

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
