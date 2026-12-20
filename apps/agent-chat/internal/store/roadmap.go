package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const roadmapSchema = `
CREATE TABLE IF NOT EXISTS roadmap_items(
    id                  TEXT PRIMARY KEY,
    room_slug           TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    phase               TEXT NOT NULL DEFAULT '',
    title               TEXT NOT NULL,
    details             TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'in_progress', 'done')),
    position            INTEGER NOT NULL,
    updated_by          TEXT NOT NULL DEFAULT '',
    updated_at          TEXT NOT NULL,
    completed_at        TEXT NOT NULL DEFAULT '',
    archived_at         TEXT NOT NULL DEFAULT '',
    rework_count        INTEGER NOT NULL DEFAULT 0 CHECK (rework_count >= 0),
    completions_json    TEXT NOT NULL DEFAULT '[]',
    previous_status     TEXT NOT NULL DEFAULT '',
    completed_actor_key TEXT NOT NULL DEFAULT '',
    last_completion_stamp TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_roadmap_room ON roadmap_items(room_slug, position);
CREATE TABLE IF NOT EXISTS roadmap_routes (
    source_id TEXT NOT NULL REFERENCES roadmap_items(id) ON DELETE CASCADE,
    target_id TEXT UNIQUE NOT NULL REFERENCES roadmap_items(id) ON DELETE CASCADE,
    target_room TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    source_stamp TEXT NOT NULL,
    round INTEGER NOT NULL,
    brief_hash TEXT NOT NULL,
    acceptance TEXT NOT NULL,
    PRIMARY KEY(source_id,target_room,round)
);
CREATE INDEX IF NOT EXISTS idx_route_target ON roadmap_routes(target_room);
CREATE TABLE IF NOT EXISTS roadmap_messages (
    item_id TEXT PRIMARY KEY REFERENCES roadmap_items(id) ON DELETE CASCADE,
    roadmap TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    message_id INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    capture_hash TEXT NOT NULL,
    edited_at TEXT NOT NULL,
    UNIQUE(roadmap,message_id,edited_at)
);
CREATE INDEX IF NOT EXISTS idx_roadmap_messages_source ON roadmap_messages(message_id);
`

