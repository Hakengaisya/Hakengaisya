package store

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Reuse active position slots so archived rows and completion history stay untouched.
func moveRoadmapItem(ctx context.Context, tx *sql.Tx, slug, actor string, now time.Time, c domain.RoadmapChange) error {
	if c.ID == "" || c.Phase == nil || c.BeforeID == nil || c.ExpectedUpdatedAt == nil || len(c.ExpectedOrder) == 0 ||
		c.MessageSource != nil || c.Acceptance != "" || c.TargetRoom != "" || c.ExpectedCompletedAt != nil || c.Title != nil ||
		c.Status != nil || c.Details != nil || *c.BeforeID == c.ID {
		return badInput("Move one active item with its timestamp, active order, destination phase and before_id.")
	}
	phase, err := validateRoadmapText("phase", *c.Phase, 0, 80)
	if err != nil {
		return err
	}
	items, err := roadmapItems(ctx, tx, slug)
	if err != nil {
		return err
	}
	stale := domain.NewError(domain.ErrRoomMismatch, "The list changed. Check the latest order and move again.", "")
	groups := map[string][]string{}
	var phases, order []string
	var slots []int
	positions := map[string]int{}
	archived := map[int]bool{}
	var moved domain.RoadmapItem
	origin := -1
	for _, item := range items {
		if item.Status == domain.RoadmapDone || item.ArchivedAt != nil {
			archived[item.Position] = true
			continue
		}
		if _, seen := groups[item.Phase]; !seen {
			phases = append(phases, item.Phase)
			groups[item.Phase] = nil
		}
		order = append(order, item.ID)
		slots = append(slots, item.Position)
		positions[item.ID] = item.Position
		if item.ID == c.ID {
			moved = item
			origin = len(groups[item.Phase])
			continue
		}
		groups[item.Phase] = append(groups[item.Phase], item.ID)
	}
	if !slices.Equal(order, c.ExpectedOrder) || moved.ID == "" || moved.UpdatedAt.IsZero() || !parseTime(*c.ExpectedUpdatedAt).Equal(moved.UpdatedAt) {
		return stale
	}
	list, ok := groups[phase]
	if !ok {
		return stale
	}
	index := len(list)
	if *c.BeforeID != "" {
		index = slices.Index(list, *c.BeforeID)
		if index < 0 {
			return stale
		}
	}
	if moved.Phase == phase && index == origin {
		return nil
	}
	groups[phase] = slices.Insert(list, index, moved.ID)
	// Legacy imports can reuse positions. Compact only the active slots in a damaged list.
	for i, slot := range slots {
		if slot > 0 && !archived[slot] && (i == 0 || slot > slots[i-1]) {
			continue
		}
		next := 1
		for j := range slots {
			for archived[next] {
				next++
			}
			slots[j] = next
			next++
		}
		break
	}
	pos := 0
	for _, group := range phases {
		for _, id := range groups[group] {
			if slots[pos] != positions[id] {
				if _, err = tx.ExecContext(ctx, "UPDATE roadmap_items SET position=? WHERE room_slug=? AND id=?", slots[pos], slug, id); err != nil {
					return err
				}
			}
			pos++
		}
	}
	// In-phase order is checked by expected_order. Only a phase change revises the source brief.
	if moved.Phase == phase {
		return nil
	}
	if !now.After(moved.UpdatedAt) {
		now = moved.UpdatedAt.Add(time.Nanosecond)
	}
	_, err = tx.ExecContext(ctx, "UPDATE roadmap_items SET phase=?,updated_by=?,updated_at=? WHERE room_slug=? AND id=?", phase, actor, formatTime(now), slug, c.ID)
	return err
}
