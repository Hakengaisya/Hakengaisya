package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// One row per committed task submission. A figure the worker did not report stays NULL.
const usageSchema = `
CREATE TABLE IF NOT EXISTS usage_events (
 room_slug TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 revision INTEGER NOT NULL,
 at INTEGER NOT NULL,
 source TEXT NOT NULL,
 task TEXT NOT NULL,
 task_version INTEGER NOT NULL,
 attempt INTEGER NOT NULL,
 department TEXT NOT NULL,
 member_id TEXT NOT NULL,
 client_type TEXT NOT NULL,
 input_tokens INTEGER,
 cached_input_tokens INTEGER,
 output_tokens INTEGER,
 cost_usd REAL,
 wall_seconds REAL,
 PRIMARY KEY(room_slug,revision)
);
CREATE INDEX IF NOT EXISTS usage_events_at ON usage_events(at);
CREATE INDEX IF NOT EXISTS usage_accepted_version ON company_events(room_slug,json_extract(action,'$.id'),json_extract(action,'$.version'))
 WHERE json_extract(action,'$.op')='accept';
CREATE TABLE IF NOT EXISTS cli_bindings (
 member_id TEXT PRIMARY KEY REFERENCES members(member_id) ON DELETE CASCADE,
 client_type TEXT NOT NULL,
 conversation_ref TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS cli_usage_opt_ins (
 member_id TEXT PRIMARY KEY REFERENCES cli_bindings(member_id) ON DELETE CASCADE,
 client_type TEXT NOT NULL,
 conversation_ref TEXT NOT NULL,
 after_revision INTEGER NOT NULL,
 enabled_at TEXT NOT NULL
);`

// UsageGap is the work window of a submission that reported no tokens.
type UsageGap struct {
	EnabledAt string
	Start     time.Time
	End       time.Time
	Client    string
	Session   string
}

