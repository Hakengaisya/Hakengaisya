package store

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type InventorySeat struct {
	Member domain.Member
	Local  bool
	Model  string
	Effort string
	Bound  bool
}

// Select only current invitation seats and Hub-managed local agents. Keep binding values in SQLite.
func (s *Store) InventorySeats(ctx context.Context) ([]InventorySeat, error) {
	if domain.Scope(ctx) != nil {
		return nil, domain.NewError(domain.ErrPermissionDenied, "Only the owner can view model connections.", "")
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT m.room_slug,m.member_id,m.display_name,m.client_type,m.status,m.muted,m.auto_wake,
        trim(m.conversation_ref)<>'' AND substr(trim(m.conversation_ref),1,7)<>'access_' AND substr(trim(m.conversation_ref),1,1)<>'-',
        l.member_id IS NOT NULL,coalesce(l.model,''),coalesce(l.effort,'')
        FROM members m JOIN rooms r ON m.room_slug=r.slug AND r.archived=0
        LEFT JOIN local_agents l ON l.member_id=m.member_id
        LEFT JOIN workspace_seats s ON s.member_id=m.member_id AND s.room_slug=r.slug
        WHERE m.is_human=0 AND m.removed=0 AND m.client_type<>'system'
        AND (l.member_id IS NOT NULL OR s.member_id IS NOT NULL)
        ORDER BY r.title COLLATE NOCASE,r.slug,m.member_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []InventorySeat
	for rows.Next() {
		var row InventorySeat
		m := &row.Member
		if err = rows.Scan(&m.RoomSlug, &m.MemberID, &m.DisplayName, &m.ClientType, &m.Status, &m.Muted, &m.AutoWake, &row.Bound, &row.Local, &row.Model, &row.Effort); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
