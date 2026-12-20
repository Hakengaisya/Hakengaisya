package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// The eligible version is the one in effect when this attempt was submitted.
// A correction made after submission does not change that historical reference.
func priorSuggestions(ctx context.Context, tx *sql.Tx, r domain.WorkRecord, id int64) ([]domain.LessonSource, error) {
	if r.Historical || r.Task == "" || r.Department == "" || r.TaskType == "" || r.Difficulty == "" || (r.Action != "accept" && r.Action != "return") {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT n.id,p.task,p.seq,p.version,n.next_step,n.evidence,x.id IS NOT NULL
        FROM work_records a
        JOIN messages am ON am.room_slug=a.room AND am.seq=a.seq
        JOIN work_records p ON p.room=a.room AND p.id<a.id AND p.department=a.department AND p.task_type=a.task_type AND p.difficulty=a.difficulty
        JOIN work_notes n ON n.room=p.room AND n.record=p.id
        JOIN messages m ON m.room_slug=p.room AND m.seq=p.seq
        LEFT JOIN work_notes x ON x.supersedes=n.id
        WHERE a.room=? AND a.task=? AND a.version=? AND a.id<? AND a.action='submit' AND a.historical=0
          AND a.department=? AND a.task_type=? AND a.difficulty=? AND a.worker=?
          AND am.history_cleared=0 AND am.recalled_at='' AND am.timeline_hidden=0
          AND p.task<>a.task AND p.action='accept' AND p.historical=0 AND n.scope='department'
          AND m.history_cleared=0 AND m.recalled_at='' AND m.timeline_hidden=0
          AND julianday(n.at)<julianday(a.at) AND (x.id IS NULL OR julianday(x.at)>=julianday(a.at))
          AND (?=0 OR n.id=?) ORDER BY n.id DESC LIMIT 3`, r.Room, r.Task, r.Version, r.ID, r.Department, r.TaskType, r.Difficulty, r.Worker, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.LessonSource
	for rows.Next() {
		var s domain.LessonSource
		if err := rows.Scan(&s.ID, &s.Task, &s.Seq, &s.Version, &s.Next, &s.Evidence, &s.Replaced); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func validateTrial(ctx context.Context, tx *sql.Tx, r domain.WorkRecord, in domain.NoteInput) error {
	if in.Scope != "department" || in.Lesson <= 0 || (in.Outcome != "verified" && in.Outcome != "regression" && in.Outcome != "inconclusive") {
		return badInput("A department review needs a suggestion and a valid outcome together.")
	}
	suggestions, err := priorSuggestions(ctx, tx, r, in.Lesson)
	if err != nil {
		return err
	}
	if len(suggestions) != 1 {
		return badInput("Select an eligible department suggestion from before submission.")
	}
	return nil
}

func attachTrial(ctx context.Context, tx *sql.Tx, scope historyScope, r domain.WorkRecord, n *domain.WorkNote) error {
	if n.Scope != "department" || (!scope.owner && !scope.manager && !scope.teams[r.Department]) {
		return nil
	}
	var id int64
	var outcome string
	err := tx.QueryRowContext(ctx, "SELECT source,outcome FROM work_lesson_links WHERE note=?", n.ID).Scan(&id, &outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	sources, err := priorSuggestions(ctx, tx, r, id)
	if err != nil {
		return err
	}
	if len(sources) == 1 {
		n.Trial = &domain.LessonOutcome{Source: sources[0], Outcome: outcome}
	}
	return nil
}
