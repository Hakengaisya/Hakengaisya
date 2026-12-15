package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const agentSchema = `
CREATE TABLE IF NOT EXISTS local_agents(
    member_id TEXT PRIMARY KEY REFERENCES members(member_id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    effort TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS local_agent_binding BEFORE UPDATE OF client_type,conversation_ref,workspace ON members
WHEN (OLD.client_type<>NEW.client_type OR OLD.conversation_ref<>NEW.conversation_ref OR OLD.workspace<>NEW.workspace)
  AND EXISTS(SELECT 1 FROM local_agents WHERE member_id=OLD.member_id)
BEGIN
    SELECT RAISE(ABORT,'local agent binding is fixed');
END;
`

type AgentOptions struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// A local worker receives only this channel's eligible messages. It has no personal invitation.
func (s *Store) NewLocalAgent(ctx context.Context, room domain.Room, name, client, workspace, ref string, opts AgentOptions) (domain.Member, error) {
	if domain.Scope(ctx) != nil {
		return domain.Member{}, badInput("Only owners can start a local agent.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return domain.Member{}, err
	}
	defer tx.Rollback()
	id := domain.NewID("mem")
	now := formatTime(time.Now().UTC())
	agent := domain.NormalizeAgentID(name)
	result, err := tx.ExecContext(ctx, `INSERT INTO members(member_id,room_slug,agent_id,display_name,role,client_type,workspace,conversation_ref,status,auto_wake,last_read_seq,last_delivered_seq,joined_at,last_seen_at)
        SELECT ?,slug,?,?,'worker',?,?,?,'idle',1,latest_seq,latest_seq,?,? FROM rooms r
        WHERE slug=? AND server_id=? AND min_role='worker' AND channel_type IN ('work','discussion','review')
        AND paused=0 AND archived=0 AND (max_auto_turns=0 OR auto_turns_used<max_auto_turns)
        AND NOT EXISTS(SELECT 1 FROM company_feeds WHERE destination=r.slug)
        AND NOT EXISTS(SELECT 1 FROM members WHERE room_slug=r.slug AND removed=0 AND (agent_id=? OR lower(display_name)=lower(?)))`,
		id, agent, name, client, workspace, ref, now, now, room.Slug, room.ServerID, agent, name)
	if err != nil {
		return domain.Member{}, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return domain.Member{}, badInput("Use a unique name in an active channel open to workers. Check the turn limit.")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO local_agents(member_id,model,effort) VALUES(?,?,?)", id, opts.Model, opts.Effort); err != nil {
		return domain.Member{}, err
	}
	m, err := scanMember(tx.QueryRowContext(ctx, "SELECT "+memberSelectCols+" FROM members WHERE member_id=?", id))
	if err != nil {
		return domain.Member{}, err
	}
	return m, tx.Commit()
}

func (s *Store) LocalAgentOptions(ctx context.Context, m domain.Member) (AgentOptions, bool, error) {
	var opts AgentOptions
	err := s.reader.QueryRowContext(ctx, `SELECT model,effort FROM local_agents JOIN members USING(member_id)
        WHERE member_id=? AND room_slug=? AND client_type=? AND conversation_ref=? AND workspace=? AND removed=0 AND muted=0`, m.MemberID, m.RoomSlug, m.ClientType, m.ConversationRef, m.Workspace).Scan(&opts.Model, &opts.Effort)
	if errors.Is(err, sql.ErrNoRows) {
		return opts, false, nil
	}
	return opts, err == nil, err
}
