package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A roadmap item turned into Work tasks keeps one link per task.
const roadmapTaskSchema = `
CREATE TABLE IF NOT EXISTS roadmap_task_links(
 room_slug TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 item_id TEXT NOT NULL REFERENCES roadmap_items(id) ON DELETE CASCADE,
 task_room TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 task_id TEXT NOT NULL,
 created_at TEXT NOT NULL,
 round INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(item_id, task_room, task_id)
);
CREATE INDEX IF NOT EXISTS idx_roadmap_task_links_room ON roadmap_task_links(room_slug);
CREATE INDEX IF NOT EXISTS idx_roadmap_task_links_task ON roadmap_task_links(task_room, task_id);
`

// RoadmapTaskLink ties a roadmap item to a task on a Work channel's board.
type RoadmapTaskLink struct {
	Round    int
	Room     string
	Item     string
	TaskRoom string
	TaskID   string
}

func migrateLinkRounds(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "roadmap_task_links")
	if err != nil || cols["round"] {
		return err
	}
	_, err = db.ExecContext(ctx, "ALTER TABLE roadmap_task_links ADD COLUMN round INTEGER NOT NULL DEFAULT 0")
	return err
}

func addTaskLink(ctx context.Context, tx *sql.Tx, source domain.ChecklistSource, room, task string) error {
	var valid bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM roadmap_items i JOIN rooms r ON r.slug=i.room_slug
 JOIN rooms target ON target.slug=? AND target.server_id=r.server_id
 WHERE r.slug=? AND r.channel_type='roadmap' AND r.archived=0 AND i.id=? AND i.rework_count=?
 AND i.status<>'done' AND i.archived_at='')`, room, source.Room, source.Item, source.Round).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return badInput("The checklist item has changed. Reopen its source before converting.")
	}
	if a := domain.Scope(ctx); a != nil {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_seats s JOIN members m ON m.member_id=s.member_id AND m.removed=0
   JOIN workspace_access a ON a.id=s.access_id JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
   WHERE s.room_slug=? AND s.member_id=? AND a.id=? AND a.digest=? AND a.role='lead' AND r.min_role IN ('worker','lead'))`,
			source.Room, a.Seats[source.Room], a.ID, a.Digest).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return domain.NewError(domain.ErrPermissionDenied, "Checklist access changed.", "")
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO roadmap_task_links(room_slug,item_id,task_room,task_id,created_at,round)
 VALUES(?,?,?,?,?,?)`, source.Room, source.Item, room, task, formatTime(time.Now().UTC()), source.Round)
	return err
}

// Never attach a replayed task to another checklist item or a later rework round.
func (s *Store) VerifyTaskLink(ctx context.Context, src domain.ChecklistSource, room, task string) error {
	var present bool
	err := s.reader.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM roadmap_task_links l JOIN roadmap_items i ON i.id=l.item_id
 WHERE l.room_slug=? AND l.item_id=? AND l.round=? AND i.rework_count=l.round AND l.task_room=? AND l.task_id=?)`, src.Room, src.Item, src.Round, room, task).Scan(&present)
	if err != nil {
		return err
	}
	if !present {
		return badInput("A matching task already exists outside this checklist round. Check the original task.")
	}
	return nil
}

// RoadmapTaskLinks lists the links of a roadmap channel's items, oldest first.
func (s *Store) RoadmapTaskLinks(ctx context.Context, room string) ([]RoadmapTaskLink, error) {
	return s.roadmapTaskLinks(ctx, "room_slug=?", room)
}

// RoadmapLinksIntoRoom lists the links whose tasks live in a Work channel.
func (s *Store) RoadmapLinksIntoRoom(ctx context.Context, taskRoom string) ([]RoadmapTaskLink, error) {
	return s.roadmapTaskLinks(ctx, "task_room=?", taskRoom)
}

func (s *Store) roadmapTaskLinks(ctx context.Context, where string, args ...any) ([]RoadmapTaskLink, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT room_slug,item_id,task_room,task_id,round FROM roadmap_task_links
 WHERE `+where+` ORDER BY created_at, task_room, task_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoadmapTaskLink
	for rows.Next() {
		var l RoadmapTaskLink
		if err := rows.Scan(&l.Room, &l.Item, &l.TaskRoom, &l.TaskID, &l.Round); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// A checklist follows only its current round. The board, links and item state
// are committed together, including a replacement created during a stop.
func updateTaskLinks(ctx context.Context, tx *sql.Tx, slug string, c *domain.CompanyCommit) error {
	var action struct {
		ID string `json:"id"`
		Op string `json:"op"`
	}
	if err := json.Unmarshal(c.Action, &action); err != nil {
		return err
	}
	if c.Source != nil {
		if err := addTaskLink(ctx, tx, *c.Source, slug, c.ID); err != nil {
			return err
		}
	}
	if action.ID != c.ID && c.ID != "" && (action.Op == "revise" || action.Op == "stopped") {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO roadmap_task_links(room_slug,item_id,task_room,task_id,created_at,round)
   SELECT l.room_slug,l.item_id,l.task_room,?,?,l.round FROM roadmap_task_links l JOIN roadmap_items i ON i.id=l.item_id AND i.rework_count=l.round
   WHERE l.task_room=? AND l.task_id=?`, c.ID, formatTime(time.Now().UTC()), slug, action.ID); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT l.room_slug,l.item_id,i.status FROM roadmap_task_links l
 JOIN roadmap_items i ON i.id=l.item_id AND i.rework_count=l.round
 WHERE l.task_room=? AND l.task_id IN (?,?)`, slug, c.ID, action.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type entry struct{ room, id, status string }
	var affected []entry
	for rows.Next() {
		var item entry
		if err = rows.Scan(&item.room, &item.id, &item.status); err != nil {
			return err
		}
		affected = append(affected, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, it := range affected {
		if it.status == domain.RoadmapDone {
			continue
		}
		var active, accepted, started int
		err = tx.QueryRowContext(ctx, `WITH linked AS (
    SELECT json_extract(j.value,'$.state') state FROM roadmap_task_links l
    JOIN roadmap_items i ON i.id=l.item_id AND i.rework_count=l.round
    JOIN company_rooms r ON r.room_slug=l.task_room JOIN json_each(r.board,'$.jobs') j ON json_extract(j.value,'$.id')=l.task_id
    WHERE l.item_id=?)
    SELECT count(*) FILTER (WHERE state NOT IN ('cancelled','accepted')),count(*) FILTER (WHERE state='accepted'),
    count(*) FILTER (WHERE state IN ('assigned','working','stopping','review')) FROM linked`, it.id).Scan(&active, &accepted, &started)
		if err != nil {
			return err
		}
		want := domain.RoadmapPending
		if accepted > 0 && active == 0 {
			want = domain.RoadmapDone
		} else if accepted > 0 || started > 0 {
			want = domain.RoadmapInProgress
		}
		// A task can move from working to review without changing the parent status.
		now := time.Now().UTC()
		if err = applyRoadmapChange(ctx, tx, it.room, "Work", "system:work", now, formatTime(now), domain.RoadmapChange{Op: "update", ID: it.id, Status: &want}); err != nil {
			return err
		}
		c.ChangedRoadmaps = append(c.ChangedRoadmaps, it.room)
	}
	return nil
}
