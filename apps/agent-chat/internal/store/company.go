package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A feed row with server_id is one of the pair that server shares and has no source. A row
// without it belongs to its source channel, or to none once that channel is deleted.
const companySchema = `
CREATE TABLE IF NOT EXISTS company_feeds (
    destination TEXT PRIMARY KEY REFERENCES rooms(slug) ON DELETE CASCADE,
    source TEXT REFERENCES rooms(slug) ON DELETE SET NULL,
    purpose TEXT NOT NULL CHECK (purpose IN ('progress','review')),
    server_id TEXT,
    UNIQUE(source,purpose)
);
CREATE TABLE IF NOT EXISTS company_rooms (
    room_slug TEXT PRIMARY KEY REFERENCES rooms(slug) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    board TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS company_events (
    room_slug TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    seq INTEGER NOT NULL,
    actor TEXT NOT NULL,
    action TEXT NOT NULL,
    PRIMARY KEY(room_slug,revision)
);
CREATE INDEX IF NOT EXISTS company_follow_up ON company_events(room_slug,actor,json_extract(action,'$.request_id'))
 WHERE json_extract(action,'$.op')='follow_up';
CREATE INDEX IF NOT EXISTS company_follow_up_message ON company_events(room_slug,seq)
 WHERE json_extract(action,'$.op')='follow_up';
CREATE INDEX IF NOT EXISTS message_direct_reply ON messages(room_slug,reply_to_seq,member_id,seq)
 WHERE reply_to_seq IS NOT NULL;
CREATE TRIGGER IF NOT EXISTS company_seat_guard
BEFORE UPDATE OF removed, client_type, workspace, conversation_ref ON members
WHEN NEW.removed <> OLD.removed OR NEW.client_type <> OLD.client_type OR
    NEW.workspace <> OLD.workspace OR NEW.conversation_ref <> OLD.conversation_ref
BEGIN
    SELECT RAISE(ABORT, 'company seat in use') WHERE EXISTS (
        SELECT 1 FROM company_rooms r
        WHERE r.room_slug = OLD.room_slug AND (
            json_extract(r.board,'$.director') = OLD.member_id OR EXISTS (
                SELECT 1 FROM json_each(r.board,'$.departments') d
                WHERE json_extract(d.value,'$.lead') = OLD.member_id OR
                    OLD.member_id IN (SELECT value FROM json_each(d.value,'$.staff'))
            )
        )
    );
END;
`

func migrateSharedFeeds(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "company_feeds")
	if err != nil {
		return err
	}
	if !cols["server_id"] {
		if _, err = db.ExecContext(ctx, "ALTER TABLE company_feeds ADD COLUMN server_id TEXT"); err != nil {
			return err
		}
	}
	_, err = db.ExecContext(ctx, "CREATE UNIQUE INDEX IF NOT EXISTS company_shared_feeds ON company_feeds(server_id,purpose) WHERE server_id IS NOT NULL")
	return err
}

// companySeatAccess is the authority invitations give the seats of one room.
type companySeatAccess struct {
	leads, invited []string
	work           map[string][]string // resolved work roles per invitation seat (D50)
}

// Invitations grant authority independently of user-editable job titles and of the client a
// member bound to its seat, so the policy receives every invitation seat, the Lead ones and the
// work roles each holds.
func companySeats(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, slug string) (companySeatAccess, error) {
	seats := companySeatAccess{leads: []string{}, invited: []string{}, work: map[string][]string{}}
	sets, err := groupWork(ctx, db, "")
	if err != nil {
		return seats, err
	}
	rows, err := db.QueryContext(ctx, `SELECT s.member_id,a.role,a.id FROM workspace_seats s
        JOIN workspace_access a ON a.id=s.access_id
        JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
        WHERE s.room_slug=? ORDER BY s.member_id`, slug)
	if err != nil {
		return seats, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, role, access string
		if err := rows.Scan(&id, &role, &access); err != nil {
			return seats, err
		}
		seats.invited = append(seats.invited, id)
		if role == "lead" {
			seats.leads = append(seats.leads, id)
		}
		seats.work[id] = domain.ResolveWork(role, sets[access])
	}
	return seats, rows.Err()
}

