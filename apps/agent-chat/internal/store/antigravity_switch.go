package store

import (
	"context"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (s *Store) HasAntigravityCLI(ctx context.Context, m domain.Member) (bool, error) {
	var found bool
	err := s.reader.QueryRowContext(ctx, `SELECT EXISTS(
       SELECT 1 FROM cli_bindings b JOIN members m USING(member_id)
       WHERE b.member_id=? AND m.room_slug=? AND b.client_type='antigravity'
       AND m.client_type=b.client_type AND lower(m.conversation_ref)=b.conversation_ref AND m.removed=0)`, m.MemberID, m.RoomSlug).Scan(&found)
	return found, err
}

// Switch a single idle, paired seat. Keep its identity and cursors, and let
// the existing Work guard reject changes to pinned conversation bindings.
func (s *Store) SwitchAntigravityCLI(ctx context.Context, a *domain.Access, before domain.Member, ref string) (domain.Member, error) {
	var empty domain.Member
	if domain.Scope(ctx) != nil || a == nil || a.Digest == "" || before.MemberID == "" || a.Seats[before.RoomSlug] != before.MemberID || before.ClientType != "antigravity" || before.Workspace == "" || before.ConversationRef == "" || ref == "" {
		return empty, badInput("Check the paired Antigravity seat.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	if strings.EqualFold(ref, before.ConversationRef) {
		ref = before.ConversationRef
	}
	result, err := tx.ExecContext(ctx, `UPDATE members SET conversation_ref=?,mcp_session_id=''
        WHERE room_slug=? AND member_id=? AND is_human=0 AND removed=0 AND muted=0
        AND client_type='antigravity' AND conversation_ref=? AND workspace=? AND auto_wake=?
        AND status IN ('idle','offline') AND status=? AND mcp_session_id=?
        AND EXISTS(SELECT 1 FROM workspace_seats s JOIN workspace_access a ON a.id=s.access_id
            JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
            WHERE s.member_id=members.member_id AND s.room_slug=members.room_slug AND a.id=? AND a.digest=? AND a.server_id=? AND a.role=?
            AND r.archived=0 AND r.paused=0 AND r.channel_type IN ('discussion','work','review','management')
            AND (r.max_auto_turns=0 OR r.auto_turns_used<r.max_auto_turns)
            AND NOT EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=r.slug)
            AND (r.min_role='worker' OR (r.min_role='lead' AND a.role='lead')))
        AND NOT EXISTS(SELECT 1 FROM cli_bindings b WHERE b.member_id=members.member_id AND b.client_type='antigravity' AND b.conversation_ref=lower(members.conversation_ref))
        AND NOT EXISTS(SELECT 1 FROM member_wakes w WHERE (w.member_id=members.member_id AND w.pending_seq>members.last_read_seq)
             OR lower(w.worker_thread)=lower(?))
        AND NOT EXISTS(SELECT 1 FROM members m LEFT JOIN workspace_seats other ON other.member_id=m.member_id
             WHERE m.removed=0 AND m.is_human=0 AND m.member_id<>members.member_id AND lower(m.conversation_ref)=lower(?)
             AND (other.access_id IS NULL OR other.access_id<>? OR m.client_type<>'antigravity' OR m.workspace<>? OR m.status NOT IN ('idle','offline')))`,
		ref, before.RoomSlug, before.MemberID, before.ConversationRef, before.Workspace, before.AutoWake, before.Status, before.MCPSessionID,
		a.ID, a.Digest, a.ServerID, a.Role, ref, ref, a.ID, before.Workspace)
	if err != nil {
		return empty, s.translateErr(err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return empty, domain.NewError(domain.ErrSeatInUse, "The seat, access or conversation changed. Check pending work and refresh the member card.", "")
	}
	next, err := scanMember(tx.QueryRowContext(ctx, "SELECT "+memberSelectCols+" FROM members WHERE room_slug=? AND member_id=?", before.RoomSlug, before.MemberID))
	if err != nil {
		return empty, err
	}
	if err := saveCLIBinding(ctx, tx, next); err != nil {
		return empty, err
	}
	return next, tx.Commit()
}
