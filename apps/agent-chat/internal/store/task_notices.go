package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// TaskNotice is the latest Work event recorded for one task: the message that told its
// next actor.
type TaskNotice struct {
	Seq int64
	At  time.Time
}

// An event names the task it produced as well as the one its action addressed: creating or
// handing off a task carries no ID in the action itself.
func migrateTaskEvents(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "company_events")
	if err != nil || cols["task"] {
		return err
	}
	_, err = db.ExecContext(ctx, "ALTER TABLE company_events ADD COLUMN task TEXT NOT NULL DEFAULT ''")
	return err
}

// TaskNotices returns the latest event of every task in a Work channel. A task registered
// before events recorded their task has none until its next action.
func (s *Store) TaskNotices(ctx context.Context, slug string) (map[string]TaskNotice, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT x.id,x.seq,m.created_at FROM (
        SELECT id,MAX(seq) AS seq FROM (
          SELECT task AS id,seq FROM company_events WHERE room_slug=? AND task<>''
          UNION ALL
          SELECT json_extract(action,'$.id'),seq FROM company_events
           WHERE room_slug=? AND json_valid(action) AND json_type(action,'$.id')='text'
        ) GROUP BY id) x JOIN messages m ON m.room_slug=? AND m.seq=x.seq`, slug, slug, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TaskNotice{}
	for rows.Next() {
		var id, at string
		var n TaskNotice
		if err := rows.Scan(&id, &n.Seq, &at); err != nil {
			return nil, err
		}
		n.At = parseTime(at)
		out[id] = n
	}
	return out, rows.Err()
}

// eventTask names the task a committed event produced; department and project events name none.
func eventTask(id string) string {
	if strings.HasPrefix(id, "T") {
		return id
	}
	return ""
}
