package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const companySchema = `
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

// Invitations grant authority independently of user-editable job titles.
func companyLeads(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, slug string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT s.member_id FROM workspace_seats s
        JOIN workspace_access a ON a.id=s.access_id
        JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
        WHERE s.room_slug=? AND a.role='lead' ORDER BY s.member_id`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) Company(ctx context.Context, slug string) (domain.CompanyView, error) {
	leads, err := companyLeads(ctx, s.reader, slug)
	if err != nil {
		return domain.CompanyView{}, err
	}
	view := domain.CompanyView{LeadSeats: leads}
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

func (s *Store) CompanyEventSeq(ctx context.Context, slug string, revision int64) (int64, error) {
	var seq int64
	err := s.reader.QueryRowContext(ctx, "SELECT seq FROM company_events WHERE room_slug=? AND revision=?", slug, revision).Scan(&seq)
	return seq, err
}

func companyConflict() error {
	return domain.NewError(domain.ErrRoomMismatch, "The board, membership or session changed. Refresh the room before acting.", "")
}

func commitCompany(ctx context.Context, tx *sql.Tx, slug string, actor domain.Member, members []domain.Member, c *domain.CompanyCommit, seq int64) error {
	var revision int64
	var archived bool
	if err := tx.QueryRowContext(ctx, "SELECT archived,COALESCE((SELECT revision FROM company_rooms WHERE room_slug=?),0) FROM rooms WHERE slug=?", slug, slug).Scan(&archived, &revision); err != nil {
		return err
	}
	leads, err := companyLeads(ctx, tx, slug)
	if err != nil {
		return err
	}
	if !slices.Equal(leads, c.LeadSeats) {
		return companyConflict()
	}
	if c.MemberBoard {
		a := domain.Scope(ctx)
		if a == nil || a.Seats[slug] != actor.MemberID || actor.IsHuman {
			return companyConflict()
		}
	} else if !actor.IsHuman && (c.Session == "" || actor.MCPSessionID != c.Session) {
		return companyConflict()
	}
	if archived || c.Revision != revision+1 || (!actor.IsHuman && actor.Status == domain.StatusOffline) {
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
	if _, err := tx.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board) VALUES (?,?,?)
      ON CONFLICT(room_slug) DO UPDATE SET revision=excluded.revision,board=excluded.board`, slug, c.Revision, string(c.Board)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO company_events(room_slug,revision,seq,actor,action) VALUES (?,?,?,?,?)", slug, c.Revision, seq, actor.MemberID, string(c.Action))
	return err
}
