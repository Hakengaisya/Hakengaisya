package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const historySchema = `
CREATE TABLE IF NOT EXISTS work_records (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 room TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 revision INTEGER NOT NULL, seq INTEGER NOT NULL, at TEXT NOT NULL,
 action TEXT NOT NULL, actor TEXT NOT NULL, author TEXT NOT NULL,
 task TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL DEFAULT 0,
 goal INTEGER NOT NULL DEFAULT 0, department TEXT NOT NULL DEFAULT '', team TEXT NOT NULL DEFAULT '',
 worker TEXT NOT NULL DEFAULT '', employee TEXT NOT NULL DEFAULT '', task_type TEXT NOT NULL DEFAULT '',
 difficulty TEXT NOT NULL DEFAULT '', previous TEXT NOT NULL DEFAULT '', historical INTEGER NOT NULL DEFAULT 0,
 UNIQUE(room,revision)
);
CREATE INDEX IF NOT EXISTS records_room_task ON work_records(room,task,id);
CREATE INDEX IF NOT EXISTS records_team ON work_records(room,department,task_type,difficulty,id);
CREATE TABLE IF NOT EXISTS work_notes (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 record INTEGER NOT NULL REFERENCES work_records(id) ON DELETE CASCADE,
 room TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 scope TEXT NOT NULL CHECK(scope IN ('employee','department','project')),
 actor TEXT NOT NULL, author TEXT NOT NULL, at TEXT NOT NULL,
 finding TEXT NOT NULL, evidence TEXT NOT NULL, next_step TEXT NOT NULL,
 supersedes INTEGER REFERENCES work_notes(id) ON DELETE CASCADE,
 request_id TEXT NOT NULL, UNIQUE(room,actor,request_id), UNIQUE(supersedes)
);
CREATE INDEX IF NOT EXISTS notes_record ON work_notes(record,id);
CREATE TABLE IF NOT EXISTS work_lesson_links (
 note INTEGER PRIMARY KEY REFERENCES work_notes(id) ON DELETE CASCADE,
 source INTEGER NOT NULL REFERENCES work_notes(id) ON DELETE CASCADE,
 outcome TEXT NOT NULL CHECK(outcome IN ('verified','regression','inconclusive')),
 CHECK(source<>note)
);
CREATE INDEX IF NOT EXISTS lesson_links_source ON work_lesson_links(source);
`

