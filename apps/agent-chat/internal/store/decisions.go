package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Read open cards and their current Work versions in one snapshot. Ordinary
// questions and dispute verdicts can only be answered by the owner.
func (s *Store) PendingDecisions(ctx context.Context, server string) ([]domain.PendingDecision, error) {
	a := domain.Scope(ctx)
	if a != nil {
		server = a.ServerID
		if a.Digest == "" || !a.May(domain.WorkReview) {
			return []domain.PendingDecision{}, nil
		}
	} else if server == "" {
		server = "home"
	}
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if a != nil {
		groups, err := groupWork(ctx, tx, a.Digest)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(domain.ResolveWork(a.Role, groups[a.ID]), domain.WorkReview) {
			return []domain.PendingDecision{}, nil
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT q.id,q.room_slug,q.message_seq,q.title,q.author_name,q.blocking,
        d.question_id IS NOT NULL,v.question_id IS NOT NULL,
        CASE WHEN d.question_id IS NULL THEN q.items_json ELSE '[]' END
        FROM questions q JOIN rooms r ON r.slug=q.room_slug
        JOIN messages m ON m.room_slug=q.room_slug AND m.seq=q.message_seq AND m.question_id=q.id
        LEFT JOIN delivery_cards d ON d.question_id=q.id
        LEFT JOIN verdict_cards v ON v.question_id=q.id
        WHERE r.server_id=? AND r.archived=0 AND r.channel_type NOT IN ('announcement','roadmap')
        AND q.status='open' AND m.history_cleared=0 AND m.recalled_at='' AND m.timeline_hidden=0
        AND NOT EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=r.slug)
        AND (? OR d.question_id IS NOT NULL)
        ORDER BY q.blocking DESC, m.id ASC`, server, a == nil)
	if err != nil {
		return nil, err
	}
	pending, err := decisionRows(rows)
	if err != nil {
		return nil, err
	}
	items := make([]domain.PendingDecision, 0, len(pending))
	for _, item := range pending {
		if item.Action == "delivery" {
			if a != nil && !a.Writable[item.Room] {
				continue
			}
			card, _, err := readDelivery(ctx, tx, item.Room, item.ID)
			if err != nil {
				if e, ok := domain.AsError(err); ok && (e.Code == domain.ErrPermissionDenied || e.Code == domain.ErrDeliveryChanged) {
					continue
				}
				return nil, err
			}
			if card.Server != server || card.Stale || card.Closed || (!card.CanReview && !card.CanMerge) {
				continue
			}
			if a != nil {
				allowed, err := activeDecisionSeat(ctx, tx, a, card.Project)
				if err != nil {
					return nil, err
				}
				if !allowed {
					continue
				}
			}
			item.Project, item.Task, item.Version, item.Title = card.Project, card.Task, card.Version, card.Title
			switch {
			case card.CanReview && card.CanMerge:
				item.Action = "review_and_merge"
			case card.CanReview:
				item.Action = "review"
			default:
				item.Action = "merge"
			}
		}
		items = append(items, item)
	}
	return items, nil
}

func activeDecisionSeat(ctx context.Context, tx *sql.Tx, a *domain.Access, room string) (bool, error) {
	if !a.Writable[room] {
		return false, nil
	}
	var ok bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM members m JOIN rooms r ON r.slug=m.room_slug
        WHERE m.room_slug=? AND m.member_id=? AND m.removed=0 AND m.muted=0 AND m.status<>'offline'
        AND r.paused=0 AND (r.max_auto_turns=0 OR r.auto_turns_used<r.max_auto_turns))`, room, a.Seats[room]).Scan(&ok)
	return ok, err
}

// Close the iterator before resolving linked cards, including on single-connection stores.
func decisionRows(rows *sql.Rows) ([]domain.PendingDecision, error) {
	defer rows.Close()
	var out []domain.PendingDecision
	for rows.Next() {
		var item domain.PendingDecision
		var delivery, verdict bool
		var raw string
		if err := rows.Scan(&item.ID, &item.Room, &item.Seq, &item.Title, &item.Author, &item.Blocking, &delivery, &verdict, &raw); err != nil {
			return nil, err
		}
		if delivery {
			item.Action = "delivery"
		} else {
			var items []domain.QuestionItem
			if err := json.Unmarshal([]byte(raw), &items); err != nil {
				return nil, err
			}
			if len(items) == 0 {
				continue
			}
			if strings.TrimSpace(item.Title) == "" {
				item.Title = items[0].Prompt
			}
			switch {
			case verdict:
				item.Action = "verdict"
			case slices.ContainsFunc(items, func(q domain.QuestionItem) bool { return q.Kind == domain.QuestionKindApproval }):
				item.Action = "approval"
			case domain.DeriveQuestionKind(items) == domain.QuestionKindRanking:
				item.Action = "rank"
			default:
				item.Action = "answer"
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
