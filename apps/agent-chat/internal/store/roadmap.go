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
 id TEXT PRIMARY KEY,
 room_slug TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 phase TEXT NOT NULL DEFAULT '',
 title TEXT NOT NULL,
 details TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','in_progress','done')),
 position INTEGER NOT NULL,
 updated_by TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_roadmap_room ON roadmap_items(room_slug, position);
`

func roadmapText(field, v string, minLen, maxLen int) (string, error) {
	v = strings.TrimSpace(v)
	if n := utf8.RuneCountInString(v); n < minLen || n > maxLen {
		return "", badInput(fmt.Sprintf("A roadmap %s takes %d to %d characters.", field, minLen, maxLen))
	}
	return v, nil
}

func roadmapStatus(v string) (string, error) {
	switch v {
	case domain.RoadmapPending, domain.RoadmapInProgress, domain.RoadmapDone:
		return v, nil
	}
	return "", badInput("A roadmap status is pending, in_progress or done.")
}

func (s *Store) Roadmap(ctx context.Context, slug string) ([]domain.RoadmapItem, error) {
	return roadmapItems(ctx, s.reader, slug)
}

func roadmapItems(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, slug string) ([]domain.RoadmapItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,phase,title,details,status,position,updated_by,updated_at
 FROM roadmap_items WHERE room_slug=? ORDER BY position`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.RoadmapItem{}
	for rows.Next() {
		var it domain.RoadmapItem
		var at string
		if err := rows.Scan(&it.ID, &it.Phase, &it.Title, &it.Details, &it.Status, &it.Position, &it.UpdatedBy, &at); err != nil {
			return nil, err
		}
		it.UpdatedAt = parseTime(at)
		items = append(items, it)
	}
	return items, rows.Err()
}

// UpdateRoadmap applies the changes in order and atomically: one invalid change rejects all.
func (s *Store) UpdateRoadmap(ctx context.Context, slug, actor string, changes []domain.RoadmapChange) ([]domain.RoadmapItem, error) {
	if len(changes) == 0 || len(changes) > 100 {
		return nil, badInput("Send 1 to 100 roadmap changes at once.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var kind string
	if err := tx.QueryRowContext(ctx, "SELECT channel_type FROM rooms WHERE slug=? AND archived=0", slug).Scan(&kind); err != nil || kind != "roadmap" {
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		return nil, badInput("This channel has no roadmap.")
	}
	if a := domain.Scope(ctx); a != nil {
		err = tx.QueryRowContext(ctx, `SELECT a.name FROM workspace_access a
  JOIN workspace_seats s ON s.access_id=a.id
  JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
  JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug
  WHERE a.id=? AND a.digest=? AND s.room_slug=? AND s.member_id=? AND a.role='lead'
  AND r.min_role IN ('worker','lead') AND m.removed=0`, a.ID, a.Digest, slug, a.Seats[slug]).Scan(&actor)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.NewError(domain.ErrPermissionDenied, "Roadmap access changed.", "")
		}
		if err != nil {
			return nil, err
		}
	}
	now := formatTime(time.Now().UTC())
	for i, c := range changes {
		if err := applyRoadmapChange(ctx, tx, slug, actor, now, c); err != nil {
			if de, ok := domain.AsError(err); ok {
				de.Message = fmt.Sprintf("Change %d: %s", i+1, de.Message)
			}
			return nil, err
		}
	}
	items, err := roadmapItems(ctx, tx, slug)
	if err != nil {
		return nil, err
	}
	if len(items) > domain.MaxRoadmapItems {
		return nil, badInput(fmt.Sprintf("A roadmap holds at most %d items.", domain.MaxRoadmapItems))
	}
	return items, tx.Commit()
}

func applyRoadmapChange(ctx context.Context, tx *sql.Tx, slug, actor, now string, c domain.RoadmapChange) error {
	field := func(p *string, name string, minLen, maxLen int) (*string, error) {
		if p == nil {
			return nil, nil
		}
		v, err := roadmapText(name, *p, minLen, maxLen)
		return &v, err
	}
	phase, err := field(c.Phase, "phase", 0, 80)
	if err != nil {
		return err
	}
	title, err := field(c.Title, "title", 1, 200)
	if err != nil {
		return err
	}
	details, err := field(c.Details, "details", 0, 4000)
	if err != nil {
		return err
	}
	var status *string
	if c.Status != nil {
		v, err := roadmapStatus(*c.Status)
		if err != nil {
			return err
		}
		status = &v
	}
	switch c.Op {
	case "add":
		if title == nil {
			return badInput("A new roadmap item needs a title.")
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
		_, err := tx.ExecContext(ctx, `INSERT INTO roadmap_items(id,room_slug,phase,title,details,status,position,updated_by,updated_at)
 VALUES(?,?,?,?,?,?,(SELECT COALESCE(MAX(position),0)+1 FROM roadmap_items WHERE room_slug=?),?,?)`,
			domain.NewID("rm"), slug, item.Phase, item.Title, item.Details, item.Status, slug, actor, now)
		return err
	case "update", "remove":
		var res sql.Result
		var err error
		if c.Op == "remove" {
			res, err = tx.ExecContext(ctx, "DELETE FROM roadmap_items WHERE id=? AND room_slug=?", c.ID, slug)
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE roadmap_items SET phase=COALESCE(?,phase),title=COALESCE(?,title),
 details=COALESCE(?,details),status=COALESCE(?,status),updated_by=?,updated_at=? WHERE id=? AND room_slug=?`,
				phase, title, details, status, actor, now, c.ID, slug)
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return badInput("No roadmap item " + c.ID + " in this channel.")
		}
		return nil
	}
	return badInput("A roadmap change is add, update or remove.")
}
