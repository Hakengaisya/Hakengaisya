package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A consent is the owner's choice, per seat, to count everything the seat's connected CLI
// session logs, not only its task windows. Nothing is read for a session without a counting
// consent. Stored calls live only while the seat that consented is present and still connected
// to that session; the triggers enforce this in whatever statement changes a seat or binding.
const usageSessionSchema = `
CREATE TABLE IF NOT EXISTS usage_session_consents (
 member_id TEXT PRIMARY KEY REFERENCES members(member_id) ON DELETE CASCADE,
 client_type TEXT NOT NULL,
 conversation_ref TEXT NOT NULL,
 first INTEGER NOT NULL,
 since INTEGER NOT NULL,
 counting INTEGER NOT NULL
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
);
CREATE TRIGGER IF NOT EXISTS usage_invitation_detached AFTER DELETE ON workspace_seats
BEGIN
 DELETE FROM cli_usage_opt_ins WHERE member_id=OLD.member_id;
 UPDATE usage_session_consents SET counting=0 WHERE member_id=OLD.member_id;
 DELETE FROM usage_call_state WHERE session IN (SELECT conversation_ref FROM usage_session_consents WHERE member_id=OLD.member_id)
 AND NOT EXISTS(SELECT 1 FROM usage_session_consents o WHERE o.conversation_ref=usage_call_state.session AND o.counting=1);
END;
CREATE TRIGGER IF NOT EXISTS usage_seat_changed AFTER UPDATE OF removed,client_type,conversation_ref ON members
WHEN OLD.removed<>NEW.removed OR OLD.client_type<>NEW.client_type OR OLD.conversation_ref<>NEW.conversation_ref
BEGIN` + staleConsents + orphanUsage + `END;
CREATE TRIGGER IF NOT EXISTS usage_binding_changed AFTER UPDATE ON cli_bindings BEGIN` + staleConsents + orphanUsage + `END;
CREATE TRIGGER IF NOT EXISTS usage_binding_gone AFTER DELETE ON cli_bindings BEGIN` + staleConsents + orphanUsage + `END;
CREATE TRIGGER IF NOT EXISTS usage_consent_gone AFTER DELETE ON usage_session_consents BEGIN` + orphanUsage + `END;`

// consentSeats are consents whose seat is present and still connected, by the owner, to the
// session the consent names.
const consentSeats = ` FROM usage_session_consents o
 JOIN cli_bindings b ON b.member_id=o.member_id AND b.client_type=o.client_type AND b.conversation_ref=o.conversation_ref
 JOIN members m ON m.member_id=o.member_id AND m.removed=0 AND m.client_type=o.client_type AND lower(m.conversation_ref)=o.conversation_ref
 JOIN rooms r ON r.slug=m.room_slug`

// A retained Work seat may keep historical calls, but only a current grant can collect new ones.
const countingSeat = `o.counting=1 AND EXISTS(SELECT 1 FROM workspace_seats s WHERE s.member_id=o.member_id AND s.room_slug=m.room_slug)`

// staleConsents drops a consent whose seat was removed or bound elsewhere, so that a seat that
// returns later does not resume counting on its own.
const staleConsents = `
 DELETE FROM usage_session_consents WHERE member_id NOT IN (SELECT o.member_id` + consentSeats + `);`

// orphanUsage forgets the reading position of sessions that are not being read, so that a later
// consent starts from its own date, and deletes the calls of sessions no consent covers.
const orphanUsage = `
 DELETE FROM usage_call_state WHERE session NOT IN (SELECT o.conversation_ref` + consentSeats + ` WHERE ` + countingSeat + `);
 DELETE FROM usage_calls WHERE session NOT IN (SELECT o.conversation_ref` + consentSeats + `);`

