package store

import (
	"context"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Only a session previously linked by the local owner can be a usage source.
const linkedCLI = ` FROM cli_bindings b
 JOIN members m ON m.member_id=b.member_id AND m.client_type=b.client_type AND lower(m.conversation_ref)=b.conversation_ref
 JOIN workspace_seats s ON s.member_id=m.member_id AND s.room_slug=m.room_slug
 WHERE m.room_slug=? AND m.removed=0 AND m.is_human=0 AND b.client_type IN ('codex','claude-code','omp')`

func (s *Store) TaskUsageSources(ctx context.Context, room string) ([]domain.TaskUsageSource, error) {
	if domain.Scope(ctx) != nil {
		return nil, badInput("Only the local owner can manage usage sources.")
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT m.member_id, m.display_name, b.client_type, b.conversation_ref, EXISTS (
        SELECT 1 FROM cli_usage_opt_ins p WHERE p.member_id=b.member_id AND p.client_type=b.client_type AND p.conversation_ref=b.conversation_ref)`+linkedCLI+` ORDER BY m.display_name,m.member_id`, room)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []domain.TaskUsageSource{}
	for rows.Next() {
		var source domain.TaskUsageSource
		if err := rows.Scan(&source.MemberID, &source.Name, &source.Client, &source.Session, &source.Enabled); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

func (s *Store) SetTaskUsage(ctx context.Context, room string, in domain.TaskUsageSetting) error {
	if domain.Scope(ctx) != nil || in.Enabled == nil || in.MemberID == "" || in.Client == "" || in.Session == "" {
		return badInput("Select an owner-linked CLI session and a usage setting.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	const selected = linkedCLI + ` AND b.member_id=? AND b.client_type=? AND b.conversation_ref=?`
	args := []any{room, in.MemberID, in.Client, in.Session}
	query := `DELETE FROM cli_usage_opt_ins WHERE member_id IN (SELECT b.member_id` + selected + `)`
	if *in.Enabled {
		// An attempt that was already running at opt-in must stay outside the window.
		query = `INSERT INTO cli_usage_opt_ins(member_id,client_type,conversation_ref,after_revision,enabled_at)
               SELECT b.member_id,b.client_type,b.conversation_ref,COALESCE((SELECT revision FROM company_rooms c WHERE c.room_slug=m.room_slug),0),?` + selected + `
               ON CONFLICT(member_id) DO NOTHING`
		args = append([]any{formatTime(time.Now().UTC())}, args...)
	}
	result, err := s.writer.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return badInput("This session or its setting changed. Refresh the list and try again.")
	}
	return nil
}
