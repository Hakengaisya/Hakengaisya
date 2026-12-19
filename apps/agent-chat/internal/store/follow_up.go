package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A retry uses the event journal, including messages older than the board preview.
// The revision guard leaves the normal optimistic commit check in charge of races.
func (s *Store) PreviousFollowUp(ctx context.Context, slug, actor, request string, revision int64) (json.RawMessage, error) {
	var data string
	err := s.reader.QueryRowContext(ctx, `SELECT json_set(action,'$.revision',revision)
		FROM company_events WHERE room_slug=? AND actor=? AND revision<=?
		AND json_extract(action,'$.op')='follow_up' AND json_extract(action,'$.request_id')=?
		ORDER BY revision LIMIT 1`, slug, actor, revision, request).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return json.RawMessage(data), err
}

// Only an explicit, visible reply from the targeted employee counts as a response.
func (s *Store) FollowUps(ctx context.Context, slug string, revision int64) (map[string][]domain.FollowUp, error) {
	rows, err := s.reader.QueryContext(ctx, `WITH recent AS (
		SELECT e.seq,e.actor,json_extract(e.action,'$.id') AS task,json_extract(e.action,'$.worker') AS worker,
			json_extract(e.action,'$.version') AS version,json_extract(e.action,'$.goal_version') AS goal,
			row_number() OVER (PARTITION BY json_extract(e.action,'$.id') ORDER BY e.revision DESC) AS position
		FROM company_events e WHERE e.room_slug=?1 AND e.revision<=?2 AND json_extract(e.action,'$.op')='follow_up'
	)
	SELECT f.task,f.seq,f.actor,f.worker,f.version,f.goal,m.last_read_seq>=f.seq,m.last_delivered_seq>=f.seq,
		COALESCE((SELECT r.seq FROM messages r WHERE r.room_slug=?1 AND r.reply_to_seq=f.seq AND r.member_id=f.worker
			AND r.seq>f.seq AND r.kind NOT IN ('system','pass') AND r.history_cleared=0 AND r.recalled_at=''
			AND r.timeline_hidden=0 AND r.announcement='' AND r.question_id='' ORDER BY r.seq DESC LIMIT 1),0)
	FROM recent f JOIN members m ON m.room_slug=?1 AND m.member_id=f.worker
	JOIN messages src ON src.room_slug=?1 AND src.seq=f.seq AND src.history_cleared=0 AND src.recalled_at='' AND src.timeline_hidden=0
	WHERE f.position<=3 ORDER BY f.seq DESC`, slug, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result map[string][]domain.FollowUp
	for rows.Next() {
		var task string
		var item domain.FollowUp
		if err := rows.Scan(&task, &item.Seq, &item.Sender, &item.Worker, &item.Version, &item.GoalVersion, &item.Read, &item.Delivered, &item.ReplySeq); err != nil {
			return nil, err
		}
		if result == nil {
			result = make(map[string][]domain.FollowUp)
		}
		result[task] = append(result[task], item)
	}
	return result, rows.Err()
}
