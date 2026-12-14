package store

import (
	"context"
	"database/sql"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// The room list is already scoped. Aggregate only visible rows after this
// viewer's cursor. Unanswered cards stay actionable after their message is read.
func roomAttention(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, r *domain.Room) error {
	r.Attention = domain.Attention{}
	if r.Archived || r.ChannelType == "roadmap" {
		return nil
	}
	cursor := r.HumanLastReadSeq
	if r.MyLastReadSeq != nil {
		cursor = *r.MyLastReadSeq
	}
	if r.OpenQuestionCount > 0 {
		var approvals int
		err := db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER (WHERE EXISTS (
    SELECT 1 FROM json_each(CASE WHEN json_valid(q.items_json) THEN q.items_json ELSE '[]' END) item
    WHERE json_extract(item.value,'$.kind')='approval')) FROM questions q WHERE q.room_slug=? AND q.status='open'`, r.Slug).Scan(&r.OpenQuestionCount, &approvals)
		if err != nil {
			return err
		}
		r.Attention.Urgent = approvals
		r.Attention.Pending = max(0, r.OpenQuestionCount-approvals)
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
  count(*) FILTER (WHERE kind IN ('chat','proposal','decision') AND (no_broadcast_wake=0 OR announcement<>'') AND review_status<>'pending' AND member_id<>?),
  count(*) FILTER (WHERE member_id<>? AND review_status<>'pending' AND (
    EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(mentions_json) THEN mentions_json ELSE '[]' END)
      WHERE value IN ('all',?))
    OR EXISTS (SELECT 1 FROM messages parent WHERE parent.room_slug=m.room_slug
      AND parent.seq=m.reply_to_seq AND parent.member_id=? AND parent.recalled_at='' AND parent.timeline_hidden=0)
  )),
  count(*) FILTER (WHERE review_status IN ('blocked','changes_requested')),
  count(*) FILTER (WHERE review_status='pending' OR (review_status='' AND kind='system' AND ?='review')),
  count(*) FILTER (WHERE review_status='approved' OR (review_status='' AND kind='system' AND ?='progress'))
 FROM messages m WHERE room_slug=? AND seq>? AND seq<=?
  AND timeline_hidden=0 AND recalled_at='' AND kind<>'pass' AND question_id=''`,
		viewer, viewer, viewer, viewer, feedPurpose(r), feedPurpose(r), r.Slug, cursor, r.LatestSeq).Scan(
		&r.Attention.Conversations, &r.Attention.Mentions, &r.Attention.Blockers, &pending, &r.Attention.Updates)
	if err != nil {
		return err
	}
	r.Attention.Pending += pending
	return nil
}

func feedPurpose(r *domain.Room) string {
	if r.Feed == nil {
		return ""
	}
	return r.Feed.Purpose
}