// Legacy boards cannot establish who held each position at every earlier revision.
// Backfill only values present on the event, its original message or the submission.
func migrateWorkHistory(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, historySchema); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO work_records
        (room,revision,seq,at,action,actor,author,task,title,version,department,worker,employee,historical)
        SELECT e.room_slug,e.revision,e.seq,m.created_at,coalesce(json_extract(e.action,'$.op'),'event'),
          e.actor,m.author_name,coalesce(nullif(e.task,''),u.task,CASE WHEN json_extract(e.action,'$.id') GLOB 'T[0-9]*' THEN json_extract(e.action,'$.id') END,''),
          coalesce(json_extract(e.action,'$.title'),''),coalesce(u.task_version,json_extract(e.action,'$.version'),0),
          coalesce(u.department,json_extract(e.action,'$.department'),''),coalesce(u.member_id,''),
          CASE WHEN u.member_id=e.actor THEN m.author_name ELSE '' END,1
        FROM company_events e JOIN messages m ON m.room_slug=e.room_slug AND m.seq=e.seq
        LEFT JOIN usage_events u ON u.room_slug=e.room_slug AND u.revision=e.revision
        WHERE json_valid(e.action) AND NOT EXISTS(SELECT 1 FROM work_records w WHERE w.room=e.room_slug AND w.revision=e.revision)
        ORDER BY m.id`)
	return err
}

type historyTask struct {
	ID, Title, Department, Worker, State, From string
	Version                                    int
	Goal                                       int                  `json:"goal_version"`
	Supersedes                                 *struct{ ID string } `json:"supersedes"`
	Requirements                               struct {
		Kind       string `json:"task_type"`
		Difficulty string `json:"difficulty"`
	}
	Reviews []struct {
		Worker   string
		Version  int
		Revision int64
	} `json:"review_history"`
}

type historyBoard struct {
	Director, Objective string
	Goals               []struct{ Version int }
	Departments         []struct {
		ID, Lead, Name string
		Staff          []string
	}
	Jobs []historyTask
}

func recordMilestone(ctx context.Context, tx *sql.Tx, room string, actor domain.Member, c *domain.CompanyCommit, seq int64) error {
	var a struct {
		Op, ID, Department, Title, Member string
	}
	var b historyBoard
	if err := json.Unmarshal(c.Action, &a); err != nil {
		return err
	}
	if err := json.Unmarshal(c.Board, &b); err != nil {
		return err
	}
	r := domain.WorkRecord{Room: room, Revision: c.Revision, Seq: seq, At: formatTime(time.Now()), Action: a.Op, Actor: actor.MemberID, Author: actor.DisplayName, Task: eventTask(c.ID), Department: a.Department, Title: a.Title, Goal: 1}
	if r.Task == "" {
		r.Task = eventTask(a.ID)
	}
	if n := len(b.Goals); n > 0 {
		r.Goal = b.Goals[n-1].Version
	}
	if r.Task == "" && strings.HasPrefix(c.ID, "D") {
		r.Department = c.ID
	}
	if a.Op == "staff" || a.Op == "release" || a.Op == "department" || a.Op == "dismiss" {
		r.Worker = a.Member
	}
	for _, j := range b.Jobs {
		if j.ID != r.Task {
			continue
		}
		r.Version, r.Title, r.Department, r.Worker = j.Version, j.Title, j.Department, j.Worker
		r.Goal = max(j.Goal, 1)
		r.TaskType, r.Difficulty = j.Requirements.Kind, j.Requirements.Difficulty
		if j.Supersedes != nil {
			r.Previous = j.Supersedes.ID
		} else if j.From != "" {
			r.Previous = j.From
		}
		if n := len(j.Reviews); n > 0 && j.Reviews[n-1].Revision == c.Revision {
			review := j.Reviews[n-1]
			r.Worker, r.Version = review.Worker, review.Version
		}
		break
	}
	for _, d := range b.Departments {
		if d.ID == r.Department {
			r.Team = d.Name
			break
		}
	}
	for _, m := range c.Roster {
		if m.MemberID == r.Worker {
			r.Employee = m.DisplayName
			break
		}
	}
	if r.Title == "" {
		r.Title = r.Team
	}
	if r.Title == "" {
		r.Title = b.Objective
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO work_records(room,revision,seq,at,action,actor,author,task,title,version,goal,department,team,worker,employee,task_type,difficulty,previous)
        VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, room, r.Revision, seq, r.At, r.Action, r.Actor, r.Author, r.Task, r.Title, r.Version, r.Goal, r.Department, r.Team, r.Worker, r.Employee, r.TaskType, r.Difficulty, r.Previous)
	return err
}

func historyDenied() error {
	return domain.NewError(domain.ErrPermissionDenied, "This work record is outside your current responsibility.", "")
}

type historyScope struct {
	id, name                 string
	owner, canWrite, manager bool
	leads                    map[string]bool
	teams                    map[string]bool
}

// The membership, group roles and the current board are read in the same
// transaction as the note. An invitation's display title grants no authority.
func recordScope(ctx context.Context, tx *sql.Tx, room, actor, session string) (historyScope, error) {
	var raw, server, floor string
	var held bool
	err := tx.QueryRowContext(ctx, `SELECT c.board,r.server_id,r.min_role,r.paused OR (r.max_auto_turns>0 AND r.auto_turns_used>=r.max_auto_turns)
        FROM company_rooms c JOIN rooms r ON r.slug=c.room_slug WHERE r.slug=? AND r.archived=0 AND
        r.channel_type NOT IN ('announcement','roadmap') AND NOT EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=r.slug)`, room).Scan(&raw, &server, &floor, &held)
	if errors.Is(err, sql.ErrNoRows) {
		return historyScope{}, historyDenied()
	}
	if err != nil {
		return historyScope{}, err
	}
	scope := historyScope{leads: map[string]bool{}, teams: map[string]bool{}}
	a := domain.Scope(ctx)
	if a == nil && actor == "" {
		scope.owner, scope.canWrite, scope.manager = true, true, true
		scope.id, scope.name = "human_"+room, "Workspace owner"
		return scope, nil
	}
	if a != nil {
		if actor != "" && actor != a.Seats[room] {
			return scope, historyDenied()
		}
		actor = a.Seats[room]
		if actor == "" || a.ServerID != server || domain.Rank(a.Role) < domain.Rank(floor) {
			return scope, historyDenied()
		}
		var valid bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_access a JOIN workspace_seats s ON s.access_id=a.id
            WHERE a.digest=? AND a.id=? AND a.server_id=? AND a.role=? AND s.room_slug=? AND s.member_id=?)`, a.Digest, a.ID, server, a.Role, room, actor).Scan(&valid); err != nil {
			return scope, err
		}
		if !valid {
			return scope, historyDenied()
		}
	}
	var sid, status string
	var muted bool
	err = tx.QueryRowContext(ctx, `SELECT display_name,mcp_session_id,status,muted FROM members
        WHERE member_id=? AND room_slug=? AND removed=0 AND is_human=0`, actor, room).Scan(&scope.name, &sid, &status, &muted)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, historyDenied()
	}
	if err != nil {
		return scope, err
	}
	if session != "" && session != sid {
		return scope, historyDenied()
	}
	scope.id = actor
	scope.canWrite = !held && !muted && status != "offline" && (a == nil || a.Writable[room])
	var b historyBoard
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return scope, err
	}
	seats, err := companySeats(ctx, tx, room)
	if err != nil {
		return scope, err
	}
	roles, invited := seats.work[actor]
	manage := !invited || slices.Contains(roles, domain.WorkPlan) || slices.Contains(roles, domain.WorkDispatch)
	scope.manager = b.Director == actor && manage
	for _, d := range b.Departments {
		if d.Lead == actor && manage {
			scope.leads[d.ID] = true
		}
		if d.Lead == actor || slices.Contains(d.Staff, actor) {
			scope.teams[d.ID] = true
		}
	}
	return scope, nil
}