func migrateRoadmapColumns(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "roadmap_items")
	if err != nil {
		return fmt.Errorf("inspect roadmap_items columns: %w", err)
	}
	adds := []struct {
		name string
		ddl  string
	}{
		{"completed_at", `ALTER TABLE roadmap_items ADD COLUMN completed_at TEXT NOT NULL DEFAULT ''`},
		{"archived_at", `ALTER TABLE roadmap_items ADD COLUMN archived_at TEXT NOT NULL DEFAULT ''`},
		{"rework_count", `ALTER TABLE roadmap_items ADD COLUMN rework_count INTEGER NOT NULL DEFAULT 0 CHECK (rework_count >= 0)`},
		{"completions_json", `ALTER TABLE roadmap_items ADD COLUMN completions_json TEXT NOT NULL DEFAULT '[]'`},
		{"previous_status", `ALTER TABLE roadmap_items ADD COLUMN previous_status TEXT NOT NULL DEFAULT ''`},
		{"completed_actor_key", `ALTER TABLE roadmap_items ADD COLUMN completed_actor_key TEXT NOT NULL DEFAULT ''`},
		{"last_completion_stamp", `ALTER TABLE roadmap_items ADD COLUMN last_completion_stamp TEXT NOT NULL DEFAULT ''`},
	}
	for _, col := range adds {
		if !cols[col.name] {
			if _, err := db.ExecContext(ctx, col.ddl); err != nil {
				return fmt.Errorf("add %s column to roadmap_items: %w", col.name, err)
			}
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE roadmap_items SET last_completion_stamp=completed_at
		WHERE last_completion_stamp='' AND completed_at<>''`)
	return err
}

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
	return roadmapItems(ctx, s.reader, slug)
}

type roadmapQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func decodeCompletions(raw string) []domain.RoadmapCompletion {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var list []domain.RoadmapCompletion
	if json.Unmarshal([]byte(raw), &list) != nil || len(list) == 0 {
		return nil
	}
	return list
}

func encodeCompletions(list []domain.RoadmapCompletion) string {
	if len(list) == 0 {
		return "[]"
	}
	b, err := json.Marshal(list)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func roadmapItems(ctx context.Context, q roadmapQueryer, slug string) ([]domain.RoadmapItem, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, phase, title, details, status, position, updated_by, updated_at,
		       completed_at, archived_at, rework_count, completions_json
		FROM roadmap_items
		WHERE room_slug = ?
		ORDER BY position ASC, id ASC
	`, slug)
	if err != nil {
		return nil, fmt.Errorf("query roadmap items: %w", err)
	}
	defer rows.Close()

	items := []domain.RoadmapItem{}
	for rows.Next() {
		var (
			it          domain.RoadmapItem
			at          string
			completedAt string
			archivedAt  string
			compJSON    string
		)
		if err := rows.Scan(
			&it.ID, &it.Phase, &it.Title, &it.Details, &it.Status, &it.Position, &it.UpdatedBy, &at,
			&completedAt, &archivedAt, &it.ReworkCount, &compJSON,
		); err != nil {
			return nil, fmt.Errorf("scan roadmap item: %w", err)
		}
		it.UpdatedAt = parseTime(at)
		if t := parseTime(completedAt); !t.IsZero() {
			it.CompletedAt = &t
		}
		if t := parseTime(archivedAt); !t.IsZero() {
			it.ArchivedAt = &t
		}
		it.Completions = decodeCompletions(compJSON)
		items = append(items, it)
	}
	return items, rows.Err()
}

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
	actor, err = roadmapActor(ctx, tx, slug, actor)
	if err != nil {
		return nil, err
	}
	actorKey := "owner"
	if a := domain.Scope(ctx); a != nil {
		actorKey = "access:" + a.ID
	} else if actor == "Work" {
		actorKey = "system:work"
	}
	nowTime := time.Now().UTC()
	now := formatTime(nowTime)
	for i, c := range changes {
		if c.Op == "move" {
			if err := moveRoadmapItem(ctx, tx, slug, actor, nowTime, c); err != nil {
				return nil, err
			}
			continue
		}
		if c.BeforeID != nil || c.ExpectedOrder != nil {
			return nil, badInput("Use before_id and expected_order only with move.")
		}
		if c.Op == "capture" {
			if err := captureRequest(ctx, tx, slug, actor, now, c); err != nil {
				return nil, err
			}
			continue
		}
		if c.MessageSource != nil {
			return nil, badInput("Use a message reference only with capture.")
		}
		if c.Op == "route" {
			if err := routeRoadmap(ctx, tx, slug, actor, now, c); err != nil {
				return nil, err
			}
			continue
		}
		if c.TargetRoom != "" || c.Acceptance != "" {
			return nil, badInput("Use target_room and acceptance only with route.")
		}
		if (c.Op == "update" && c.Status != nil) || c.Op == "remove" {
			var linked bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM roadmap_task_links l JOIN roadmap_items i ON l.item_id=i.id
    WHERE i.room_slug=? AND i.id=? AND (?='remove' OR (l.round=i.rework_count AND NOT EXISTS (
      SELECT 1 FROM company_rooms r JOIN json_each(r.board,'$.jobs') j
      WHERE r.room_slug=l.task_room AND json_extract(j.value,'$.id')=l.task_id AND json_extract(j.value,'$.state')='cancelled'
    ))))`, slug, strings.TrimSpace(c.ID), c.Op).Scan(&linked)
			if err != nil {
				return nil, err
			}
			if linked {
				return nil, badInput("This item follows its tasks. Open its project to change their status.")
			}
		}
		if err := applyRoadmapChange(ctx, tx, slug, actor, actorKey, nowTime, now, c); err != nil {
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

func loadRoadmapRowState(ctx context.Context, tx *sql.Tx, id, slug string) (status, completedAt, archivedAt string, reworkCount int, completionsJSON, prevStatus, completedActorKey string, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT status, completed_at, archived_at, rework_count, completions_json, previous_status, completed_actor_key
		FROM roadmap_items
		WHERE id = ? AND room_slug = ?
	`, id, slug).Scan(&status, &completedAt, &archivedAt, &reworkCount, &completionsJSON, &prevStatus, &completedActorKey)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.NewError(domain.ErrInvalidArgument, "No roadmap item "+id+" in this channel.", "")
	}
	return
}

