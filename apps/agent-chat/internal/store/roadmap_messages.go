package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func captureRequest(ctx context.Context, tx *sql.Tx, target, actor, now string, c domain.RoadmapChange) error {
	msg := c.MessageSource
	if msg == nil || c.Title == nil || c.ID != "" || c.TargetRoom != "" || c.Acceptance != "" || c.ExpectedUpdatedAt != nil || c.ExpectedCompletedAt != nil || c.Status != nil {
		return badInput("Supply the exact message reference, a request title and optional phase or details.")
	}
	if a := domain.Scope(ctx); a != nil && !a.Writable[msg.Room] {
		return domain.NewError(domain.ErrPermissionDenied, "Choose a writable source channel.", "")
	}
	if _, err := roadmapActor(ctx, tx, msg.Room, actor); err != nil {
		return err
	}
	var same bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rooms s JOIN rooms d ON d.server_id=s.server_id
		WHERE s.slug=? AND d.slug=?)`, msg.Room, target).Scan(&same); err != nil {
		return err
	}
	if !same {
		return badInput("Choose a message from this server.")
	}
	if err := checkMessageSource(ctx, tx, msg.Room, msg); err != nil {
		return err
	}
	title, err := validateRoadmapText("request title", *c.Title, 1, 200)
	if err != nil {
		return err
	}
	var phase, details string
	if c.Phase != nil {
		phase, err = validateRoadmapText("phase", *c.Phase, 0, 80)
		if err != nil {
			return err
		}
	}
	if c.Details != nil {
		details, err = validateRoadmapText("request summary", *c.Details, 0, 4000)
		if err != nil {
			return err
		}
	}
	raw, err := json.Marshal([]string{title, phase, details})
	if err != nil {
		return err
	}
	digest := domain.KeyHash(string(raw))
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT capture_hash FROM roadmap_messages WHERE roadmap=? AND message_id=? AND edited_at=?`,
		target, msg.ID, msg.EditedAt).Scan(&existing)
	if err == nil {
		if existing != digest {
			return badInput("This message already has a different brief. Open the existing request.")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	id := domain.NewID("rm")
	item := domain.RoadmapItem{Title: title, Details: details, Phase: phase, Status: domain.RoadmapPending}
	if err = insertRoadmapItem(ctx, tx, id, target, item, actor, now, "", "", "[]"); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO roadmap_messages(item_id,roadmap,message_id,edited_at,capture_hash) VALUES(?,?,?,?,?)`, id, target, msg.ID, msg.EditedAt, digest)
	return err
}

// Expose only a reference to the current message when the viewer can still read it.
func (s *Store) attachRequestSources(ctx context.Context, room string, access *domain.Access, items map[string]*domain.RoadmapItem) error {
	rows, err := s.reader.QueryContext(ctx, `SELECT link.item_id,m.room_slug,m.seq,m.id,m.created_at,link.edited_at,m.edited_at<>link.edited_at
	FROM roadmap_messages link JOIN messages m ON m.id=link.message_id
	JOIN rooms src ON src.slug=m.room_slug JOIN rooms dst ON dst.slug=link.roadmap AND dst.server_id=src.server_id
	WHERE link.roadmap=? AND m.history_cleared=0 AND m.timeline_hidden=0 AND m.recalled_at='' AND src.archived=0
	AND src.channel_type NOT IN ('announcement','roadmap') AND m.no_broadcast_wake=0`, room)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var msg domain.MessageSource
		var changed bool
		if err := rows.Scan(&id, &msg.Room, &msg.Seq, &msg.ID, &msg.CreatedAt, &msg.EditedAt, &changed); err != nil {
			return err
		}
		if it := items[id]; it != nil && (access == nil || access.Seats[msg.Room] != "") {
			it.MessageSource = &msg
			it.MessageChanged = changed
		}
	}
	return rows.Err()
}