func (s historyScope) visible(r domain.WorkRecord) bool {
	return s.owner || s.manager || s.leads[r.Department] || r.Actor == s.id || r.Worker == s.id || s.teams[r.Department]
}
func (s historyScope) canRead(r domain.WorkRecord, n domain.WorkNote) bool {
	if s.owner || n.Actor == s.id {
		return true
	}
	switch n.Scope {
	case "project":
		return s.manager || s.leads[r.Department] || s.teams[r.Department]
	case "department":
		return s.manager || s.teams[r.Department]
	case "employee":
		return s.leads[r.Department] || s.manager && r.Department == ""
	}
	return false
}
func (s historyScope) writes(r domain.WorkRecord) []string {
	if !s.canWrite {
		return nil
	}
	if s.owner {
		return []string{"project"}
	}
	var scopes []string
	if r.Actor == s.id || r.Worker == s.id {
		scopes = append(scopes, "employee")
	}
	if s.leads[r.Department] {
		scopes = append(scopes, "department")
	}
	if s.manager {
		scopes = append(scopes, "project")
	}
	return scopes
}

const recordSelect = `SELECT w.id,w.room,r.title,w.revision,w.seq,w.at,w.action,w.actor,w.author,w.task,w.title,w.version,w.goal,
    w.department,w.team,w.worker,w.employee,w.task_type,w.difficulty,w.previous,w.historical,coalesce(u.attempt,0)
    FROM work_records w JOIN rooms r ON r.slug=w.room
    JOIN messages m ON m.room_slug=w.room AND m.seq=w.seq
    LEFT JOIN usage_events u ON u.room_slug=w.room AND u.revision=w.revision
    WHERE r.archived=0 AND m.history_cleared=0 AND m.recalled_at='' AND m.timeline_hidden=0`

func scanWorkRecord(s interface{ Scan(...any) error }) (domain.WorkRecord, error) {
	var r domain.WorkRecord
	err := s.Scan(&r.ID, &r.Room, &r.Channel, &r.Revision, &r.Seq, &r.At, &r.Action, &r.Actor, &r.Author, &r.Task, &r.Title, &r.Version, &r.Goal,
		&r.Department, &r.Team, &r.Worker, &r.Employee, &r.TaskType, &r.Difficulty, &r.Previous, &r.Historical, &r.Attempt)
	return r, err
}

