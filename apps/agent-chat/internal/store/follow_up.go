package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A retry uses the event journal, including messages older than the board preview.
// The revision guard leaves the normal optimistic commit check in charge of races.
func (s *Store) PreviousFollowUp(ctx context.Context, slug, actor, request string, revision int64) (json.RawMessage, error) {
	var data string
	err := s.reader.QueryRowContext(ctx, `SELECT json_set(action,'$.revision',revision)
		FROM company_events WHERE room_slug=? AND actor=? AND revision<=?
		AND json_extract(action,'$.op')='follow_up' AND json_extract(action,'$.request_id')=?
		ORDER BY revision LIMIT 1`, slug, actor, revision, request).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return json.RawMessage(data), err
}

// OpenFollowUps projects the live assignment's outstanding references independently of read receipts.
// Starting an assigned task advances its version once without changing the question's recipient.
func (s *Store) OpenFollowUps(ctx context.Context, slug string, revision int64, worker, session string) ([]domain.OpenFollowUp, error) {
	if worker != "" && session == "" {
		return nil, nil
	}
	digest := ""
	if a := domain.Scope(ctx); a != nil {
		if a.Digest == "" || a.Seats[slug] == "" || worker != "" && (a.Seats[slug] != worker || !a.Writable[slug]) {
			return nil, nil
		}
		digest = a.Digest
	}
	rows, err := s.reader.QueryContext(ctx, `WITH active AS (
        SELECT json_extract(j.value,'$.id') AS task,json_extract(j.value,'$.worker') AS worker,
           json_extract(j.value,'$.version') AS version,coalesce(json_extract(j.value,'$.goal_version'),1) AS goal,
           json_extract(j.value,'$.state') AS state
        FROM company_rooms c JOIN json_each(c.board,'$.jobs') j JOIN rooms room ON room.slug=c.room_slug
        WHERE c.room_slug=?1 AND c.revision=?2 AND room.archived=0
         AND json_extract(j.value,'$.state') IN ('assigned','working')
         AND (?3='' OR json_extract(j.value,'$.worker')=?3)
         AND (?5='' OR EXISTS(SELECT 1 FROM workspace_access a JOIN workspace_seats s ON s.access_id=a.id
             JOIN members viewer ON viewer.room_slug=s.room_slug AND viewer.member_id=s.member_id AND viewer.removed=0
             WHERE a.digest=?5 AND a.server_id=room.server_id AND s.room_slug=?1 AND (?3='' OR s.member_id=?3)
             AND (room.min_role='worker' OR room.min_role='lead' AND a.role='lead')))
    )
    SELECT t.task,e.seq,e.actor,t.worker,json_extract(e.action,'$.version'),t.goal,
        m.last_read_seq>=e.seq,m.last_delivered_seq>=e.seq
    FROM active t JOIN members m ON m.room_slug=?1 AND m.member_id=t.worker AND m.removed=0 AND m.is_human=0
    JOIN company_events e ON e.room_slug=?1 AND json_extract(e.action,'$.op')='follow_up'
        AND json_extract(e.action,'$.id')=t.task AND json_extract(e.action,'$.worker')=t.worker
        AND json_extract(e.action,'$.goal_version')=t.goal AND e.revision<=?2
    JOIN messages src ON src.room_slug=?1 AND src.seq=e.seq AND src.history_cleared=0 AND src.recalled_at='' AND src.timeline_hidden=0
    WHERE (?3='' OR (m.mcp_session_id=?4 AND m.muted=0 AND m.status<>'offline'))
      AND (json_extract(e.action,'$.version')=t.version OR (
        t.state='working' AND json_extract(e.action,'$.version')=t.version-1 AND EXISTS(
            SELECT 1 FROM company_events started WHERE started.room_slug=?1 AND started.actor=t.worker
            AND started.revision>e.revision AND started.revision<=?2 AND json_extract(started.action,'$.op')='start'
            AND json_extract(started.action,'$.id')=t.task AND json_extract(started.action,'$.version')=t.version-1)))
      AND NOT EXISTS(SELECT 1 FROM messages r WHERE r.room_slug=?1 AND r.reply_to_seq=e.seq AND r.member_id=t.worker
        AND r.seq>e.seq AND r.kind NOT IN ('system','pass') AND r.history_cleared=0 AND r.recalled_at=''
        AND r.timeline_hidden=0 AND r.announcement='' AND r.question_id='')
    ORDER BY e.seq LIMIT CASE WHEN ?3='' THEN -1 ELSE 13 END`, slug, revision, worker, session, digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.OpenFollowUp
	for rows.Next() {
		item := domain.OpenFollowUp{Room: slug}
		if err = rows.Scan(&item.Task, &item.Seq, &item.Sender, &item.Worker, &item.Version, &item.GoalVersion, &item.Read, &item.Delivered); err != nil {
			return nil, err
		}
		item.After = item.Seq - 1
		out = append(out, item)
	}
	return out, rows.Err()
}

// PersonalFollowUps uses the active Work snapshot. A task list needs an invitation but never an MCP session.
func (s *Store) PersonalFollowUps(ctx context.Context, tasks []domain.TaskEntry) ([]domain.OpenFollowUp, error) {
	a := domain.Scope(ctx)
	if a == nil || a.Digest == "" {
		return nil, nil
	}
	var out []domain.OpenFollowUp
	type key struct{ room, task string }
	active := map[key]domain.TaskEntry{}
	for _, job := range tasks {
		if job.Worker != "" && a.Seats[job.Room] == job.Worker && a.Writable[job.Room] && (job.State == "assigned" || job.State == "working") {
			active[key{job.Room, job.ID}] = job
		}
	}
	checked := map[string]bool{}
	for _, t := range tasks {
		if _, ok := active[key{t.Room, t.ID}]; !ok || checked[t.Room] {
			continue
		}
		checked[t.Room] = true
		seat, err := s.GetMember(ctx, t.Room, t.Worker)
		if err != nil || seat.Muted || seat.IsHuman || seat.Removed || seat.Status == domain.StatusOffline {
			continue
		}
		view, err := s.Company(ctx, t.Room)
		if err != nil {
			return nil, err
		}
		refs, err := s.OpenFollowUps(ctx, t.Room, view.Revision, "", "")
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			if ref.Worker != t.Worker {
				continue
			}
			job, ok := active[key{ref.Room, ref.Task}]
			if ok && job.Worker == ref.Worker && job.GoalVersion == ref.GoalVersion &&
				(job.Version == ref.Version || job.State == "working" && job.Version == ref.Version+1) {
				out = append(out, ref)
			}
		}
	}
	return out, nil
}

