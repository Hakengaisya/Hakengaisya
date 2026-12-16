package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
CREATE INDEX IF NOT EXISTS usage_events_at ON usage_events(at);`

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
		_, err := tx.ExecContext(ctx, `INSERT INTO usage_events(room_slug,revision,at,source,task,task_version,attempt,department,member_id,client_type,input_tokens,cached_input_tokens,output_tokens,cost_usd,wall_seconds)
 VALUES (?,?,?,?,?,?,1+(SELECT COUNT(*) FROM usage_events WHERE room_slug=? AND task=?),?,?,?,?,?,?,?,?)`,
			slug, c.Revision, time.Now().UnixMilli(), domain.UsageSubmitted, j.ID, j.Version, slug, j.ID, j.Department, j.Worker, client, input, cached, output, cost, wall)
		return err
	}
	return nil
}

// UsageEvents returns a server's rows with from <= at < to; a zero bound is open.
func (s *Store) UsageEvents(ctx context.Context, serverID string, from, to time.Time) ([]domain.UsageEvent, error) {
	query := `SELECT u.room_slug,u.at,u.source,u.task,u.task_version,u.attempt,u.department,u.member_id,u.client_type,u.input_tokens,u.cached_input_tokens,u.output_tokens,u.cost_usd,u.wall_seconds
 FROM usage_events u JOIN rooms r ON r.slug=u.room_slug WHERE r.server_id=?`
	args := []any{serverID}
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
		if err := rows.Scan(&e.Room, &at, &e.Source, &e.Task, &e.TaskVersion, &e.Attempt, &e.Department, &e.MemberID, &e.ClientType, &input, &cached, &output, &cost, &wall); err != nil {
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