const noteSelect = `SELECT n.id,n.record,n.scope,n.actor,n.author,n.at,n.finding,n.evidence,n.next_step,coalesce(n.supersedes,0),
    EXISTS(SELECT 1 FROM work_notes x WHERE x.supersedes=n.id) FROM work_notes n`

func scanWorkNote(s interface{ Scan(...any) error }) (domain.WorkNote, error) {
	var n domain.WorkNote
	err := s.Scan(&n.ID, &n.Record, &n.Scope, &n.Actor, &n.Author, &n.At, &n.Finding, &n.Evidence, &n.Next, &n.Supersedes, &n.Replaced)
	return n, err
}

func (s *Store) AppendWorkNote(ctx context.Context, room, actor, session string, in domain.NoteInput) (domain.WorkNote, error) {
	var empty domain.WorkNote
	for _, pair := range []struct {
		v   *string
		max int
	}{{&in.Finding, 1200}, {&in.Evidence, 500}, {&in.Next, 600}, {&in.RequestID, 128}} {
		*pair.v = strings.TrimSpace(*pair.v)
		if *pair.v == "" || utf8.RuneCountInString(*pair.v) > pair.max || strings.ContainsRune(*pair.v, 0) {
			return empty, badInput("Supply a finding, evidence, next step and stable request ID within their limits.")
		}
	}
	if in.Record <= 0 || in.Supersedes < 0 {
		return empty, badInput("Select the original work record.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	scope, err := recordScope(ctx, tx, room, actor, session)
	if err != nil {
		return empty, err
	}
	r, err := scanWorkRecord(tx.QueryRowContext(ctx, recordSelect+" AND w.room=? AND w.id=?", room, in.Record))
	if errors.Is(err, sql.ErrNoRows) {
		return empty, historyDenied()
	}
	if err != nil {
		return empty, err
	}
	if !slices.Contains(scope.writes(r), in.Scope) {
		return empty, historyDenied()
	}
	old, err := scanWorkNote(tx.QueryRowContext(ctx, noteSelect+" WHERE n.room=? AND n.actor=? AND n.request_id=?", room, scope.id, in.RequestID))
	if err == nil {
		if old.Record != in.Record || old.Scope != in.Scope || old.Finding != in.Finding || old.Evidence != in.Evidence || old.Next != in.Next || old.Supersedes != in.Supersedes {
			return empty, badInput("This request ID is already attached to a different entry.")
		}
		var same bool
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(l.source,0)=? AND coalesce(l.outcome,'')=?
            FROM work_notes n LEFT JOIN work_lesson_links l ON n.id=l.note WHERE n.id=?`, in.Lesson, in.Outcome, old.ID).Scan(&same); err != nil {
			return empty, err
		}
		if !same {
			return empty, badInput("This request ID is already attached to a different entry.")
		}
		if err := attachTrial(ctx, tx, scope, r, &old); err != nil {
			return empty, err
		}
		old.Reused = true
		return old, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	var prior any
	if in.Supersedes > 0 {
		old, err := scanWorkNote(tx.QueryRowContext(ctx, noteSelect+" WHERE n.room=? AND n.record=? AND n.id=?", room, in.Record, in.Supersedes))
		if err != nil || old.Actor != scope.id || old.Scope != in.Scope || old.Replaced {
			return empty, badInput("Only the author can correct their latest entry on this record.")
		}
		prior = in.Supersedes
	}
	if in.Lesson != 0 || in.Outcome != "" {
		if err := validateTrial(ctx, tx, r, in); err != nil {
			return empty, err
		}
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO work_notes(record,room,scope,actor,author,at,finding,evidence,next_step,supersedes,request_id) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		in.Record, room, in.Scope, scope.id, scope.name, formatTime(time.Now()), in.Finding, in.Evidence, in.Next, prior, in.RequestID)
	if err != nil {
		return empty, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return empty, err
	}
	if in.Lesson > 0 {
		if _, err := tx.ExecContext(ctx, "INSERT INTO work_lesson_links(note,source,outcome) VALUES(?,?,?)", id, in.Lesson, in.Outcome); err != nil {
			return empty, err
		}
	}
	note, err := scanWorkNote(tx.QueryRowContext(ctx, noteSelect+" WHERE n.id=?", id))
	if err != nil {
		return empty, err
	}
	if err := attachTrial(ctx, tx, scope, r, &note); err != nil {
		return empty, err
	}
	return note, tx.Commit()
}
