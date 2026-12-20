package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// One coalesced high-water mark per membership. The messages themselves are the
// inbox. Never acknowledge delivery merely because a process was launched.
const wakeSchema = `
CREATE TABLE IF NOT EXISTS member_wakes (
    member_id TEXT PRIMARY KEY REFERENCES members(member_id) ON DELETE CASCADE,
    pending_seq INTEGER NOT NULL DEFAULT 0,
    worker_thread TEXT NOT NULL DEFAULT ''
);
CREATE TRIGGER IF NOT EXISTS wake_ack AFTER UPDATE OF last_read_seq, status, auto_wake, muted, removed ON members
WHEN NEW.last_read_seq > OLD.last_read_seq OR NEW.status = 'offline' OR NEW.auto_wake = 0 OR NEW.muted = 1 OR NEW.removed = 1
BEGIN
    UPDATE member_wakes SET pending_seq = 0 WHERE member_id = NEW.member_id AND pending_seq > 0
        AND (pending_seq <= NEW.last_read_seq OR NEW.status = 'offline' OR NEW.auto_wake = 0 OR NEW.muted = 1 OR NEW.removed = 1);
END;
CREATE TRIGGER IF NOT EXISTS wake_rebind AFTER UPDATE OF conversation_ref, workspace, client_type ON members
WHEN NEW.conversation_ref <> OLD.conversation_ref OR NEW.workspace <> OLD.workspace OR NEW.client_type <> OLD.client_type
BEGIN
    DELETE FROM member_wakes WHERE member_id = NEW.member_id;
END;
`

func queueWake(ctx context.Context, tx *sql.Tx, m domain.Member, msg domain.Message) error {
	if m.IsHuman || m.Removed || m.Muted || !m.AutoWake || m.Status == domain.StatusOffline ||
		m.ConversationRef == "" || msg.Kind == domain.KindPass || msg.Kind == domain.KindSystem ||
		!domain.MessageWakesMember(msg, m) {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
        INSERT INTO member_wakes(member_id, pending_seq)
        SELECT ?, ? FROM rooms WHERE slug = ? AND paused = 0 AND archived = 0
        ON CONFLICT(member_id) DO UPDATE SET pending_seq = MAX(pending_seq, excluded.pending_seq)`,
		m.MemberID, msg.Seq, m.RoomSlug)
	if err != nil {
		return fmt.Errorf("persist wake trigger: %w", err)
	}
	return nil
}

type PendingWake struct {
	Room, MemberID string
	Seq            int64
	VisibleSeq     int64
	State          string
	Attempt        string
	RecordedAt     time.Time
}

// A no-reply acknowledgement must not advance a replacement member's cursor.
func (s *Store) AcknowledgeWorker(ctx context.Context, m domain.Member, seq int64) (domain.Member, error) {
	s.writeMu.Lock()
	res, err := s.writer.ExecContext(ctx, `
		UPDATE members SET last_read_seq = MAX(last_read_seq, ?), last_delivered_seq = MAX(last_delivered_seq, ?)
		WHERE member_id = ? AND room_slug = ? AND conversation_ref = ? AND workspace = ?
		  AND client_type = ? AND client_type IN ('codex-worker','omp-worker','claude-worker','antigravity-worker') AND status <> 'offline' AND auto_wake = 1 AND removed = 0 AND muted = 0
		  AND EXISTS (SELECT 1 FROM messages WHERE room_slug = ? AND seq = ?)`,
		seq, seq, m.MemberID, m.RoomSlug, m.ConversationRef, m.Workspace, m.ClientType, m.RoomSlug, seq)
	s.writeMu.Unlock()
	if err != nil {
		return domain.Member{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return domain.Member{}, fmt.Errorf("worker acknowledgement is stale")
	}
	return s.GetMember(ctx, m.RoomSlug, m.MemberID)
}

func (s *Store) PendingWakes(ctx context.Context) ([]PendingWake, error) {
	rows, err := s.reader.QueryContext(ctx, `
        SELECT m.room_slug,m.member_id,w.pending_seq,COALESCE(a.state,''),COALESCE(a.attempt,''),COALESCE(a.recorded_at,''),
        CASE WHEN msg.timeline_hidden=0 THEN msg.seq ELSE COALESCE((
            SELECT q.message_seq FROM questions q JOIN messages card ON card.room_slug=q.room_slug AND card.seq=q.message_seq
            WHERE q.room_slug=msg.room_slug AND q.id=msg.question_id AND q.answer_seq=msg.seq AND q.message_seq=msg.reply_to_seq
              AND card.timeline_hidden=0 AND card.history_cleared=0 AND card.recalled_at='' AND card.question_id=q.id
        ),0) END
        FROM members m JOIN member_wakes w USING(member_id)
        LEFT JOIN wake_attempts a ON a.member_id=m.member_id AND a.seq=w.pending_seq
        JOIN messages msg ON msg.room_slug=m.room_slug AND msg.seq=w.pending_seq
        WHERE w.pending_seq > m.last_read_seq AND m.auto_wake = 1 AND m.muted = 0 AND m.removed = 0
            AND msg.history_cleared=0 AND msg.recalled_at=''
            AND m.status <> 'offline' AND m.is_human = 0 ORDER BY m.room_slug,m.member_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []PendingWake
	for rows.Next() {
		var w PendingWake
		var at string
		if err := rows.Scan(&w.Room, &w.MemberID, &w.Seq, &w.State, &w.Attempt, &at, &w.VisibleSeq); err != nil {
			return nil, err
		}
		w.RecordedAt = parseTime(at)
		result = append(result, w)
	}
	return result, rows.Err()
}

// The private App Server thread never replaces the desktop conversation_ref.
// A delayed response from a previous binding cannot overwrite a new one.
func (s *Store) WorkerThread(ctx context.Context, m domain.Member) (string, error) {
	var id string
	err := s.reader.QueryRowContext(ctx, `
        SELECT COALESCE(worker_thread, '') FROM members LEFT JOIN member_wakes USING(member_id)
        WHERE member_id = ? AND room_slug = ? AND conversation_ref = ? AND workspace = ?
            AND client_type = ? AND client_type IN ('codex-worker','omp-worker','claude-worker','antigravity-worker') AND removed = 0 AND muted = 0 AND is_human = 0`,
		m.MemberID, m.RoomSlug, m.ConversationRef, m.Workspace, m.ClientType).Scan(&id)
	return id, err
}

func (s *Store) BindWorkerThread(ctx context.Context, m domain.Member, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	res, err := s.writer.ExecContext(ctx, `
        INSERT INTO member_wakes(member_id, worker_thread)
        SELECT member_id, ? FROM members WHERE member_id = ? AND room_slug = ? AND conversation_ref = ?
            AND workspace = ? AND client_type = ? AND client_type IN ('codex-worker','omp-worker','claude-worker','antigravity-worker') AND removed = 0 AND muted = 0 AND is_human = 0
          AND (client_type<>'antigravity-worker' OR (status<>'offline' AND auto_wake=1
            AND NOT EXISTS(SELECT 1 FROM member_wakes w WHERE w.member_id<>members.member_id AND lower(w.worker_thread)=lower(?))
            AND NOT EXISTS(SELECT 1 FROM members other WHERE other.removed=0 AND lower(other.conversation_ref)=lower(?))))
        ON CONFLICT(member_id) DO UPDATE SET worker_thread = excluded.worker_thread
            WHERE worker_thread = '' OR worker_thread = excluded.worker_thread`,
		id, m.MemberID, m.RoomSlug, m.ConversationRef, m.Workspace, m.ClientType, id, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("Worker binding changed")
	}
	return nil
}
