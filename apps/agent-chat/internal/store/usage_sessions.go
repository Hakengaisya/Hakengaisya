package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// The owner's consent, per seat, to count everything its connected CLI session logs from since
// on, not only its task windows. Nothing is read for a seat without a row.
const usageSessionSchema = `
CREATE TABLE IF NOT EXISTS usage_session_opt_ins (
 member_id TEXT PRIMARY KEY REFERENCES members(member_id) ON DELETE CASCADE,
 client_type TEXT NOT NULL,
 conversation_ref TEXT NOT NULL,
 since INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS usage_calls (
 session TEXT NOT NULL,
 call TEXT NOT NULL,
 at INTEGER NOT NULL,
 input_tokens INTEGER NOT NULL,
 cached_input_tokens INTEGER,
 output_tokens INTEGER NOT NULL,
 cost_usd REAL,
 PRIMARY KEY(session,call)
);
CREATE INDEX IF NOT EXISTS usage_calls_at ON usage_calls(session,at);
CREATE TABLE IF NOT EXISTS usage_call_state (
 session TEXT PRIMARY KEY,
 until INTEGER NOT NULL,
 readable INTEGER NOT NULL
);`

// A session counts as long as an opt-in, the owner's connection and the seat's current binding
// all name it.
const countedSeats = ` FROM usage_session_opt_ins o
 JOIN members m ON m.member_id=o.member_id AND m.removed=0 AND m.client_type=o.client_type AND lower(m.conversation_ref)=o.conversation_ref
 JOIN cli_bindings b ON b.member_id=o.member_id AND b.client_type=o.client_type AND b.conversation_ref=o.conversation_ref
 JOIN rooms r ON r.slug=m.room_slug`

