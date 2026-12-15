package store

import (
	"context"
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// The room list is already scoped. Aggregate only visible rows after this
// viewer's cursor. Unanswered cards stay actionable after their message is read.
func roomAttention(ctx context.Context, db historyReader, r *domain.Room) error {
	r.Attention = domain.Attention{}
	if r.Archived || r.ChannelType == "roadmap" {
		return nil
	}
	cursor := r.HumanLastReadSeq
	if r.MyLastReadSeq != nil {
		cursor = *r.MyLastReadSeq
	}
	if r.OpenQuestionCount > 0 {
		if err := questionAttention(ctx, db, r); err != nil {
			return err
		}
	}
	if r.LatestSeq <= cursor {
		return nil
	}
	viewer := "human_" + r.Slug
	if a := domain.Scope(ctx); a != nil {
		viewer = a.Seats[r.Slug]
	}
	var pending int
	err := db.QueryRowContext(ctx, `SELECT
  count(*) FILTER (WHERE kind IN ('chat','proposal','decision') AND (no_broadcast_wake=0 OR announcement<>'') AND review_status='' AND member_id<>?),
  count(*) FILTER (WHERE member_id<>? AND EXISTS (
    SELECT 1 FROM json_each(CASE WHEN json_valid(mentions_json) THEN mentions_json ELSE '[]' END)
      WHERE value IN ('all',?)
  )),
  count(*) FILTER (WHERE review_status IN ('blocked','changes_requested')),
  count(*) FILTER (WHERE review_status='pending' OR (review_status='' AND kind='system' AND ?='review')),
  count(*) FILTER (WHERE review_status='approved' OR (review_status='' AND kind='system' AND ?='progress'))
 FROM messages m WHERE room_slug=? AND seq>? AND seq<=?
  AND timeline_hidden=0 AND recalled_at='' AND kind<>'pass' AND question_id=''`,
		viewer, viewer, viewer, feedPurpose(r), feedPurpose(r), r.Slug, cursor, r.LatestSeq).Scan(
		&r.Attention.Conversations, &r.Attention.Mentions, &r.Attention.Blockers, &pending, &r.Attention.Updates)
	if err != nil {
		return err
	}
	r.Attention.Pending += pending
	return nil
}

// Only a viewer who can decide should see a pulsing indicator.
func questionAttention(ctx context.Context, db historyReader, r *domain.Room) error {
	var deliveries string
	var required int
	err := db.QueryRowContext(ctx, `SELECT count(*),
  count(*) FILTER (WHERE d.question_id IS NULL AND (q.blocking=1 OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN json_valid(q.items_json) THEN q.items_json ELSE '[]' END) item
    WHERE json_extract(item.value,'$.kind')='approval') OR EXISTS (SELECT 1 FROM verdict_cards v WHERE v.question_id=q.id))),
  json_group_array(q.id) FILTER (WHERE d.question_id IS NOT NULL)
 FROM questions q LEFT JOIN delivery_cards d ON d.question_id=q.id
 WHERE q.room_slug=? AND q.status='open'`, r.Slug).Scan(&r.OpenQuestionCount, &required, &deliveries)
	if err != nil {
		return err
	}
	if domain.Scope(ctx) == nil {
		r.Attention.Urgent = required
	}
	if deliveries != "[]" {
		var ids []string
		if err = json.Unmarshal([]byte(deliveries), &ids); err != nil {
			return err
		}
		for _, id := range ids {
			card, _, err := readDelivery(ctx, db, r.Slug, id)
			if err == nil && (card.CanReview || card.CanMerge) {
				r.Attention.Urgent++
			}
		}
	}
	r.Attention.Pending = max(0, r.OpenQuestionCount-r.Attention.Urgent)
	return nil
}

func feedPurpose(r *domain.Room) string {
	if r.Feed == nil {
		return ""
	}
	return r.Feed.Purpose
}
