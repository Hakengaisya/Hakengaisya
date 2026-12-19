package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// LinkExistingTask updates the link and the checklist in one write transaction.
// It never dispatches work or writes a chat receipt.
func (s *Store) LinkExistingTask(ctx context.Context, source domain.ChecklistSource, project string, ref domain.RoadmapLinkInput) (bool, error) {
	if ref.ID == "" || ref.Version <= 0 || ref.ProjectOpening <= 0 || parseTime(ref.ExpectedUpdatedAt).IsZero() {
		return false, badInput("Use the current task reference and roadmap update timestamp.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var lead, state, stamp string
	var version int
	var opening int64
	err = tx.QueryRowContext(ctx, `SELECT json_extract(d.value,'$.lead'),json_extract(j.value,'$.state'),json_extract(j.value,'$.version'),m.id,i.updated_at
 FROM rooms r JOIN company_rooms b ON b.room_slug=r.slug
 JOIN company_events e ON e.room_slug=r.slug AND e.revision=1 JOIN messages m ON m.room_slug=e.room_slug AND m.seq=e.seq
 JOIN json_each(b.board,'$.jobs') j JOIN json_each(b.board,'$.departments') d ON json_extract(d.value,'$.id')=json_extract(j.value,'$.department')
 JOIN rooms src ON src.server_id=r.server_id JOIN roadmap_items i ON i.room_slug=src.slug
 WHERE r.slug=? AND r.archived=0 AND r.channel_type NOT IN ('announcement','roadmap') AND NOT EXISTS (SELECT 1 FROM company_feeds WHERE destination=r.slug)
 AND json_extract(j.value,'$.id')=? AND src.slug=? AND src.archived=0 AND src.channel_type='roadmap' AND i.id=? AND i.rework_count=?`, project, ref.ID, source.Room, source.Item, source.Round).Scan(&lead, &state, &version, &opening, &stamp)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err != nil || opening != ref.ProjectOpening || version != ref.Version || state == "cancelled" || state == "stopping" {
		return false, badInput("Task changed or no longer available. Refresh Tasks.")
	}
	if a := domain.Scope(ctx); a != nil {
		if !a.May(domain.WorkPlan) || a.Seats[project] != lead {
			return false, badInput("Only the department lead or owner can link this task.")
		}
		for _, slug := range []string{project, source.Room} {
			var granted bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_access a JOIN workspace_seats s ON s.access_id=a.id
 JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
 WHERE a.id=? AND a.digest=? AND a.role='lead' AND s.room_slug=? AND s.member_id=? AND r.min_role IN ('lead','worker') AND m.removed=0 AND m.muted=0)`,
				a.ID, a.Digest, slug, a.Seats[slug]).Scan(&granted)
			if err != nil {
				return false, err
			}
			if !granted {
				return false, badInput("Check access to both channels.")
			}
		}
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT room_slug=? AND item_id=? AND round=? FROM roadmap_task_links WHERE task_room=? AND task_id=? LIMIT 1`, source.Room, source.Item, source.Round, project, ref.ID).Scan(&same)
	if err == nil {
		if same {
			return false, nil
		}
		return false, badInput("A task may follow only one checklist round.")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if !parseTime(stamp).Equal(parseTime(ref.ExpectedUpdatedAt)) {
		return false, badInput("Roadmap item changed. Review it again.")
	}
	c := domain.CompanyCommit{ID: ref.ID, Source: &source, Action: json.RawMessage(`{"op":"link"}`)}
	if err := updateTaskLinks(ctx, tx, project, &c); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// Only offer a link when the viewer can edit a checklist in this server.
func (s *Store) LinkableTasks(ctx context.Context, project string) ([]domain.RoadmapSyncHint, error) {
	a := domain.Scope(ctx)
	if a != nil && (!a.May(domain.WorkPlan) || !a.Writable[project]) {
		return nil, nil
	}
	owner := a == nil
	var digest, seat string
	if a != nil {
		digest, seat = a.Digest, a.Seats[project]
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT json_extract(j.value,'$.id'),json_extract(j.value,'$.version'),m.id,json_extract(j.value,'$.state')
 FROM rooms r JOIN company_rooms b ON b.room_slug=r.slug JOIN company_events e ON e.room_slug=r.slug AND e.revision=1
 JOIN messages m ON m.room_slug=e.room_slug AND m.seq=e.seq JOIN json_each(b.board,'$.jobs') j
 JOIN json_each(b.board,'$.departments') d ON json_extract(d.value,'$.id')=json_extract(j.value,'$.department')
 WHERE r.slug=? AND r.archived=0 AND json_extract(j.value,'$.state') NOT IN ('cancelled','stopping')
 AND NOT EXISTS(SELECT 1 FROM roadmap_task_links l WHERE l.task_room=r.slug AND l.task_id=json_extract(j.value,'$.id'))
 AND (? OR json_extract(d.value,'$.lead')=?)
 AND EXISTS(SELECT 1 FROM rooms src JOIN roadmap_items i ON i.room_slug=src.slug
 WHERE src.server_id=r.server_id AND src.channel_type='roadmap' AND src.archived=0 AND i.archived_at='' AND i.status<>'done'
 AND (? OR (src.min_role IN ('lead','worker') AND EXISTS(SELECT 1 FROM workspace_access a
 JOIN workspace_seats s ON a.id=s.access_id JOIN members ms ON ms.member_id=s.member_id AND ms.room_slug=src.slug
 JOIN workspace_seats p ON p.access_id=a.id JOIN members mp ON mp.member_id=p.member_id AND mp.room_slug=r.slug
 WHERE a.digest=? AND a.server_id=r.server_id AND a.role='lead' AND s.room_slug=src.slug AND ms.removed=0 AND ms.muted=0
 AND p.room_slug=r.slug AND p.member_id=? AND mp.removed=0 AND mp.muted=0 AND r.min_role IN ('lead','worker'))))) ORDER BY j.key DESC`,
		project, owner, seat, owner, digest, seat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RoadmapSyncHint
	for rows.Next() {
		h := domain.RoadmapSyncHint{Action: "link_if_relevant"}
		if err := rows.Scan(&h.Task.ID, &h.Task.Version, &h.Task.ProjectOpening, &h.State); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
