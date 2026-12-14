package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// history_cleared records which rows were visible, which were hidden receipts,
// and which questions were open. Restore never exposes a previously hidden row.
const (
	historyVisible = 1
	historyReceipt = 2
	historyOpen    = 3
)

type historyReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func historyCounts(ctx context.Context, db historyReader, room *domain.Room) error {
	cursor := room.HumanLastReadSeq
	if room.MyLastReadSeq != nil {
		cursor = *room.MyLastReadSeq
	}
	var previous, cleared, reopen int
	err := db.QueryRowContext(ctx, `SELECT
 count(*) FILTER (WHERE announcement='' AND kind<>'pass' AND timeline_hidden=0 AND history_cleared=0),
 count(*) FILTER (WHERE history_cleared IN (1,3)),
 count(*) FILTER (WHERE history_cleared=3),
 coalesce(min(seq) FILTER (WHERE timeline_hidden=0 AND kind<>'pass'),0),
 count(*) FILTER (WHERE seq>? AND timeline_hidden=0 AND kind<>'pass' AND recalled_at='')
 FROM messages WHERE room_slug=?`, cursor, room.Slug).Scan(&previous, &cleared, &reopen, &room.FirstVisibleSeq, &room.UnreadCount)
	if err != nil {
		return err
	}
	if domain.Scope(ctx) == nil {
		room.PreviousMessages, room.ClearedMessages, room.ClearedQuestions = previous, cleared, reopen
	}
	return nil
}

func (s *Store) ChangeAnnouncementHistory(ctx context.Context, slug string, in domain.AnnouncementHistoryChange) (domain.Room, []string, error) {
	if domain.Scope(ctx) != nil {
		return domain.Room{}, nil, domain.NewError(domain.ErrPermissionDenied, "Only the owner can manage previous messages.", "")
	}
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return domain.Room{}, nil, err
	}
	if in.Action != "clear" && in.Action != "restore" || in.Count <= 0 || in.Revision == nil || in.Latest == nil || in.OpenQuestions == nil {
		return domain.Room{}, nil, badInput("Choose clear or restore and confirm the current message and question counts.")
	}
	ids, err := s.changeHistory(ctx, norm, in)
	if err != nil {
		return domain.Room{}, nil, err
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	room, err := s.GetRoom(readCtx, norm)
	return room, ids, err
}

func (s *Store) changeHistory(ctx context.Context, slug string, in domain.AnnouncementHistoryChange) ([]string, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	room, err := scanRoom(tx.QueryRowContext(ctx, "SELECT "+roomSelectCols+" FROM rooms r WHERE r.slug=?", slug))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrRoomNotFound, "Channel not found.", "")
	}
	if err != nil {
		return nil, err
	}
	if room.ChannelType != "announcement" || room.Feed != nil || room.Archived {
		return nil, badInput("Choose an active announcement channel outside Work feeds.")
	}
	if err = historyCounts(ctx, tx, &room); err != nil {
		return nil, err
	}
	restore := in.Action == "restore"
	count, questions := room.PreviousMessages, room.OpenQuestionCount
	if restore {
		count, questions = room.ClearedMessages, room.ClearedQuestions
	}
	stale := domain.NewError(domain.ErrHistoryChanged, "History changed. Review the current counts and try again.", "")
	if room.HistoryRevision != *in.Revision || room.LatestSeq != *in.Latest || count != in.Count || questions != *in.OpenQuestions {
		return nil, stale
	}

	at := formatTime(time.Now().UTC())
	var rows *sql.Rows
	if restore {
		rows, err = tx.QueryContext(ctx, `UPDATE questions SET status='open',answered_at=''
     WHERE room_slug=? AND status='cancelled' AND message_seq IN
     (SELECT seq FROM messages WHERE room_slug=? AND announcement='' AND history_cleared=3)
     RETURNING id`, slug, slug)
	} else {
		if _, err = tx.ExecContext(ctx, `UPDATE messages SET
     history_cleared=CASE
       WHEN timeline_hidden=1 THEN ?
       WHEN seq IN (SELECT message_seq FROM questions WHERE room_slug=? AND status='open') THEN ?
       ELSE ? END, timeline_hidden=1
     WHERE room_slug=? AND announcement='' AND kind<>'pass' AND history_cleared=0
     AND (timeline_hidden=0 OR (question_id<>'' AND EXISTS (SELECT 1 FROM questions q WHERE q.id=messages.question_id AND q.room_slug=messages.room_slug AND q.answer_seq=messages.seq)))`, historyReceipt, slug, historyOpen, historyVisible, slug); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE member_wakes SET pending_seq=0
    WHERE member_id IN (SELECT member_id FROM members WHERE room_slug=?)
     AND pending_seq IN (SELECT seq FROM messages WHERE room_slug=? AND history_cleared<>0)`, slug, slug); err != nil {
			return nil, err
		}
		rows, err = tx.QueryContext(ctx, `UPDATE questions SET status='cancelled',answered_at=?
     WHERE room_slug=? AND status='open' AND message_seq IN
     (SELECT seq FROM messages WHERE room_slug=? AND announcement='' AND history_cleared=3)
     RETURNING id`, at, slug, slug)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		changed = append(changed, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(changed) != questions {
		return nil, stale
	}
	if restore {
		if _, err = tx.ExecContext(ctx, `UPDATE messages SET timeline_hidden=CASE WHEN history_cleared=2 THEN 1 ELSE 0 END,
   history_cleared=0 WHERE room_slug=? AND announcement='' AND history_cleared<>0`, slug); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE rooms SET history_revision=history_revision+1,updated_at=? WHERE slug=?", at, slug); err != nil {
		return nil, err
	}
	return changed, tx.Commit()
}