// recordUsage runs inside the board commit, so a replayed submission, which commits nothing, adds no row.
func recordUsage(ctx context.Context, tx *sql.Tx, slug string, c *domain.CompanyCommit) error {
	var action struct{ Op, ID string }
	if err := json.Unmarshal(c.Action, &action); err != nil {
		return err
	}
	if action.Op != "submit" {
		return nil
	}
	var board struct {
		Jobs []struct {
			ID         string `json:"id"`
			Version    int    `json:"version"`
			Department string `json:"department"`
			Worker     string `json:"worker"`
			Usage      *struct {
				Input  *int64   `json:"input_tokens"`
				Cached *int64   `json:"cached_input_tokens"`
				Output *int64   `json:"output_tokens"`
				Cost   *float64 `json:"cost_usd"`
				Wall   *float64 `json:"wall_seconds"`
			} `json:"usage"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(c.Board, &board); err != nil {
		return err
	}
	for _, j := range board.Jobs {
		if j.ID != action.ID {
			continue
		}
		client := ""
		for _, m := range c.Roster {
			if m.MemberID == j.Worker {
				client = m.ClientType
				break
			}
		}
		var input, cached, output *int64
		var cost, wall *float64
		if u := j.Usage; u != nil {
			input, cached, output, cost, wall = u.Input, u.Cached, u.Output, u.Cost, u.Wall
		}
		c.UnreportedUsage = input == nil && output == nil
		_, err := tx.ExecContext(ctx, `INSERT INTO usage_events(room_slug,revision,at,source,task,task_version,attempt,department,member_id,client_type,input_tokens,cached_input_tokens,output_tokens,cost_usd,wall_seconds)
 VALUES (?,?,?,?,?,?,1+(SELECT COUNT(*) FROM usage_events WHERE room_slug=? AND task=?),?,?,?,?,?,?,?,?)`,
			slug, c.Revision, time.Now().UnixMilli(), domain.UsageSubmitted, j.ID, j.Version, slug, j.ID, j.Department, j.Worker, client, input, cached, output, cost, wall)
		return err
	}
	return nil
}

// UsageGap returns the window from the task's last start to the given submission when that
// submission reported no tokens and the owner enabled task usage for the current CLI
// session. A conversation reference a client reported about itself never qualifies. ok is also
// false when another seat of the same session worked during the window, because the session's
// tokens could then not be told apart.
func (s *Store) UsageGap(ctx context.Context, room string, revision int64) (gap UsageGap, ok bool, err error) {
	const posted = " JOIN messages msg ON msg.room_slug=e.room_slug AND msg.seq=e.seq"
	var task, member, start, end string
	var after int64
	err = s.reader.QueryRowContext(ctx, `SELECT u.task,u.member_id,m.client_type,b.conversation_ref,msg.created_at,p.after_revision,p.enabled_at FROM usage_events u
 JOIN members m ON m.member_id=u.member_id AND m.removed=0
 JOIN workspace_seats s ON s.member_id=m.member_id AND s.room_slug=u.room_slug
 JOIN cli_bindings b ON b.member_id=m.member_id AND b.client_type=m.client_type AND b.conversation_ref=lower(m.conversation_ref)
 JOIN cli_usage_opt_ins p ON p.member_id=b.member_id AND p.client_type=b.client_type AND p.conversation_ref=b.conversation_ref
 JOIN company_events e ON e.room_slug=u.room_slug AND e.revision=u.revision`+posted+`
 WHERE u.room_slug=? AND u.revision=? AND u.source=? AND u.input_tokens IS NULL AND u.output_tokens IS NULL`,
		room, revision, domain.UsageSubmitted).Scan(&task, &member, &gap.Client, &gap.Session, &end, &after, &gap.EnabledAt)
	if err == nil {
		err = s.reader.QueryRowContext(ctx, `SELECT msg.created_at FROM company_events e`+posted+`
 WHERE e.room_slug=? AND e.revision<? AND e.revision>? AND e.actor=? AND json_extract(e.action,'$.op')='start' AND json_extract(e.action,'$.id')=?
 ORDER BY e.revision DESC LIMIT 1`, room, revision, after, member, task).Scan(&start)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return gap, false, nil
	}
	if err != nil {
		return gap, false, err
	}
	gap.Start, gap.End = parseTime(start), parseTime(end)
	// Another seat of this session that is working now, or a task such a seat ever started that
	// was started, stopped or submitted inside the window. The stop may be confirmed by the owner
	// and the seat may since be removed, so the task is followed, not the actor. A later worker of
	// that task can also match; that only leaves this submission unknown.
	rows, err := s.reader.QueryContext(ctx, `SELECT '' FROM members o JOIN company_rooms c ON c.room_slug=o.room_slug, json_each(c.board,'$.jobs') j
 WHERE o.removed=0 AND lower(o.conversation_ref)=? AND o.member_id<>? AND json_extract(j.value,'$.worker')=o.member_id AND json_extract(j.value,'$.state') IN ('working','stopping')
 UNION ALL SELECT msg.created_at FROM members o
 JOIN company_events began ON began.room_slug=o.room_slug AND began.actor=o.member_id AND json_extract(began.action,'$.op')='start'
 JOIN company_events e ON e.room_slug=began.room_slug AND e.revision>=began.revision AND json_extract(e.action,'$.id')=json_extract(began.action,'$.id')
  AND json_extract(e.action,'$.op') IN ('start','stopped','submit')`+posted+`
 WHERE lower(o.conversation_ref)=? AND o.member_id<>?`,
		gap.Session, member, gap.Session, member)
	if err != nil {
		return gap, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var at string
		if err := rows.Scan(&at); err != nil {
			return gap, false, err
		}
		if t := parseTime(at); at == "" || t.After(gap.Start) && !t.After(gap.End) {
			return gap, false, nil
		}
	}
	return gap, true, rows.Err()
}

// FillUsage stores what the worker's session log shows for a submission that reported no tokens.
// A cost the worker did state is kept.
func (s *Store) FillUsage(ctx context.Context, room string, revision int64, gap UsageGap, input, output int64, cached *int64, cost *float64) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.writer.ExecContext(ctx, `UPDATE usage_events SET source=?,input_tokens=?,cached_input_tokens=?,output_tokens=?,cost_usd=COALESCE(cost_usd,?)
 WHERE room_slug=? AND revision=? AND source=? AND input_tokens IS NULL AND output_tokens IS NULL
 AND EXISTS (SELECT 1 FROM cli_usage_opt_ins p
 JOIN members m ON m.member_id=p.member_id AND m.removed=0 AND m.client_type=p.client_type AND lower(m.conversation_ref)=p.conversation_ref
 JOIN workspace_seats s ON s.member_id=m.member_id AND s.room_slug=usage_events.room_slug
 WHERE p.member_id=usage_events.member_id AND p.client_type=? AND p.conversation_ref=? AND p.enabled_at=?)`,
		domain.UsageSessionLog, input, cached, output, cost, room, revision, domain.UsageSubmitted, gap.Client, gap.Session, gap.EnabledAt)
	return err
}

// UsageEvents returns a server's rows with from <= at < to; a zero bound is open.
func (s *Store) UsageEvents(ctx context.Context, serverID string, from, to time.Time) ([]domain.UsageEvent, error) {
	return s.usageEvents(ctx, serverID, "", from, to)
}

func (s *Store) RoomUsageEvents(ctx context.Context, serverID, room string) ([]domain.UsageEvent, error) {
	return s.usageEvents(ctx, serverID, room, time.Time{}, time.Time{})
}

func (s *Store) usageEvents(ctx context.Context, serverID, room string, from, to time.Time) ([]domain.UsageEvent, error) {
	query := `SELECT u.room_slug,u.at,u.source,u.task,u.task_version,u.attempt,u.department,u.member_id,u.client_type,u.input_tokens,u.cached_input_tokens,u.output_tokens,u.cost_usd,u.wall_seconds,
 EXISTS(SELECT 1 FROM company_events e WHERE e.room_slug=u.room_slug AND json_extract(e.action,'$.op')='accept'
  AND json_extract(e.action,'$.id')=u.task AND json_extract(e.action,'$.version')=u.task_version AND e.revision>u.revision)
 FROM usage_events u JOIN rooms r ON r.slug=u.room_slug WHERE r.server_id=?`
	args := []any{serverID}
	if room != "" {
		query += " AND u.room_slug=?"
		args = append(args, room)
	}
	if !from.IsZero() {
		query += " AND u.at>=?"
		args = append(args, from.UnixMilli())
	}
	if !to.IsZero() {
		query += " AND u.at<?"
		args = append(args, to.UnixMilli())
	}
	rows, err := s.reader.QueryContext(ctx, query+" ORDER BY u.at,u.room_slug,u.revision", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.UsageEvent{}
	for rows.Next() {
		var e domain.UsageEvent
		var at int64
		var input, cached, output sql.NullInt64
		var cost, wall sql.NullFloat64
		if err := rows.Scan(&e.Room, &at, &e.Source, &e.Task, &e.TaskVersion, &e.Attempt, &e.Department, &e.MemberID, &e.ClientType, &input, &cached, &output, &cost, &wall, &e.Accepted); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at).UTC()
		if input.Valid {
			e.InputTokens = &input.Int64
		}
		if cached.Valid {
			e.CachedInputTokens = &cached.Int64
		}
		if output.Valid {
			e.OutputTokens = &output.Int64
		}
		if cost.Valid {
			e.CostUSD = &cost.Float64
		}
		if wall.Valid {
			e.WallSeconds = &wall.Float64
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
