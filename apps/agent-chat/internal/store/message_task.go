package store

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func checkMessageSource(ctx context.Context, db historyReader, slug string, src *domain.MessageSource) error {
	if src == nil {
		return nil
	}
	if src.Room != slug || src.Seq <= 0 || src.ID <= 0 {
		return badInput("Choose a message from this channel.")
	}
	var valid bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(
      SELECT 1 FROM messages m JOIN rooms r ON r.slug=m.room_slug
      WHERE m.room_slug=? AND m.seq=? AND m.id=? AND m.edited_at=? AND m.created_at=?
        AND m.history_cleared=0 AND m.timeline_hidden=0 AND m.recalled_at=''
        AND m.question_id='' AND m.announcement='' AND m.no_broadcast_wake=0
        AND m.kind IN ('chat','proposal','decision') AND r.archived=0 AND r.paused=0
        AND (r.max_auto_turns=0 OR r.auto_turns_used<r.max_auto_turns)
        AND r.channel_type NOT IN ('announcement','roadmap')
        AND NOT EXISTS(SELECT 1 FROM company_feeds WHERE destination=r.slug))`,
		slug, src.Seq, src.ID, src.EditedAt, src.CreatedAt).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return badInput("The source message changed or is unavailable. Reopen the channel and check the message.")
	}
	return nil
}

func (s *Store) CheckMessageSource(ctx context.Context, slug string, src *domain.MessageSource) error {
	return checkMessageSource(ctx, s.reader, slug, src)
}
