package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// One receipt per current unread trigger. Binding changes delete member_wakes.
// Persist only an opaque attempt ID, the notice sequence, a state and a time.
const wakeAttemptSchema = `
CREATE TABLE IF NOT EXISTS wake_attempts (
 member_id TEXT PRIMARY KEY REFERENCES member_wakes(member_id) ON DELETE CASCADE,
 seq INTEGER NOT NULL CHECK(seq>0),
 attempt TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('running','failed','finished')),
 recorded_at TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS retire_wake_attempt AFTER UPDATE OF pending_seq ON member_wakes
WHEN NEW.pending_seq <> OLD.pending_seq
BEGIN
 DELETE FROM wake_attempts WHERE member_id=NEW.member_id AND seq<>NEW.pending_seq;
END;
`

const (
	WakeAttemptRunning  = "running"
	WakeAttemptFailed   = "failed"
	WakeAttemptFinished = "finished"
)

// BeginWakeAttempt claims a current trigger before the client can be launched.
// Only an explicit manual retry or the scheduled retry of a known failed attempt
// may replace a receipt. An interrupted attempt needs exact owner confirmation.
func (s *Store) BeginWakeAttempt(ctx context.Context, m domain.Member, seq int64, attempt, retry string, manual bool) (bool, error) {
	if seq < 1 || attempt == "" {
		return false, badInput("Missing wake notice or attempt.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return claimWake(ctx, s.writer, m, seq, attempt, retry, manual)
}

func claimWake(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, m domain.Member, seq int64, attempt, retry string, manual bool) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO wake_attempts(member_id,seq,attempt,state,recorded_at)
        SELECT m.member_id,w.pending_seq,?,'running',? FROM members m
        JOIN member_wakes w USING(member_id)
        JOIN rooms r ON r.slug=m.room_slug
        JOIN messages msg ON msg.room_slug=m.room_slug AND msg.seq=w.pending_seq
        WHERE m.room_slug=? AND m.member_id=? AND m.client_type=? AND m.conversation_ref=? AND m.workspace=?
          AND pending_seq=? AND pending_seq>m.last_read_seq AND m.is_human=0 AND m.auto_wake=1
          AND m.muted=0 AND m.removed=0 AND m.status<>'offline' AND (? OR m.status='idle')
          AND r.archived=0 AND r.paused=0 AND (r.max_auto_turns=0 OR r.auto_turns_used<r.max_auto_turns)
          AND msg.history_cleared=0 AND msg.recalled_at=''
          AND (?='' OR EXISTS (SELECT 1 FROM wake_attempts a WHERE a.member_id=m.member_id AND a.seq=w.pending_seq AND a.attempt=?))
        ON CONFLICT(member_id) DO UPDATE SET attempt=excluded.attempt,state=excluded.state,recorded_at=excluded.recorded_at
        WHERE wake_attempts.seq=excluded.seq AND (
          (? AND wake_attempts.state<>'running' AND ?='') OR
          (wake_attempts.attempt=? AND wake_attempts.state=CASE WHEN ? THEN 'running' ELSE 'failed' END))`,
		attempt, formatTime(time.Now()), m.RoomSlug, m.MemberID, m.ClientType, m.ConversationRef, m.Workspace, seq, manual && retry == "", retry, retry, manual, retry, retry, manual)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// A late process result must not overwrite a new notice, binding or attempt.
func (s *Store) FinishWakeAttempt(ctx context.Context, id, attempt string, failed bool) error {
	state := WakeAttemptFinished
	if failed {
		state = WakeAttemptFailed
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.writer.ExecContext(ctx, `UPDATE wake_attempts SET state=?,recorded_at=?
        WHERE member_id=? AND attempt=? AND state='running'`, state, formatTime(time.Now()), id, attempt)
	return err
}
