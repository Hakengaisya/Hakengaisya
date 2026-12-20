package store

import (
	"context"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// The Hub matches the notice to a live task. Recheck the board revision and the
// invitation in the transaction that consumes the first attempt.
func (s *Store) ClaimWorkRecovery(ctx context.Context, m domain.Member, seq, revision int64, role, attempt string) (bool, error) {
	if domain.Scope(ctx) != nil || revision <= 0 || seq <= 0 || attempt == "" || m.ConversationRef == "" {
		return false, nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	seats, err := companySeats(ctx, tx, m.RoomSlug)
	if err != nil {
		return false, err
	}
	roles, invited := seats.work[m.MemberID]
	if !invited || role != "stop" && !slices.Contains(roles, role) {
		return false, nil
	}
	var current bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM members m
		JOIN rooms r ON r.slug=m.room_slug
		JOIN workspace_seats s ON s.member_id=m.member_id AND s.room_slug=m.room_slug
		JOIN workspace_access a ON a.id=s.access_id AND a.server_id=r.server_id
		JOIN company_rooms c ON c.room_slug=m.room_slug
		JOIN company_events e ON e.room_slug=m.room_slug AND e.seq=?
		JOIN messages msg ON msg.room_slug=e.room_slug AND msg.seq=e.seq
		WHERE m.member_id=? AND m.room_slug=? AND m.mcp_session_id=? AND c.revision=?
			AND msg.edited_at='' AND msg.timeline_hidden=0 AND msg.announcement=''
			AND EXISTS (SELECT 1 FROM json_each(msg.mentions_json) WHERE value=m.member_id)
			AND m.last_delivered_seq<e.seq AND r.channel_type NOT IN ('announcement','roadmap')
			AND (r.min_role='worker' OR r.min_role='lead' AND a.role='lead')
			AND NOT EXISTS (SELECT 1 FROM company_feeds WHERE destination=r.slug)
			AND NOT EXISTS (
				SELECT 1 FROM members other LEFT JOIN wake_attempts w ON w.member_id=other.member_id
				WHERE lower(other.conversation_ref)=lower(m.conversation_ref) AND other.removed=0 AND other.is_human=0
				AND (other.status NOT IN ('offline','idle') OR w.state='running')
			)
	)`, seq, m.MemberID, m.RoomSlug, m.MCPSessionID, revision).Scan(&current)
	if err != nil || !current {
		return false, err
	}
	ok, err := claimWake(ctx, tx, m, seq, attempt, "", false)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Commit()
}
