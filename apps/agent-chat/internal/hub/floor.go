package hub

import (
	"context"
	"fmt"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// StartFloorKeeper hands the floor of queue channels on when its holder stays silent (D50).
func (s *Service) StartFloorKeeper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.expireFloors(ctx)
			}
		}
	}()
}

func (s *Service) expireFloors(ctx context.Context) {
	handoffs, err := s.store.ExpireFloors(ctx, time.Now().UTC())
	if err != nil {
		return
	}
	for _, h := range handoffs {
		if h.Member != "" {
			s.announceFloor(ctx, h)
		} else if r, err := s.store.GetRoom(ctx, h.Room); err == nil {
			s.emit("room.updated", r.Slug, r)
		}
	}
}

// announceFloor tells the queue member given the floor that it may speak now. The notice comes
// from the channel's Floor system member, wakes only that member and uses no chat turn. A pass
// arrives in the passing member's invitation scope, which cannot author a system post, so the
// notice is posted by the Hub itself.
func (s *Service) announceFloor(ctx context.Context, h domain.FloorHandoff) {
	ctx = domain.WithAccess(ctx, nil)
	next, err := s.store.GetMember(ctx, h.Room, h.Member)
	if err != nil {
		return
	}
	author, err := s.store.EnsureFloorMember(ctx, h.Room)
	if err != nil {
		return
	}
	_, _ = s.PostMessage(ctx, domain.PostMessageInput{
		Room:     h.Room,
		MemberID: author,
		Content: fmt.Sprintf("@%s it is your turn to speak. You hold the floor for %d minutes; post kind pass to hand it on.",
			next.DisplayName, int(domain.FloorIdle/time.Minute)),
		Control: &domain.PostControlOptions{
			SystemAuthor:          true,
			BypassChatGuards:      true,
			SkipAutoTurnCount:     true,
			SuppressBroadcastWake: true,
			OverrideMentions:      []string{h.Member},
		},
	})
}
