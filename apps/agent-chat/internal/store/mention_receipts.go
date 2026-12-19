package store

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type FollowUpRef struct {
	Task        string `json:"task"`
	Version     int    `json:"version"`
	GoalVersion int    `json:"goal_version"`
}

type PendingMention struct {
	FollowUp  *FollowUpRef        `json:"follow_up,omitempty"`
	Room      string              `json:"room"`
	Seq       int64               `json:"seq"`
	After     int64               `json:"after_seq"`
	Review    domain.ReviewStatus `json:"review_status,omitempty"`
	Delivered bool                `json:"delivered"`
}

// PendingMentions returns pointers only. The channel and sequence form a stable key across reconnects.
func (s *Store) PendingMentions(ctx context.Context, slug, id, session string) ([]PendingMention, error) {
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
	rows, err := s.reader.QueryContext(ctx, `SELECT msg.seq,msg.review_status,msg.seq<=m.last_delivered_seq,
        COALESCE(json_extract(e.action,'$.id'),''),COALESCE(json_extract(e.action,'$.version'),0),COALESCE(json_extract(e.action,'$.goal_version'),0)
        FROM members m JOIN rooms r ON m.room_slug=r.slug
        JOIN messages msg ON msg.room_slug=m.room_slug AND msg.seq>m.last_read_seq
        LEFT JOIN company_events e ON e.room_slug=msg.room_slug AND e.seq=msg.seq AND json_extract(e.action,'$.op')='follow_up'
          AND json_extract(e.action,'$.worker')=m.member_id
        WHERE m.room_slug=? AND m.member_id=? AND m.mcp_session_id=? AND m.removed=0 AND m.muted=0
        AND m.is_human=0 AND m.status<>'offline' AND r.archived=0
        AND (?='' OR EXISTS (SELECT 1 FROM workspace_seats seat JOIN workspace_access a ON a.id=seat.access_id
          WHERE seat.member_id=m.member_id AND seat.room_slug=m.room_slug AND a.server_id=r.server_id
            AND a.digest=? AND (r.min_role='worker' OR r.min_role='lead' AND a.role='lead')))
        AND msg.member_id<>m.member_id AND msg.kind NOT IN ('pass','system') AND msg.history_cleared=0
        AND msg.announcement='' AND msg.recalled_at='' AND msg.timeline_hidden=0 AND msg.question_id=''
        AND EXISTS(SELECT 1 FROM json_each(CASE WHEN json_valid(msg.mentions_json) THEN msg.mentions_json ELSE '[]' END)
          WHERE value=m.member_id OR value='all')
        ORDER BY msg.seq LIMIT 13`, slug, id, session, digest, digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hints []PendingMention
	for rows.Next() {
		h := PendingMention{Room: slug}
		var follow FollowUpRef
		if err := rows.Scan(&h.Seq, &h.Review, &h.Delivered, &follow.Task, &follow.Version, &follow.GoalVersion); err != nil {
			return nil, err
		}
		if follow.Task != "" {
			h.FollowUp = &follow
		}
		h.After = h.Seq - 1
		hints = append(hints, h)
	}
	return hints, rows.Err()
}

func offlineTargets(message *domain.Message, roster []domain.Member) []domain.DeliveryWarning {
	if message.Kind == domain.KindPass || message.Kind == domain.KindSystem || message.Announcement != "" || len(message.Mentions) == 0 {
		return nil
	}
	targets := make(map[string]bool, len(message.Mentions))
	for _, id := range message.Mentions {
		targets[id] = true
	}
	var warnings []domain.DeliveryWarning
	for _, m := range roster {
		if !targets[m.MemberID] || m.MemberID == message.MemberID || m.IsHuman || m.Removed || m.Status != domain.StatusOffline || m.LastDeliveredSeq >= message.Seq || m.LastReadSeq >= message.Seq {
			continue
		}
		state := "offline_undelivered"
		if m.Muted {
			state = "offline_muted"
		}
		warnings = append(warnings, domain.DeliveryWarning{MemberID: m.MemberID, Seq: message.Seq, State: state})
	}
	return warnings
}
