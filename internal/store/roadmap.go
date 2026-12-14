package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const roadmapSchema = `
CREATE TABLE IF NOT EXISTS roadmap_items(
    id         TEXT PRIMARY KEY,
    room_slug  TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    phase      TEXT NOT NULL DEFAULT '',
    title      TEXT NOT NULL,
    details    TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'in_progress', 'done')),
    position   INTEGER NOT NULL,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_roadmap_room ON roadmap_items(room_slug, position);
`

func validateRoadmapText(field, v string, minLen, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if n := utf8.RuneCountInString(v); n < minLen || n > maxLen {
		return "", domain.NewError(domain.ErrInvalidArgument, fmt.Sprintf("A roadmap %s takes %d to %d characters.", field, minLen, maxLen), "")
	}
	return v, nil
}

func validateRoadmapStatus(v string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(v))
	switch norm {
	case domain.RoadmapPending, domain.RoadmapInProgress, domain.RoadmapDone:
		return norm, nil
	default:
		return "", domain.NewError(domain.ErrInvalidArgument, "A roadmap status must be pending, in_progress, or done.", "")
	}
}

func (s *Store) Roadmap(ctx context.Context, slug string) ([]domain.RoadmapItem, error) {
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return nil, err
	}
	var channelType string
	err = s.reader.QueryRowContext(ctx, `SELECT channel_type FROM rooms WHERE slug = ?`, norm).Scan(&channelType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrRoomNotFound, "room not found: "+norm, "")
	}
	if err != nil {
		return nil, s.translateErr(fmt.Errorf("check roadmap room: %w", err))
	}
	if channelType != domain.ChannelTypeRoadmap {
		return nil, domain.NewError(domain.ErrInvalidArgument, "This channel has no roadmap.", "")
	}
	return roadmapItems(ctx, s.reader, norm)
}

type roadmapQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func roadmapItems(ctx context.Context, q roadmapQueryer, slug string) ([]domain.RoadmapItem, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, phase, title, details, status, position, updated_by, updated_at
		FROM roadmap_items
		WHERE room_slug = ?
		ORDER BY position ASC
	`, slug)
	if err != nil {
		return nil, fmt.Errorf("query roadmap items: %w", err)
	}
	defer rows.Close()

	items := []domain.RoadmapItem{}
	for rows.Next() {
		var it domain.RoadmapItem
		var at string
		if err := rows.Scan(&it.ID, &it.Phase, &it.Title, &it.Details, &it.Status, &it.Position, &it.UpdatedBy, &at); err != nil {
			return nil, fmt.Errorf("scan roadmap item: %w", err)
		}
		it.UpdatedAt = parseTime(at)
		items = append(items, it)
	}
	return items, rows.Err()
}

// UpdateRoadmap applies changes sequentially in one atomic transaction; any invalid change rolls back the entire batch.
func (s *Store) UpdateRoadmap(ctx context.Context, slug, actor string, changes []domain.RoadmapChange) ([]domain.RoadmapItem, error) {
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 || len(changes) > domain.MaxRoadmapBatchChanges {
		return nil, domain.NewError(domain.ErrInvalidArgument, fmt.Sprintf("Send 1 to %d roadmap changes at once.", domain.MaxRoadmapBatchChanges), "")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin update_roadmap tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		channelType string
		archivedInt int
	)
	err = tx.QueryRowContext(ctx, `SELECT channel_type, archived FROM rooms WHERE slug = ?`, norm).Scan(&channelType, &archivedInt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrRoomNotFound, "room not found: "+norm, "")
	}
	if err != nil {
		return nil, s.translateErr(fmt.Errorf("load roadmap room: %w", err))
	}
	if archivedInt == 1 {
		return nil, domain.NewError(domain.ErrInvalidArgument, "Archived roadmap channels are read-only.", "")
	}
	if channelType != domain.ChannelTypeRoadmap {
		return nil, domain.NewError(domain.ErrInvalidArgument, "This channel has no roadmap.", "")
	}

	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "Owner"
	}
	now := formatTime(time.Now().UTC())
	for i, c := range changes {
		if err := applyRoadmapChange(ctx, tx, norm, cleanActor, now, c); err != nil {
			if de, ok := domain.AsError(err); ok {
				return nil, domain.NewError(de.Code, fmt.Sprintf("Change %d: %s", i+1, de.Message), de.Hint)
			}
			return nil, s.translateErr(err)
		}
	}

	items, err := roadmapItems(ctx, tx, norm)
	if err != nil {
		return nil, s.translateErr(err)
	}
	if len(items) > domain.MaxRoadmapItems {
		return nil, domain.NewError(domain.ErrInvalidArgument, fmt.Sprintf("A roadmap holds at most %d items.", domain.MaxRoadmapItems), "")
	}
	if err := tx.Commit(); err != nil {
		return nil, s.translateErr(fmt.Errorf("commit update_roadmap: %w", err))
	}
	return items, nil
}

func applyRoadmapChange(ctx context.Context, tx *sql.Tx, slug, actor, now string, c domain.RoadmapChange) error {
	validateOpt := func(p *string, name string, minLen, maxLen int) (*string, error) {
		if p == nil {
			return nil, nil
		}
		v, err := validateRoadmapText(name, *p, minLen, maxLen)
		if err != nil {
			return nil, err
		}
		return &v, nil
	}
	phase, err := validateOpt(c.Phase, "phase", 0, 80)
	if err != nil {
		return err
	}
	title, err := validateOpt(c.Title, "title", 1, 200)
	if err != nil {
		return err
	}
	details, err := validateOpt(c.Details, "details", 0, 4000)
	if err != nil {
		return err
	}
	var status *string
	if c.Status != nil {
		v, err := validateRoadmapStatus(*c.Status)
		if err != nil {
			return err
		}
		status = &v
	}

	switch strings.ToLower(strings.TrimSpace(c.Op)) {
	case "add":
		if title == nil {
			return domain.NewError(domain.ErrInvalidArgument, "A new roadmap item needs a title.", "")
		}
		item := domain.RoadmapItem{Title: *title, Status: domain.RoadmapPending}
		if phase != nil {
			item.Phase = *phase
		}
		if details != nil {
			item.Details = *details
		}
		if status != nil {
			item.Status = *status
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO roadmap_items (id, room_slug, phase, title, details, status, position, updated_by, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM roadmap_items WHERE room_slug = ?), ?, ?)
		`, domain.NewID("rm"), slug, item.Phase, item.Title, item.Details, item.Status, slug, actor, now)
		return err

	case "update", "remove":
		id := strings.TrimSpace(c.ID)
		if id == "" {
			return domain.NewError(domain.ErrInvalidArgument, "A roadmap item id is required.", "")
		}
		var (
			res sql.Result
			err error
		)
		if strings.EqualFold(strings.TrimSpace(c.Op), "remove") {
			res, err = tx.ExecContext(ctx, `DELETE FROM roadmap_items WHERE id = ? AND room_slug = ?`, id, slug)
		} else {
			res, err = tx.ExecContext(ctx, `
				UPDATE roadmap_items
				SET phase = COALESCE(?, phase),
				    title = COALESCE(?, title),
				    details = COALESCE(?, details),
				    status = COALESCE(?, status),
				    updated_by = ?,
				    updated_at = ?
				WHERE id = ? AND room_slug = ?
			`, phase, title, details, status, actor, now, id, slug)
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.NewError(domain.ErrInvalidArgument, "No roadmap item "+id+" in this channel.", "")
		}
		return nil

	default:
		return domain.NewError(domain.ErrInvalidArgument, "A roadmap change op must be add, update, or remove.", "")
	}
}