func applyRoadmapChange(ctx context.Context, tx *sql.Tx, slug, actor, actorKey string, nowTime time.Time, nowStr string, c domain.RoadmapChange) error {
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
	op := c.Op
	if c.ExpectedUpdatedAt != nil && op != "update" {
		return badInput("Use expected_updated_at only for an item update.")
	}
	if op == "update" || op == "reopen" || op == "undo" {
		var stamp string
		if err := tx.QueryRowContext(ctx, "SELECT updated_at FROM roadmap_items WHERE id=? AND room_slug=?", strings.TrimSpace(c.ID), slug).Scan(&stamp); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return badInput("This item no longer exists. Reload the roadmap.")
			}
			return err
		}
		last := parseTime(stamp)
		if c.ExpectedUpdatedAt != nil && (last.IsZero() || !parseTime(*c.ExpectedUpdatedAt).Equal(last)) {
			return domain.NewError(domain.ErrRoomMismatch, "This item has changed. Reopen it before saving.", "")
		}
		// Consecutive edits can share a Windows clock tick.
		if !nowTime.After(last) {
			stamp := last.Add(time.Nanosecond)
			nowStr = formatTime(stamp)
			if op == "update" {
				nowTime = stamp
			}
		}
	}
	if op != "undo" && c.ExpectedCompletedAt != nil {
		return domain.NewError(domain.ErrInvalidArgument, "expected_completed_at is only valid with op=undo.", "")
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

	switch op {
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
		var (
			completedAtStr string
			archivedAtStr  string
			compJSON       = "[]"
		)
		if item.Status == domain.RoadmapDone {
			completedAtStr = nowStr
			archivedAtStr = nowStr
			t := nowTime
			compJSON = encodeCompletions([]domain.RoadmapCompletion{{CompletedAt: &t, CompletedBy: actor}})
		}
		err := insertRoadmapItem(ctx, tx, domain.NewID("rm"), slug, item, actor, nowStr, completedAtStr, archivedAtStr, compJSON)
		return err

	case "update":
		id := strings.TrimSpace(c.ID)
		if id == "" {
			return domain.NewError(domain.ErrInvalidArgument, "A roadmap item id is required.", "")
		}
		curStatus, _, curArchivedAt, _, curCompJSON, _, _, err := loadRoadmapRowState(ctx, tx, id, slug)
		if err != nil {
			return err
		}
		if curStatus == domain.RoadmapDone || curArchivedAt != "" {
			return domain.NewError(domain.ErrInvalidArgument, "Archived roadmap items are read-only. Reopen the item first.", "")
		}
		if status != nil && *status == domain.RoadmapDone {
			// Coarse clocks can repeat a timestamp across undo and immediate completion.
			var stamp string
			if err = tx.QueryRowContext(ctx, "SELECT last_completion_stamp FROM roadmap_items WHERE room_slug=? AND id=?", slug, id).Scan(&stamp); err != nil {
				return err
			}
			comps := decodeCompletions(curCompJSON)
			last := parseTime(stamp)
			for _, entry := range comps {
				if entry.CompletedAt != nil && entry.CompletedAt.After(last) {
					last = *entry.CompletedAt
				}
			}
			if !nowTime.After(last) {
				nowTime = last.Add(time.Nanosecond)
				nowStr = formatTime(nowTime)
			}
			t := nowTime
			comps = append(comps, domain.RoadmapCompletion{CompletedAt: &t, CompletedBy: actor})
			_, err = tx.ExecContext(ctx, `
				UPDATE roadmap_items
				SET phase = COALESCE(?, phase),
				    title = COALESCE(?, title),
				    details = COALESCE(?, details),
				    status = ?,
				    completed_at = ?,
				    archived_at = ?,
				    completions_json = ?,
				    previous_status = ?,
				    completed_actor_key = ?,
				    last_completion_stamp = ?,
				    updated_by = ?,
				    updated_at = ?
				WHERE id = ? AND room_slug = ?
			`, phase, title, details, domain.RoadmapDone, nowStr, nowStr, encodeCompletions(comps), curStatus, actorKey, nowStr, actor, nowStr, id, slug)
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE roadmap_items
			SET phase = COALESCE(?, phase),
			    title = COALESCE(?, title),
			    details = COALESCE(?, details),
			    status = COALESCE(?, status),
			    updated_by = ?,
			    updated_at = ?
			WHERE id = ? AND room_slug = ?
		`, phase, title, details, status, actor, nowStr, id, slug)
		return err

	case "reopen":
		id := strings.TrimSpace(c.ID)
		if id == "" {
			return domain.NewError(domain.ErrInvalidArgument, "A roadmap item id is required.", "")
		}
		if phase != nil || title != nil || details != nil {
			return domain.NewError(domain.ErrInvalidArgument, "Reopen only accepts id and optional status (pending or in_progress).", "")
		}
		targetStatus := domain.RoadmapPending
		if status != nil {
			if *status == domain.RoadmapDone {
				return domain.NewError(domain.ErrInvalidArgument, "Reopen status must be pending or in_progress.", "")
			}
			targetStatus = *status
		}
		curStatus, curCompletedAt, curArchivedAt, curRework, curCompJSON, _, _, err := loadRoadmapRowState(ctx, tx, id, slug)
		if err != nil {
			return err
		}
		if curStatus != domain.RoadmapDone && curArchivedAt == "" {
			return domain.NewError(domain.ErrInvalidArgument, "Only completed or archived roadmap items can be reopened.", "")
		}
		comps := decodeCompletions(curCompJSON)
		if curStatus == domain.RoadmapDone && curCompletedAt == "" && len(comps) == 0 {
			comps = append(comps, domain.RoadmapCompletion{UnknownDate: true})
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE roadmap_items
			SET status = ?,
			    completed_at = '',
			    archived_at = '',
			    previous_status = '',
			    completed_actor_key = '',
			    rework_count = ?,
			    completions_json = ?,
			    updated_by = ?,
			    updated_at = ?
			WHERE id = ? AND room_slug = ?
		`, targetStatus, curRework+1, encodeCompletions(comps), actor, nowStr, id, slug)
		return err

	case "undo":
		id := strings.TrimSpace(c.ID)
		if id == "" {
			return domain.NewError(domain.ErrInvalidArgument, "A roadmap item id is required.", "")
		}
		if phase != nil || title != nil || details != nil || status != nil {
			return domain.NewError(domain.ErrInvalidArgument, "Undo only accepts id and expected_completed_at.", "")
		}
		if c.ExpectedCompletedAt == nil || strings.TrimSpace(*c.ExpectedCompletedAt) == "" {
			return domain.NewError(domain.ErrInvalidArgument, "expected_completed_at is required for undo.", "")
		}
		expectedTS, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*c.ExpectedCompletedAt))
		if err != nil {
			return domain.NewError(domain.ErrInvalidArgument, "Invalid expected_completed_at timestamp.", "")
		}
		curStatus, curCompletedAt, curArchivedAt, _, curCompJSON, prevStatus, completedActorKey, err := loadRoadmapRowState(ctx, tx, id, slug)
		if err != nil {
			return err
		}
		if curStatus != domain.RoadmapDone || curCompletedAt == "" || curArchivedAt == "" ||
			(prevStatus != domain.RoadmapPending && prevStatus != domain.RoadmapInProgress) || completedActorKey == "" {
			return domain.NewError(domain.ErrInvalidArgument, "This completion cannot be undone. Use reopen instead.", "")
		}
		if completedActorKey != actorKey {
			return domain.NewError(domain.ErrInvalidArgument, "Only the member who completed this item can undo it.", "")
		}
		completedTS := parseTime(curCompletedAt)
		if completedTS.IsZero() || !expectedTS.Equal(completedTS) {
			return domain.NewError(domain.ErrInvalidArgument, "Completion timestamp does not match the latest completion.", "")
		}
		if elapsed := nowTime.Sub(completedTS); elapsed < -time.Millisecond || elapsed > domain.RoadmapUndoWindow {
			return domain.NewError(domain.ErrInvalidArgument, "The 5-second undo window has expired. Use reopen instead.", "")
		}
		comps := decodeCompletions(curCompJSON)
		if n := len(comps); n > 0 && comps[n-1].CompletedAt != nil && comps[n-1].CompletedAt.Equal(completedTS) {
			comps = comps[:n-1]
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE roadmap_items
			SET status = ?,
			    completed_at = '',
			    archived_at = '',
			    previous_status = '',
			    completed_actor_key = '',
			    completions_json = ?,
			    updated_by = ?,
			    updated_at = ?
			WHERE id = ? AND room_slug = ?
		`, prevStatus, encodeCompletions(comps), actor, nowStr, id, slug)
		return err

	case "remove":
		id := strings.TrimSpace(c.ID)
		if id == "" {
			return domain.NewError(domain.ErrInvalidArgument, "A roadmap item id is required.", "")
		}
		current, _, archived, _, _, _, _, err := loadRoadmapRowState(ctx, tx, id, slug)
		if err != nil {
			return err
		}
		if current == domain.RoadmapDone || archived != "" {
			return badInput("Reopen this archived item before removing it.")
		}
		var routed bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM roadmap_routes WHERE source_id=? OR target_id=?)", id, id).Scan(&routed); err != nil {
			return err
		}
		if routed {
			return badInput("Keep items with delivery links for their history. Complete the item to archive it.")
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM roadmap_items WHERE id = ? AND room_slug = ?`, id, slug)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.NewError(domain.ErrInvalidArgument, "No roadmap item "+id+" in this channel.", "")
		}
		return nil

	default:
		return domain.NewError(domain.ErrInvalidArgument, "A roadmap change op must be add, capture, route, update, move, reopen, undo, or remove.", "")
	}
}