// SetUsageSession records, stops or forgets a consent. Every form names the client and session
// the owner saw and applies only while the owner's connection of the seat is exactly that one.
// Enabling again keeps the first date. Stopping keeps what was collected; forget, which is only
// accepted together with stopping, deletes it unless another seat's consent covers the session.
func (s *Store) SetUsageSession(ctx context.Context, room, member, client, session string, on, forget bool) error {
	if domain.Scope(ctx) != nil {
		return domain.NewError(domain.ErrPermissionDenied, "Only the owner can choose which sessions are counted.", "")
	}
	if on && forget {
		return badInput("Collected figures can only be deleted when counting is turned off.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var linked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+linkedCLI+` AND b.member_id=? AND b.client_type=? AND b.conversation_ref=?)`, room, member, client, session).Scan(&linked); err != nil {
		return err
	}
	if !linked {
		return badInput("This session or its connection changed. Refresh the list and try again.")
	}
	now := time.Now().UnixMilli()
	switch {
	case on:
		_, err = tx.ExecContext(ctx, `INSERT INTO usage_session_consents(member_id,client_type,conversation_ref,first,since,counting) VALUES (?,?,?,?,?,1)
 ON CONFLICT(member_id) DO UPDATE SET since=excluded.since,counting=1 WHERE usage_session_consents.counting=0`, member, client, session, now, now)
	case forget:
		_, err = tx.ExecContext(ctx, "DELETE FROM usage_session_consents WHERE member_id=?", member)
	default:
		_, err = tx.ExecContext(ctx, "UPDATE usage_session_consents SET counting=0 WHERE member_id=?", member)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, orphanUsage)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// PruneUsage applies the same cleanup as the triggers; the collector runs it before each round.
func (s *Store) PruneUsage(ctx context.Context) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.writer.ExecContext(ctx, staleConsents+orphanUsage)
	return err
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
// read again replaces its earlier row. since is the consent the collection started under: when
// the owner stopped, deleted or renewed it while the log was being read, nothing is stored.
func (s *Store) SaveUsageCalls(ctx context.Context, session string, since time.Time, calls []domain.UsageCall, until time.Time, readable bool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT MIN(o.since)"+consentSeats+" WHERE "+countingSeat+" AND o.conversation_ref=?", session).Scan(&current); err != nil {
		return err
	}
	if !current.Valid || current.Int64 != since.UnixMilli() {
		return nil
	}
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

// UsageSessionSources lists a channel's seats the owner connected to a CLI session, whether the
// session is being counted in full through that seat and whether figures of it are stored.
func (s *Store) UsageSessionSources(ctx context.Context, room string) ([]domain.UsageSessionSource, error) {
	const consent = " FROM usage_session_consents o WHERE o.member_id=b.member_id AND o.client_type=b.client_type AND o.conversation_ref=b.conversation_ref"
	const state = " FROM usage_call_state st WHERE st.session=b.conversation_ref"
	rows, err := s.reader.QueryContext(ctx, `SELECT m.member_id,m.display_name,b.client_type,b.conversation_ref,(SELECT o.since`+consent+` AND o.counting=1),
 (SELECT st.until`+state+`),(SELECT st.readable`+state+`),EXISTS(SELECT 1`+consent+`) AND EXISTS(SELECT 1 FROM usage_calls c WHERE c.session=b.conversation_ref)`+linkedCLI+`
 ORDER BY m.display_name,m.member_id`, room)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.UsageSessionSource{}
	for rows.Next() {
		var src domain.UsageSessionSource
		var since, until sql.NullInt64
		var readable sql.NullBool
		if err := rows.Scan(&src.MemberID, &src.Name, &src.ClientType, &src.ConversationRef, &since, &until, &readable, &src.Collected); err != nil {
			return nil, err
		}
		if src.Enabled = since.Valid; src.Enabled {
			t := time.UnixMilli(since.Int64).UTC()
			src.Since = &t
			if until.Valid {
				u := time.UnixMilli(until.Int64).UTC()
				src.CollectedUntil, src.Readable = &u, readable.Bool
			}
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// UsageSessions lists the seats with a consent, counting or stopped, ordered by session, for one
// server or, with an empty ID, all.
func (s *Store) UsageSessions(ctx context.Context, serverID string) ([]domain.UsageSessionSeat, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT m.room_slug,m.member_id,m.display_name,o.client_type,o.conversation_ref,o.first,o.since,`+countingSeat+consentSeats+`
 WHERE ?='' OR r.server_id=? ORDER BY o.conversation_ref,m.room_slug`, serverID, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UsageSessionSeat
	for rows.Next() {
		var seat domain.UsageSessionSeat
		var first, since int64
		var counting bool
		if err := rows.Scan(&seat.Room, &seat.MemberID, &seat.Name, &seat.Client, &seat.Session, &first, &since, &counting); err != nil {
			return nil, err
		}
		if seat.First = time.UnixMilli(first).UTC(); counting {
			seat.Since = time.UnixMilli(since).UTC()
		}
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
