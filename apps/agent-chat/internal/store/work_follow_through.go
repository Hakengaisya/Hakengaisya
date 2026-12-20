package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func missingNote(scope historyScope, r domain.WorkRecord) string {
	kind := ""
	switch {
	case r.Action == "submit" && r.Worker != "" && (scope.owner || scope.leads[r.Department] || r.Worker == scope.id):
		kind = "employee"
	case (r.Action == "accept" || r.Action == "return") && r.Department != "" && (scope.owner || scope.manager || scope.leads[r.Department]):
		kind = "department"
	}
	if kind == "" {
		return ""
	}
	for _, n := range r.Notes {
		if !n.Replaced && n.Scope == kind && (kind != "employee" || n.Actor == r.Worker) {
			return ""
		}
	}
	return kind
}

// Compare only actual, recorded outcomes. No score or adoption is inferred.
func compareHistory(ctx context.Context, tx *sql.Tx, r domain.WorkRecord) (*domain.WorkComparison, error) {
	var out domain.WorkComparison
	var selected int64
	for _, note := range r.Notes {
		if note.Trial != nil && !note.Replaced {
			out.Note = note.Trial.Source.ID
			selected = note.Trial.Source.Seq
			break
		}
	}
	err := tx.QueryRowContext(ctx, `SELECT p.task,p.seq,
        (SELECT count(*) FROM work_records e JOIN messages em ON em.room_slug=e.room AND em.seq=e.seq
          WHERE e.room=p.room AND e.task=p.task AND e.action='return' AND e.id<p.id AND em.history_cleared=0 AND em.recalled_at='' AND em.timeline_hidden=0),
        (SELECT count(*) FROM work_records e JOIN messages em ON em.room_slug=e.room AND em.seq=e.seq
          WHERE e.room=p.room AND e.task=? AND e.action='return' AND e.id<? AND em.history_cleared=0 AND em.recalled_at='' AND em.timeline_hidden=0)
        FROM work_records p JOIN messages m ON m.room_slug=p.room AND m.seq=p.seq
        WHERE p.room=? AND p.department=? AND p.task_type=? AND p.difficulty=? AND p.action='accept' AND p.task<>? AND p.id<?
          AND m.history_cleared=0 AND m.recalled_at='' AND m.timeline_hidden=0 AND p.historical=0
          AND ((?<>0 AND p.seq=?) OR (?=0 AND EXISTS(SELECT 1 FROM work_notes n WHERE n.record=p.id AND n.scope='department' AND
            julianday(n.at)<julianday(?) AND NOT EXISTS(SELECT 1 FROM work_notes x WHERE x.supersedes=n.id AND julianday(x.at)<julianday(?)))))
        ORDER BY p.id DESC LIMIT 1`, r.Task, r.ID, r.Room, r.Department, r.TaskType, r.Difficulty, r.Task, r.ID, selected, selected, selected, r.At, r.At).
		Scan(&out.Task, &out.Seq, &out.Before, &out.After)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Log reminders never reserve seats or delay stop acknowledgements.
func (s *Store) WorkNoteReminders(ctx context.Context, room, actor, session string, revision int64) ([]domain.NoteReminder, error) {
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	sc, err := recordScope(ctx, tx, room, actor, session)
	if err != nil {
		return nil, err
	}
	if !sc.canWrite {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT w.id,w.task,w.version,w.seq,w.action,w.department FROM work_records w
        JOIN messages m ON m.room_slug=w.room AND m.seq=w.seq
        JOIN company_rooms c ON c.room_slug=w.room AND c.revision=?
        WHERE w.room=? AND w.historical=0 AND w.task<>'' AND m.history_cleared=0 AND m.timeline_hidden=0 AND m.recalled_at=''
          AND ((w.action='submit' AND w.worker=?)
            OR (w.action IN ('accept','return') AND EXISTS(SELECT 1 FROM json_each(c.board,'$.departments') d
                WHERE json_extract(d.value,'$.id')=w.department AND json_extract(d.value,'$.lead')=?)))
          AND NOT EXISTS (SELECT 1 FROM work_notes n WHERE n.record=w.id AND n.room=w.room AND
            ((w.action='submit' AND n.actor=w.worker AND n.scope='employee') OR
             (w.action IN ('accept','return') AND n.scope='department')))
        ORDER BY w.id DESC LIMIT 12`, revision, room, actor, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.NoteReminder
	for rows.Next() {
		var r domain.NoteReminder
		var action, department string
		if err := rows.Scan(&r.Record, &r.Task, &r.Version, &r.Seq, &action, &department); err != nil {
			return nil, err
		}
		if action == "submit" {
			r.Scope = "employee"
		} else if sc.leads[department] {
			r.Scope = "department"
		} else {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
