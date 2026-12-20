package store

import (
	"context"
	"database/sql"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func saveCLIBinding(ctx context.Context, tx *sql.Tx, next domain.Member) error {
	// A new connection never inherits a previous choice to read usage.
	if _, err := tx.ExecContext(ctx, "DELETE FROM cli_usage_opt_ins WHERE member_id=?", next.MemberID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO cli_bindings(member_id,client_type,conversation_ref) VALUES (?,?,lower(?))
        ON CONFLICT(member_id) DO UPDATE SET client_type=excluded.client_type,conversation_ref=excluded.conversation_ref`, next.MemberID, next.ClientType, next.ConversationRef)
	return err
}

// Bind only the selected seat. The seat guard also pins Work assignments.
func (s *Store) ConnectCLI(ctx context.Context, a *domain.Access, before, next domain.Member) (domain.Member, error) {
	if a == nil || domain.Scope(ctx) != nil || before.ClientType != "invited" || before.ConversationRef != a.ID || a.Seats[before.RoomSlug] != before.MemberID || a.Digest == "" {
		return domain.Member{}, badInput("The paired client does not own this seat.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return domain.Member{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE members SET client_type=?,conversation_ref=?,workspace=?
		WHERE room_slug=? AND member_id=? AND is_human=0 AND removed=0 AND muted=0
		AND client_type=? AND conversation_ref=? AND workspace=? AND auto_wake=0
		AND status IN ('offline','idle') AND mcp_session_id=?
		AND EXISTS (SELECT 1 FROM workspace_seats s JOIN workspace_access a ON a.id=s.access_id
		  JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
		  WHERE s.member_id=members.member_id AND s.room_slug=members.room_slug AND a.digest=?
		  AND r.archived=0 AND r.paused=0 AND r.channel_type NOT IN ('announcement','roadmap')
		  AND NOT EXISTS(SELECT 1 FROM company_feeds WHERE destination=r.slug)
		  AND (r.min_role='worker' OR a.role='lead' AND r.min_role='lead'))
		AND NOT EXISTS (SELECT 1 FROM members m LEFT JOIN workspace_seats other ON other.member_id=m.member_id
		  WHERE m.removed=0 AND m.is_human=0 AND lower(m.conversation_ref)=lower(?)
		  AND (other.access_id IS NULL OR other.access_id<>? OR m.client_type<>? OR m.workspace<>?))`,
		next.ClientType, next.ConversationRef, next.Workspace, before.RoomSlug, before.MemberID,
		before.ClientType, before.ConversationRef, before.Workspace, before.MCPSessionID, a.Digest,
		next.ConversationRef, a.ID, next.ClientType, next.Workspace)
	if err != nil {
		return domain.Member{}, s.translateErr(err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return domain.Member{}, domain.NewError(domain.ErrSeatInUse, "The seat changed or this session is already in use.", "Refresh the channel and check the session ID.")
	}
	if err := saveCLIBinding(ctx, tx, next); err != nil {
		return domain.Member{}, err
	}
	m, err := scanMember(tx.QueryRowContext(ctx, "SELECT "+memberSelectCols+" FROM members WHERE room_slug=? AND member_id=?", before.RoomSlug, before.MemberID))
	if err != nil {
		return domain.Member{}, err
	}
	return m, tx.Commit()
}