func (s *Store) Company(ctx context.Context, slug string) (domain.CompanyView, error) {
	seats, err := companySeats(ctx, s.reader, slug)
	if err != nil {
		return domain.CompanyView{}, err
	}
	view := domain.CompanyView{LeadSeats: seats.leads, InvitedSeats: seats.invited, WorkRoles: seats.work}
	if view.ReviewSeats, err = s.reviewSeats(ctx, slug, seats); err != nil {
		return view, err
	}
	var raw string
	err = s.reader.QueryRowContext(ctx, "SELECT revision,board FROM company_rooms WHERE room_slug=?", slug).Scan(&view.Revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	view.Board = json.RawMessage(raw)
	return view, nil
}

// reviewSeats lists the room's members who may review: the owner, seats outside an invitation
// and invitation seats holding the review role (D50, read by D52's review policy).
func (s *Store) reviewSeats(ctx context.Context, slug string, seats companySeatAccess) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT member_id, is_human FROM members WHERE room_slug = ? AND removed = 0 AND status_reason<>? ORDER BY member_id`, slug, domain.StatusReasonAccessRevoked)
	if err != nil {
		return nil, fmt.Errorf("load review seats: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		var human bool
		if err := rows.Scan(&id, &human); err != nil {
			return nil, err
		}
		if work, invited := seats.work[id]; human || !invited || slices.Contains(work, domain.WorkReview) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

func (s *Store) CompanyEventSeq(ctx context.Context, slug string, revision int64) (int64, error) {
	var seq int64
	err := s.reader.QueryRowContext(ctx, "SELECT seq FROM company_events WHERE room_slug=? AND revision=?", slug, revision).Scan(&seq)
	return seq, err
}

// A shared invitation can hold different seat IDs in several project rooms.
const staffReservations = `SELECT DISTINCT selected.member_id FROM workspace_seats selected
 JOIN workspace_seats sibling ON sibling.access_id=selected.access_id AND sibling.room_slug<>selected.room_slug
 JOIN company_rooms project ON project.room_slug=sibling.room_slug
 JOIN json_each(project.board,'$.jobs') other
 WHERE selected.room_slug=?
 AND json_extract(other.value,'$.state') IN ('assigned','working','stopping')
 AND (json_extract(other.value,'$.worker')=sibling.member_id
 OR json_extract(other.value,'$.replacement.worker')=sibling.member_id)`

// ReservedStaff returns only seat IDs of the current channel.
func (s *Store) ReservedStaff(ctx context.Context, slug string) (map[string]bool, error) {
	rows, err := s.reader.QueryContext(ctx, staffReservations, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func checkStaffReservation(ctx context.Context, tx *sql.Tx, slug string, c *domain.CompanyCommit) error {
	job, err := lookupJob(c.Board, c.ID)
	if err != nil || job.Worker == "" || job.State != "assigned" {
		return companyConflict()
	}
	var reserved bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS("+staffReservations+" AND selected.member_id=?)", slug, job.Worker).Scan(&reserved)
	if err != nil {
		return err
	}
	if reserved {
		return badInput("This employee has another assignment. Choose an available employee.")
	}
	return nil
}

func companyConflict() error {
	return domain.NewError(domain.ErrRoomMismatch, "The board, membership or session changed. Refresh the room before acting.", "")
}

func commitCompany(ctx context.Context, tx *sql.Tx, slug string, actor domain.Member, members []domain.Member, c *domain.CompanyCommit, seq int64) error {
	var revision int64
	var archived, held bool
	if err := tx.QueryRowContext(ctx, `SELECT archived,paused OR (max_auto_turns>0 AND auto_turns_used>=max_auto_turns),
	    COALESCE((SELECT revision FROM company_rooms WHERE room_slug=?),0) FROM rooms WHERE slug=?`, slug, slug).Scan(&archived, &held, &revision); err != nil {
		return err
	}
	if held && c.RequireActiveChannel {
		return badInput("The channel is on hold. Refresh Work topology before continuing.")
	}
	if held && c.IsFollowUp() {
		return badInput("Resume the channel before following up.")
	}
	seats, err := companySeats(ctx, tx, slug)
	if err != nil {
		return err
	}
	if !slices.Equal(seats.leads, c.LeadSeats) || !slices.Equal(seats.invited, c.InvitedSeats) ||
		!maps.EqualFunc(seats.work, c.WorkRoles, slices.Equal) {
		return companyConflict()
	}
	if c.Runner {
		// The Hub's check runner has no MCP session; only its system member may author the commit.
		if actor.ClientType != "system" || domain.Scope(ctx) != nil {
			return companyConflict()
		}
	} else if c.MemberBoard {
		a := domain.Scope(ctx)
		if a == nil || a.Seats[slug] != actor.MemberID || actor.IsHuman {
			return companyConflict()
		}
	} else if !actor.IsHuman && (c.Session == "" || actor.MCPSessionID != c.Session) {
		return companyConflict()
	}
	if archived || c.Revision != revision+1 || (!actor.IsHuman && !c.Runner && actor.Status == domain.StatusOffline) {
		return companyConflict()
	}
	// A newly available seat can restore priority to an older queued assignment.
	if c.Source != nil && c.Source.Prepared != nil && len(members) != len(c.Roster) {
		return companyConflict()
	}
	for _, expected := range c.Roster {
		found := false
		for _, m := range members {
			if m.MemberID != expected.MemberID {
				continue
			}
			if m.IsHuman != expected.IsHuman || m.ConversationRef != expected.ConversationRef || m.Workspace != expected.Workspace || m.ClientType != expected.ClientType || m.Muted != expected.Muted || (m.Status == domain.StatusOffline) != (expected.Status == domain.StatusOffline) {
				return companyConflict()
			}
			found = true
			break
		}
		if !found {
			return companyConflict()
		}
	}
	if c.StaffAssignment {
		if err := checkStaffReservation(ctx, tx, slug, c); err != nil {
			return err
		}
	}
	if err := checkMessageSource(ctx, tx, slug, c.MessageSource); err != nil {
		return err
	}
	if err := syncDeliveryCommit(ctx, tx, slug, actor.MemberID, c, seq); err != nil {
		return err
	}
	if err := syncVerdictCommit(ctx, tx, slug, actor, c, seq); err != nil {
		return err
	}
	if err := recordUsage(ctx, tx, slug, c); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board) VALUES (?,?,?)
      ON CONFLICT(room_slug) DO UPDATE SET revision=excluded.revision,board=excluded.board`, slug, c.Revision, string(c.Board)); err != nil {
		return err
	}
	// The existing seat guard checks the new board, including every remaining position.
	for _, m := range members {
		if m.IsHuman || m.StatusReason != domain.StatusReasonAccessRevoked {
			continue
		}
		result, err := tx.ExecContext(ctx, `UPDATE members SET removed=1
			WHERE room_slug=? AND member_id=? AND removed=0 AND status='offline' AND status_reason=?
			AND NOT EXISTS(SELECT 1 FROM workspace_seats s WHERE s.member_id=members.member_id)
			AND NOT EXISTS(SELECT 1 FROM local_agents l WHERE l.member_id=members.member_id)`, slug, m.MemberID, domain.StatusReasonAccessRevoked)
		if err != nil {
			if de, ok := domain.AsError(seatInUse(err)); ok && de.Code == domain.ErrSeatInUse {
				continue
			}
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 1 {
			c.ReleasedSeats = append(c.ReleasedSeats, m.MemberID)
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO company_events(room_slug,revision,seq,actor,action,task) VALUES (?,?,?,?,?,?)", slug, c.Revision, seq, actor.MemberID, string(c.Action), eventTask(c.ID))
	if err != nil {
		return err
	}
	if err := recordMilestone(ctx, tx, slug, actor, c, seq); err != nil {
		return err
	}
	return updateTaskLinks(ctx, tx, slug, c)
}
