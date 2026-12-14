package store

import (
	"context"
	"database/sql"
	"errors"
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
 PRIMARY KEY(item_id, task_room, task_id)
);
CREATE INDEX IF NOT EXISTS idx_roadmap_task_links_room ON roadmap_task_links(room_slug);
CREATE INDEX IF NOT EXISTS idx_roadmap_task_links_task ON roadmap_task_links(task_room, task_id);
`

// RoadmapTaskLink ties a roadmap item to a task on a Work channel's board.
type RoadmapTaskLink struct {
	Room     string
	Item     string
	TaskRoom string
	TaskID   string
}

// LinkRoadmapTask records that the item produced the task; repeating it changes nothing.
func (s *Store) LinkRoadmapTask(ctx context.Context, l RoadmapTaskLink) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var owner string
	err := s.writer.QueryRowContext(ctx, "SELECT room_slug FROM roadmap_items WHERE id=?", l.Item).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) || err == nil && owner != l.Room {
		return badInput("No roadmap item " + l.Item + " in this channel.")
	}
	if err != nil {
		return err
	}
	_, err = s.writer.ExecContext(ctx, `INSERT OR IGNORE INTO roadmap_task_links(room_slug,item_id,task_room,task_id,created_at)
 VALUES(?,?,?,?,?)`, l.Room, l.Item, l.TaskRoom, l.TaskID, formatTime(time.Now().UTC()))
	return err
}

// RoadmapTaskLinks lists the links of a roadmap channel's items, oldest first.
func (s *Store) RoadmapTaskLinks(ctx context.Context, room string) ([]RoadmapTaskLink, error) {
	return s.roadmapTaskLinks(ctx, "room_slug=?", room)
}

// RoadmapLinksForTask lists the roadmap items a task was made from.
func (s *Store) RoadmapLinksForTask(ctx context.Context, taskRoom, taskID string) ([]RoadmapTaskLink, error) {
	return s.roadmapTaskLinks(ctx, "task_room=? AND task_id=?", taskRoom, taskID)
}

// RoadmapLinksIntoRoom lists the links whose tasks live in a Work channel.
func (s *Store) RoadmapLinksIntoRoom(ctx context.Context, taskRoom string) ([]RoadmapTaskLink, error) {
	return s.roadmapTaskLinks(ctx, "task_room=?", taskRoom)
}

func (s *Store) roadmapTaskLinks(ctx context.Context, where string, args ...any) ([]RoadmapTaskLink, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT room_slug,item_id,task_room,task_id FROM roadmap_task_links
 WHERE `+where+` ORDER BY created_at, task_room, task_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoadmapTaskLink
	for rows.Next() {
		var l RoadmapTaskLink
		if err := rows.Scan(&l.Room, &l.Item, &l.TaskRoom, &l.TaskID); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SetRoadmapStatus records a status the item's tasks decided, as the Work controller.
func (s *Store) SetRoadmapStatus(ctx context.Context, room, item, status string) ([]domain.RoadmapItem, error) {
	return s.UpdateRoadmap(ctx, room, "Work", []domain.RoadmapChange{{Op: "update", ID: item, Status: &status}})
}