// Only an explicit, visible reply from the targeted employee counts as a response.
func (s *Store) FollowUps(ctx context.Context, slug string, revision int64) (map[string][]domain.FollowUp, error) {
	rows, err := s.reader.QueryContext(ctx, `WITH recent AS (
		SELECT e.seq,e.actor,json_extract(e.action,'$.id') AS task,json_extract(e.action,'$.worker') AS worker,
			json_extract(e.action,'$.version') AS version,json_extract(e.action,'$.goal_version') AS goal,
			row_number() OVER (PARTITION BY json_extract(e.action,'$.id') ORDER BY e.revision DESC) AS position
		FROM company_events e WHERE e.room_slug=?1 AND e.revision<=?2 AND json_extract(e.action,'$.op')='follow_up'
	)
	SELECT f.task,f.seq,f.actor,f.worker,f.version,f.goal,m.last_read_seq>=f.seq,m.last_delivered_seq>=f.seq,
		COALESCE((SELECT r.seq FROM messages r WHERE r.room_slug=?1 AND r.reply_to_seq=f.seq AND r.member_id=f.worker
			AND r.seq>f.seq AND r.kind NOT IN ('system','pass') AND r.history_cleared=0 AND r.recalled_at=''
			AND r.timeline_hidden=0 AND r.announcement='' AND r.question_id='' ORDER BY r.seq DESC LIMIT 1),0)
	FROM recent f JOIN members m ON m.room_slug=?1 AND m.member_id=f.worker
	JOIN messages src ON src.room_slug=?1 AND src.seq=f.seq AND src.history_cleared=0 AND src.recalled_at='' AND src.timeline_hidden=0
	WHERE f.position<=3 ORDER BY f.seq DESC`, slug, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result map[string][]domain.FollowUp
	for rows.Next() {
		var task string
		var item domain.FollowUp
		if err := rows.Scan(&task, &item.Seq, &item.Sender, &item.Worker, &item.Version, &item.GoalVersion, &item.Read, &item.Delivered, &item.ReplySeq); err != nil {
			return nil, err
		}
		if result == nil {
			result = make(map[string][]domain.FollowUp)
		}
		result[task] = append(result[task], item)
	}
	return result, rows.Err()
}
