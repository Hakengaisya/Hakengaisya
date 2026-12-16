package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func insertRoadmapItem(ctx context.Context, tx *sql.Tx, id, slug string, item domain.RoadmapItem, actor, now, completed, archived, history string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO roadmap_items (
			id, room_slug, phase, title, details, status, position, updated_by, updated_at,
			completed_at, archived_at, rework_count, completions_json, previous_status, completed_actor_key, last_completion_stamp
		)
		VALUES (?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM roadmap_items WHERE room_slug = ?), ?, ?, ?, ?, 0, ?, '', '', ?)
	`, id, slug, item.Phase, item.Title, item.Details, item.Status, slug, actor, now, completed, archived, history, completed)
	return err
}

func routeRoadmap(ctx context.Context, tx *sql.Tx, source, actor, now string, c domain.RoadmapChange) error {
	target, err := domain.ValidateSlug(c.TargetRoom)
	if err != nil || target != c.TargetRoom || target == source || c.ExpectedUpdatedAt == nil || c.ExpectedCompletedAt != nil || c.Status != nil || c.Title == nil || c.Details == nil {
		return badInput("Choose another roadmap, the current source revision, a delivery title, research and an acceptance check.")
	}
	title, err := validateRoadmapText("delivery title", *c.Title, 1, 200)
	if err != nil {
		return err
	}
	details, err := validateRoadmapText("research summary", *c.Details, 1, 4000)
	if err != nil {
		return err
	}
	acceptance, err := validateRoadmapText("acceptance check", c.Acceptance, 1, 500)
	if err != nil {
		return err
	}
	phase := ""
	if c.Phase != nil {
		phase, err = validateRoadmapText("phase", *c.Phase, 0, 80)
		if err != nil {
			return err
		}
	}
	if a := domain.Scope(ctx); a != nil && !a.Writable[target] {
		return domain.NewError(domain.ErrPermissionDenied, "Roadmap access changed.", "")
	}
	var permitted bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rooms src JOIN rooms dst ON dst.server_id=src.server_id
 WHERE src.slug=? AND dst.slug=? AND dst.channel_type='roadmap' AND dst.archived=0)`, source, target).Scan(&permitted); err != nil {
		return err
	}
	if !permitted {
		return badInput("Choose a writable roadmap on this server.")
	}
	if _, err = roadmapActor(ctx, tx, target, actor); err != nil {
		return err
	}
	id := strings.TrimSpace(c.ID)
	var stamp string
	var round int
	err = tx.QueryRowContext(ctx, `SELECT updated_at,rework_count FROM roadmap_items
	WHERE id=? AND room_slug=? AND status<>'done' AND archived_at=''`, id, source).Scan(&stamp, &round)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err != nil || parseTime(stamp).IsZero() || !parseTime(stamp).Equal(parseTime(*c.ExpectedUpdatedAt)) {
		return domain.NewError(domain.ErrRoomMismatch, "The source changed. Reopen it before routing.", "")
	}
	raw, _ := json.Marshal([]string{stamp, phase, title, details, acceptance})
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT brief_hash FROM roadmap_routes WHERE source_id=? AND target_room=? AND round=?`, id, target, round).Scan(&previous)
	if err == nil {
		if previous == digest {
			return nil
		}
		return badInput("This round already has a delivery item on that roadmap. Edit the linked item.")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM roadmap_items WHERE room_slug=?", target).Scan(&count); err != nil {
		return err
	}
	if count >= domain.MaxRoadmapItems {
		return badInput("The destination roadmap is full.")
	}
	deliveryID := domain.NewID("rm")
	item := domain.RoadmapItem{Phase: phase, Title: title, Details: details, Status: domain.RoadmapPending}
	if err = insertRoadmapItem(ctx, tx, deliveryID, target, item, actor, now, "", "", "[]"); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO roadmap_routes (source_id,target_id,target_room,source_stamp,round,brief_hash,acceptance)
	VALUES(?,?,?,?,?,?,?)`, id, deliveryID, target, stamp, round, digest, acceptance)
	return err
}

// A target's check is part of its own brief. Each cross-channel reference needs access to both sides.
func (s *Store) AttachRoadmapRoutes(ctx context.Context, slug string, items []domain.RoadmapItem) error {
	if len(items) == 0 {
		return nil
	}
	byID := make(map[string]*domain.RoadmapItem, len(items))
	for i := range items {
		byID[items[i].ID] = &items[i]
	}
	access := domain.Scope(ctx)
	if access != nil {
		fresh, err := s.ResolveAccess(ctx, access.Digest)
		if err != nil || fresh.Seats[slug] == "" || fresh.Seats[slug] != access.Seats[slug] {
			return domain.NewError(domain.ErrPermissionDenied, "Roadmap access changed.", "")
		}
		access = fresh
	}
	if err := s.attachRequestSources(ctx, slug, access, byID); err != nil {
		return err
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT src.room_slug,src.id,src.title,src.status,src.updated_at<>r.source_stamp,
	dst.room_slug,dst.id,dst.title,dst.status,r.round,r.acceptance,
	a.archived=0 AND a.channel_type='roadmap', b.archived=0 AND b.channel_type='roadmap'
	FROM roadmap_routes r
	JOIN roadmap_items src ON src.id=r.source_id JOIN roadmap_items dst ON dst.id=r.target_id
	JOIN rooms a ON a.slug=src.room_slug JOIN rooms b ON b.slug=dst.room_slug AND a.server_id=b.server_id
	WHERE src.room_slug=? OR dst.room_slug=? ORDER BY r.round,dst.room_slug,dst.id`, slug, slug)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var src, dst domain.RoadmapRoute
		var check string
		var sourceActive, targetActive bool
		if err := rows.Scan(&src.Room, &src.ID, &src.Title, &src.Status, &src.SourceChanged, &dst.Room, &dst.ID, &dst.Title, &dst.Status, &src.Round, &check, &sourceActive, &targetActive); err != nil {
			return err
		}
		dst.Round, dst.SourceChanged = src.Round, src.SourceChanged
		if entry := byID[dst.ID]; entry != nil {
			entry.DeliveryCheck = check
			if sourceActive && (access == nil || access.Seats[src.Room] != "") {
				entry.Source = &src
			}
		}
		if entry := byID[src.ID]; entry != nil && targetActive && (access == nil || access.Seats[dst.Room] != "") {
			entry.Routes = append(entry.Routes, dst)
		}
	}
	return rows.Err()
}