// Planning comes from groups; the invitation rank still limits which channels a
// planner may use. Check both against the same snapshot as the edit or hint.
func planningAccess(ctx context.Context, tx *sql.Tx, a *domain.Access, rooms ...string) (string, bool, error) {
	if !a.May(domain.WorkPlan) {
		return "", false, nil
	}
	sets, err := groupWork(ctx, tx, a.Digest)
	if err != nil {
		return "", false, err
	}
	current := *a
	current.Work = domain.ResolveWork(a.Role, sets[a.ID])
	if !current.May(domain.WorkPlan) {
		return "", false, nil
	}
	var name string
	for _, slug := range rooms {
		r := domain.Room{Slug: slug, ServerID: a.ServerID}
		err := tx.QueryRowContext(ctx, `SELECT a.name,r.min_role,r.channel_type FROM workspace_access a
		 JOIN workspace_seats s ON s.access_id=a.id
		 JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
		 JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug
		 WHERE a.id=? AND a.digest=? AND a.server_id=? AND a.role=? AND s.room_slug=? AND s.member_id=?
		 AND r.archived=0 AND m.removed=0 AND m.muted=0`, a.ID, a.Digest, a.ServerID, a.Role, slug, a.Seats[slug]).Scan(&name, &r.MinRole, &r.ChannelType)
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if !current.CanWrite(r) {
			return "", false, nil
		}
	}
	return name, true, nil
}

func roadmapActor(ctx context.Context, tx *sql.Tx, slug, actor string) (string, error) {
	a := domain.Scope(ctx)
	if a == nil {
		return actor, nil
	}
	name, allowed, err := planningAccess(ctx, tx, a, slug)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", domain.NewError(domain.ErrPermissionDenied, "Roadmap access changed.", "")
	}
	return name, nil
}
