package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Page by the immutable record ID. Hidden entries must not consume a place on
// the page. Read notes only after the current seat and its department are known.
func (s *Store) WorkHistory(ctx context.Context, q domain.HistoryQuery, actor, session string) (domain.WorkHistory, error) {
	empty := domain.WorkHistory{}
	out := domain.WorkHistory{Records: []domain.WorkRecord{}}
	if a := domain.Scope(ctx); a != nil {
		if q.Server != "" && q.Server != a.ServerID {
			return empty, historyDenied()
		}
		q.Server = a.ServerID
		if q.Room != "" && a.Seats[q.Room] == "" {
			return empty, historyDenied()
		}
	} else if q.Server == "" {
		q.Server = "home"
	}
	if q.Before < 0 || q.Limit < 0 || q.Limit > 100 {
		return empty, badInput("Use a positive cursor and a limit up to 100.")
	}
	if q.Limit == 0 {
		q.Limit = 40
	}
	if actor != "" && (session == "" || q.Room == "") {
		return empty, historyDenied()
	}
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	query := recordSelect + ` AND r.server_id=? AND r.channel_type NOT IN ('announcement','roadmap')
        AND NOT EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=r.slug)`
	args := []any{q.Server}
	if q.IncludeProjects || q.Project != "" {
		if actor != "" {
			return empty, historyDenied()
		}
		if a := domain.Scope(ctx); a != nil {
			var valid bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_access WHERE id=? AND server_id=? AND digest=? AND role=?)`,
				a.ID, a.ServerID, a.Digest, a.Role).Scan(&valid); err != nil {
				return empty, err
			}
			if !valid {
				return empty, historyDenied()
			}
		}
		projects, err := projectViews(ctx, tx, q.Server)
		if err != nil {
			return empty, err
		}
		if q.IncludeProjects {
			out.Projects = projects
		}
		if q.Project != "" {
			var visible []string
			for _, p := range projects {
				if p.ID == q.Project {
					visible = p.Rooms
					break
				}
			}
			if len(visible) == 0 {
				return out, nil
			}
			// Bind pagination to the visible channel set, never a hidden membership revision.
			out.ProjectScope = domain.KeyHash(q.Server + "/" + q.Project + "/" + strings.Join(visible, ","))[:24]
			channels, _ := json.Marshal(visible)
			query += " AND w.room IN (SELECT value FROM json_each(?))"
			args = append(args, string(channels))
		}
	}
	if q.Room != "" {
		query += " AND w.room=?"
		args = append(args, q.Room)
	}
	if q.Task != "" {
		query += " AND w.task=?"
		args = append(args, q.Task)
	}
	if q.Department != "" {
		query += " AND w.department=?"
		args = append(args, q.Department)
	}
	if q.Member != "" {
		query += " AND (w.actor=? OR w.worker=?)"
		args = append(args, q.Member, q.Member)
	}
	switch q.View {
	case "", "all":
	case "notes":
		q.NotesOnly = true
	case "decisions":
		query += " AND w.action IN ('accept','return','revise_goal','revise','cancel','dispute_verdict')"
	case "rework":
		query += " AND (w.action='return' OR u.attempt>1)"
	case "missing":
		query += " AND w.historical=0 AND w.task<>'' AND w.action IN ('submit','return','accept')"
	default:
		return empty, badInput("Select a valid history view.")
	}
	if q.NotesOnly {
		query += " AND EXISTS (SELECT 1 FROM work_notes n WHERE n.record=w.id)"
	}
	if a := domain.Scope(ctx); a != nil {
		query += ` AND EXISTS (SELECT 1 FROM workspace_seats x WHERE x.access_id=? AND x.room_slug=w.room)`
		args = append(args, a.ID)
	}
	scopes := map[string]historyScope{}
	cursor := q.Before
	for {
		stmt := query
		params := args
		if cursor != 0 {
			stmt += " AND w.id<?"
			params = append(params, cursor)
		}
		rows, err := tx.QueryContext(ctx, stmt+" ORDER BY w.id DESC LIMIT 128", params...)
		if err != nil {
			return empty, err
		}
		var batch []domain.WorkRecord
		for rows.Next() {
			r, err := scanWorkRecord(rows)
			if err != nil {
				rows.Close()
				return empty, err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return empty, err
		}
		for _, r := range batch {
			cursor = r.ID
			if a := domain.Scope(ctx); a != nil && a.Seats[r.Room] == "" {
				continue
			}
			sc, ok := scopes[r.Room]
			if !ok {
				sc, err = recordScope(ctx, tx, r.Room, actor, session)
				if err != nil {
					return empty, err
				}
				scopes[r.Room] = sc
			}
			if !sc.visible(r) {
				continue
			}
			r.CanWrite = sc.writes(r)
			notes, err := tx.QueryContext(ctx, noteSelect+" WHERE n.room=? AND n.record=? ORDER BY n.id DESC", r.Room, r.ID)
			if err != nil {
				return empty, err
			}
			for notes.Next() {
				note, err := scanWorkNote(notes)
				if err != nil {
					notes.Close()
					return empty, err
				}
				if sc.canRead(r, note) {
					r.Notes = append(r.Notes, note)
				}
			}
			notes.Close()
			if err := notes.Err(); err != nil {
				return empty, err
			}
			if q.NotesOnly && len(r.Notes) == 0 {
				continue
			}
			if !r.Historical && r.Task != "" {
				r.Pending = missingNote(sc, r)
				if q.View == "missing" && r.Pending == "" {
					continue
				}
				for i := range r.Notes {
					if err := attachTrial(ctx, tx, sc, r, &r.Notes[i]); err != nil {
						return empty, err
					}
				}
				if sc.canWrite && sc.leads[r.Department] {
					r.Suggestions, err = priorSuggestions(ctx, tx, r, 0)
					if err != nil {
						return empty, err
					}
				}
				if r.Action == "accept" && r.TaskType != "" && r.Difficulty != "" && (sc.owner || sc.manager || sc.teams[r.Department]) {
					comparison, err := compareHistory(ctx, tx, r)
					if err != nil {
						return empty, err
					}
					r.Comparison = comparison
				}
			}
			if len(out.Records) == q.Limit {
				out.Next = out.Records[len(out.Records)-1].ID
				return out, nil
			}
			out.Records = append(out.Records, r)
		}
		if len(batch) < 128 {
			break
		}
	}
	return out, nil
}

// Only a lead's department note on an accepted task can inform a later
// assignment. Never replay personal notes, another team's work or raw chat.
func (s *Store) WorkLessons(ctx context.Context, room, actor, session string, revision int64) ([]domain.WorkLesson, error) {
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT board FROM company_rooms WHERE room_slug=? AND revision=?`, room, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var b historyBoard
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return nil, err
	}
	for _, job := range b.Jobs {
		if job.Worker != actor || (job.State != "assigned" && job.State != "working") || job.Requirements.Kind == "" || job.Requirements.Difficulty == "" {
			continue
		}
		sc, err := recordScope(ctx, tx, room, actor, session)
		if err != nil {
			return nil, err
		}
		if !sc.canWrite || !sc.teams[job.Department] {
			return nil, nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT n.id,w.task,w.version,w.seq,n.next_step,n.evidence
            FROM work_notes n JOIN work_records w ON w.id=n.record AND n.room=w.room
            JOIN messages m ON m.room_slug=w.room AND m.seq=w.seq
            WHERE n.room=? AND n.scope='department' AND w.department=? AND w.task_type=? AND w.difficulty=?
              AND w.action='accept' AND w.task<>? AND m.history_cleared=0 AND m.recalled_at='' AND m.timeline_hidden=0
              AND NOT EXISTS(SELECT 1 FROM work_notes x WHERE x.supersedes=n.id)
            ORDER BY n.id DESC LIMIT 3`, room, job.Department, job.Requirements.Kind, job.Requirements.Difficulty, job.ID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []domain.WorkLesson
		for rows.Next() {
			lesson := domain.WorkLesson{For: job.ID}
			if err := rows.Scan(&lesson.Note, &lesson.Source, &lesson.Version, &lesson.Seq, &lesson.Next, &lesson.Evidence); err != nil {
				return nil, err
			}
			if strings.TrimSpace(lesson.Next) != "" {
				out = append(out, lesson)
			}
		}
		return out, rows.Err()
	}
	return nil, nil
}