// SetUsageSession records or withdraws that consent. Only a seat the owner connected to its
// current session can be enabled; enabling it again keeps the first date.
func (s *Store) SetUsageSession(ctx context.Context, room, member string, on bool) error {
	if domain.Scope(ctx) != nil {
		return domain.NewError(domain.ErrPermissionDenied, "Only the owner can choose which sessions are counted.", "")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !on {
		// Reading stops and, unless another seat still counts the session, what was collected goes.
		_, err := s.writer.ExecContext(ctx, "DELETE FROM usage_session_opt_ins WHERE member_id=(SELECT member_id FROM members WHERE room_slug=? AND member_id=?)", room, member)
		if err == nil {
			err = pruneUsage(ctx, s.writer)
		}
		return err
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A row for another session of this seat is stale: the consent was for that session.
	if _, err := tx.ExecContext(ctx, `DELETE FROM usage_session_opt_ins WHERE member_id=? AND NOT EXISTS (
 SELECT 1 FROM members m WHERE m.member_id=usage_session_opt_ins.member_id AND m.client_type=usage_session_opt_ins.client_type AND lower(m.conversation_ref)=usage_session_opt_ins.conversation_ref)`, member); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO usage_session_opt_ins(member_id,client_type,conversation_ref,since)
 SELECT m.member_id,m.client_type,b.conversation_ref,? FROM members m
 JOIN cli_bindings b ON b.member_id=m.member_id AND b.client_type=m.client_type AND b.conversation_ref=lower(m.conversation_ref)
 WHERE m.room_slug=? AND m.member_id=? AND m.removed=0 AND m.is_human=0
 ON CONFLICT(member_id) DO NOTHING`, time.Now().UnixMilli(), room, member); err != nil {
		return err
	}
	var enabled bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM usage_session_opt_ins WHERE member_id=?)", member).Scan(&enabled); err != nil {
		return err
	}
	if !enabled {
		return badInput("Connect this seat to a CLI session in App settings first.")
	}
	return tx.Commit()
}

// pruneUsage deletes the stored calls and reading position of every session that is no longer
// counted: the owner withdrew, or the seat was removed or bound to another session.
func pruneUsage(ctx context.Context, db *sql.DB) error {
	const gone = ` WHERE session NOT IN (SELECT o.conversation_ref` + countedSeats + `)`
	_, err := db.ExecContext(ctx, "DELETE FROM usage_call_state"+gone+";DELETE FROM usage_calls"+gone)
	return err
}

// PruneUsage applies pruneUsage; the collector runs it before each round.
func (s *Store) PruneUsage(ctx context.Context) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return pruneUsage(ctx, s.writer)
}

// UsageCollected returns up to when a session's calls are stored and whether its log could be
// read at the last attempt. ok is false before the first attempt.
func (s *Store) UsageCollected(ctx context.Context, session string) (until time.Time, readable, ok bool, err error) {
	var ms int64
	err = s.reader.QueryRowContext(ctx, "SELECT until,readable FROM usage_call_state WHERE session=?", session).Scan(&ms, &readable)
	if errors.Is(err, sql.ErrNoRows) {
		return until, false, false, nil
	}
	return time.UnixMilli(ms).UTC(), readable, err == nil, err
}

// SaveUsageCalls stores what one collection read and where the next one continues. A call
// read again replaces its earlier row.
func (s *Store) SaveUsageCalls(ctx context.Context, session string, calls []domain.UsageCall, until time.Time, readable bool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range calls {
		if _, err := tx.ExecContext(ctx, `INSERT INTO usage_calls(session,call,at,input_tokens,cached_input_tokens,output_tokens,cost_usd) VALUES (?,?,?,?,?,?,?)
 ON CONFLICT(session,call) DO UPDATE SET at=excluded.at,input_tokens=excluded.input_tokens,cached_input_tokens=excluded.cached_input_tokens,output_tokens=excluded.output_tokens,cost_usd=excluded.cost_usd`,
			session, c.ID, c.At.UnixMilli(), c.InputTokens, c.CachedInputTokens, c.OutputTokens, c.CostUSD); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO usage_call_state(session,until,readable) VALUES (?,?,?)
 ON CONFLICT(session) DO UPDATE SET until=excluded.until,readable=excluded.readable`, session, until.UnixMilli(), readable); err != nil {
		return err
	}
	return tx.Commit()
}

// UsageCalls returns a session's stored calls with from <= time < to; a zero bound is open.
func (s *Store) UsageCalls(ctx context.Context, session string, from, to time.Time) ([]domain.UsageCall, error) {
	query, args := "SELECT at,input_tokens,cached_input_tokens,output_tokens,cost_usd FROM usage_calls WHERE session=?", []any{session}
	if !from.IsZero() {
		query, args = query+" AND at>=?", append(args, from.UnixMilli())
	}
	if !to.IsZero() {
		query, args = query+" AND at<?", append(args, to.UnixMilli())
	}
	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UsageCall
	for rows.Next() {
		var c domain.UsageCall
		var at int64
		var cached sql.NullInt64
		var cost sql.NullFloat64
		if err := rows.Scan(&at, &c.InputTokens, &cached, &c.OutputTokens, &cost); err != nil {
			return nil, err
		}
		c.At = time.UnixMilli(at).UTC()
		if cached.Valid {
			c.CachedInputTokens = &cached.Int64
		}
		if cost.Valid {
			c.CostUSD = &cost.Float64
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UsageSessionSources lists a channel's seats the owner connected to a CLI session, and whether
// the session is counted in full.
func (s *Store) UsageSessionSources(ctx context.Context, room string) ([]domain.UsageSessionSource, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT m.member_id,m.display_name,b.client_type,b.conversation_ref,o.since,st.until,st.readable FROM members m
 JOIN cli_bindings b ON b.member_id=m.member_id AND b.client_type=m.client_type AND b.conversation_ref=lower(m.conversation_ref)
 LEFT JOIN usage_session_opt_ins o ON o.member_id=m.member_id AND o.client_type=b.client_type AND o.conversation_ref=b.conversation_ref
 LEFT JOIN usage_call_state st ON st.session=o.conversation_ref
 WHERE m.room_slug=? AND m.removed=0 AND m.is_human=0 ORDER BY m.display_name,m.member_id`, room)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.UsageSessionSource{}
	for rows.Next() {
		var src domain.UsageSessionSource
		var since, until sql.NullInt64
		var readable sql.NullBool
		if err := rows.Scan(&src.MemberID, &src.Name, &src.ClientType, &src.ConversationRef, &since, &until, &readable); err != nil {
			return nil, err
		}
		if src.Enabled = since.Valid; src.Enabled {
			t := time.UnixMilli(since.Int64).UTC()
			src.Since = &t
		}
		if until.Valid {
			t := time.UnixMilli(until.Int64).UTC()
			src.CollectedUntil, src.Readable = &t, readable.Bool
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// UsageSessions lists the seats whose session the owner connected and allowed to be counted,
// ordered by session, for one server or, with an empty ID, all. A seat that was removed or
// bound elsewhere since is left out.
func (s *Store) UsageSessions(ctx context.Context, serverID string) ([]domain.UsageSessionSeat, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT m.room_slug,m.member_id,m.display_name,o.client_type,o.conversation_ref,o.since`+countedSeats+`
 WHERE ?='' OR r.server_id=? ORDER BY o.conversation_ref,m.room_slug`, serverID, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UsageSessionSeat
	for rows.Next() {
		var seat domain.UsageSessionSeat
		var since int64
		if err := rows.Scan(&seat.Room, &seat.MemberID, &seat.Name, &seat.Client, &seat.Session, &since); err != nil {
			return nil, err
		}
		seat.Since = time.UnixMilli(since).UTC()
		out = append(out, seat)
	}
	return out, rows.Err()
}

// UsageTaskWindows returns when seats of a session were working on a task: from each start to
// that task's next stop, submission or start, whoever recorded it. A zero End is still open.
func (s *Store) UsageTaskWindows(ctx context.Context, session string) ([]domain.UsageWindow, error) {
	const posted = " JOIN messages msg ON msg.room_slug=e.room_slug AND msg.seq=e.seq"
	rows, err := s.reader.QueryContext(ctx, `SELECT msg.created_at,(SELECT msg.created_at FROM company_events e`+posted+`
  WHERE e.room_slug=began.room_slug AND e.revision>began.revision AND json_extract(e.action,'$.id')=json_extract(began.action,'$.id')
   AND json_extract(e.action,'$.op') IN ('start','stopped','submit') ORDER BY e.revision LIMIT 1)
 FROM members o JOIN company_events began ON began.room_slug=o.room_slug AND began.actor=o.member_id AND json_extract(began.action,'$.op')='start'
 JOIN messages msg ON msg.room_slug=began.room_slug AND msg.seq=began.seq
 WHERE lower(o.conversation_ref)=?`, session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UsageWindow
	for rows.Next() {
		var start string
		var end sql.NullString
		if err := rows.Scan(&start, &end); err != nil {
			return nil, err
		}
		w := domain.UsageWindow{Start: parseTime(start)}
		if end.Valid {
			w.End = parseTime(end.String)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
