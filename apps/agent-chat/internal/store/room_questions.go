package store

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// RoomQuestion is a pointer to a card posted by this seat. Only list_questions
// returns its prompts or answers.
type RoomQuestion struct {
	ID        string `json:"question_id"`
	Room      string `json:"room"`
	Seq       int64  `json:"message_seq"`
	Status    string `json:"status"`
	Blocking  bool   `json:"blocking,omitempty"`
	AnswerSeq *int64 `json:"answer_seq,omitempty"`
}

func (s *Store) RoomQuestions(ctx context.Context, slug, id, session string) ([]RoomQuestion, error) {
	if session == "" {
		return nil, nil
	}
	digest := ""
	if a := domain.Scope(ctx); a != nil {
		if a.Digest == "" || a.Seats[slug] != id || !a.Writable[slug] {
			return nil, nil
		}
		digest = a.Digest
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT q.id, q.message_seq, q.status, q.blocking, q.answer_seq
        FROM questions q JOIN members m ON m.room_slug=q.room_slug AND m.member_id=q.member_id
        JOIN rooms r ON r.slug=q.room_slug
        JOIN messages msg ON msg.room_slug=q.room_slug AND msg.seq=q.message_seq
        WHERE q.room_slug=? AND q.member_id=? AND m.mcp_session_id=?
        AND m.removed=0 AND m.muted=0 AND m.is_human=0 AND m.status<>'offline' AND r.archived=0
        AND msg.history_cleared=0 AND msg.recalled_at='' AND msg.timeline_hidden=0
        AND (q.status='open' OR q.answer_seq>m.last_read_seq)
        AND NOT EXISTS(SELECT 1 FROM delivery_cards d WHERE d.question_id=q.id)
        AND NOT EXISTS(SELECT 1 FROM verdict_cards v WHERE v.question_id=q.id)
        AND (?='' OR EXISTS (SELECT 1 FROM workspace_seats seat JOIN workspace_access a ON a.id=seat.access_id
          WHERE seat.member_id=m.member_id AND seat.room_slug=m.room_slug AND a.server_id=r.server_id
            AND a.digest=? AND (r.min_role='worker' OR r.min_role='lead' AND a.role='lead')))
        ORDER BY q.blocking DESC,q.message_seq DESC LIMIT 13`, slug, id, session, digest, digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []RoomQuestion
	for rows.Next() {
		ref := RoomQuestion{Room: slug}
		if err := rows.Scan(&ref.ID, &ref.Seq, &ref.Status, &ref.Blocking, &ref.AnswerSeq); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}
