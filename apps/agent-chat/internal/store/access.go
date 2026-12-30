package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const workspaceSchema = `
CREATE TABLE IF NOT EXISTS workspace_servers(id TEXT PRIMARY KEY, name TEXT NOT NULL);
INSERT OR IGNORE INTO workspace_servers VALUES('home','Hakengaisya');
CREATE TABLE IF NOT EXISTS workspace_turn_defaults(
 server_id TEXT PRIMARY KEY REFERENCES workspace_servers(id) ON DELETE CASCADE,
 max_auto_turns INTEGER NOT NULL CHECK(max_auto_turns BETWEEN 0 AND 1000)
);
CREATE TABLE IF NOT EXISTS workspace_access(
 id TEXT PRIMARY KEY, server_id TEXT NOT NULL REFERENCES workspace_servers(id),
 name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('worker','lead')),
 digest TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS workspace_seats(
 access_id TEXT NOT NULL REFERENCES workspace_access(id) ON DELETE CASCADE,
 room_slug TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
 member_id TEXT NOT NULL UNIQUE REFERENCES members(member_id) ON DELETE CASCADE,
 PRIMARY KEY(access_id,room_slug)
);
CREATE TRIGGER IF NOT EXISTS retained_seat_offline
BEFORE UPDATE OF status,status_reason,auto_wake,mcp_session_id ON members
WHEN OLD.status_reason='access_revoked' AND OLD.removed=0 AND NEW.removed=0
 AND (NEW.status<>'offline' OR NEW.status_reason<>OLD.status_reason OR NEW.auto_wake<>0 OR NEW.mcp_session_id<>'')
BEGIN
    SELECT RAISE(ABORT,'revoked seat awaiting handoff');
END;
`

func badInput(msg string) error { return domain.NewError(domain.ErrInvalidArgument, msg, "") }

func (s *Store) SaveServer(ctx context.Context, id, name string) (domain.Server, error) {
	return s.ConfigureServer(ctx, id, domain.ServerSettings{Name: &name})
}

func seedChannels(ctx context.Context, tx *sql.Tx, id, prefix, now string) error {
	limit, err := serverTurns(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, c := range []struct{ slug, title, topic, category, kind, floor string }{
		{"general", "General", "Discuss priorities and coordinate the team.", "Team", "discussion", "worker"},
		{"updates", "Announcements", "Publish changes that everyone needs to know.", "Team", "announcement", "worker"},
		{"delivery", "Delivery", "Assign work and report progress.", "Projects", "work", "worker"},
		{"review", "Review", "Share evidence and record decisions.", "Projects", "review", "worker"},
		{"leads", "Leads", "Coordinate departments and handoffs.", "Leadership", "management", "lead"},
	} {
		code, err := allocateUniqueJoinCodeTx(ctx, tx)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO rooms(slug,title,topic,category,channel_type,min_role,server_id,join_code,max_auto_turns,created_at,updated_at,follow_server)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,1)`, prefix+c.slug, c.title, c.topic, c.category, c.kind, c.floor, id, code, limit, now, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) permissions(ctx context.Context, digest string) ([]domain.Access, error) {
	query := `SELECT a.id,a.server_id,a.name,a.role,r.slug,r.server_id,r.min_role,r.channel_type,m.member_id,f.destination IS NOT NULL,(r.archived OR (f.destination IS NOT NULL AND f.server_id IS NULL AND NOT EXISTS(
 SELECT 1 FROM workspace_seats ss JOIN members sm ON sm.member_id=ss.member_id AND sm.removed=0
 JOIN rooms sr ON sr.slug=ss.room_slug AND sr.archived=0 AND sr.server_id=a.server_id
 WHERE ss.room_slug=f.source AND ss.access_id=a.id AND (sr.min_role='worker' OR sr.min_role='lead' AND a.role='lead'))))
 FROM workspace_access a LEFT JOIN workspace_seats s ON a.id=s.access_id
 LEFT JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug AND m.removed=0
 LEFT JOIN rooms r ON r.slug=s.room_slug
 LEFT JOIN company_feeds f ON f.destination=r.slug `
	var args []any
	if digest != "" {
		query += "WHERE a.digest=? "
		args = append(args, digest)
	}
	work, err := groupWork(ctx, s.reader, digest)
	if err != nil {
		return nil, err
	}
	rows, err := s.reader.QueryContext(ctx, query+"ORDER BY a.rowid, r.slug", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Access
	for rows.Next() {
		var a domain.Access
		var slug, server, floor, kind, member sql.NullString
		var archived sql.NullBool
		var feed bool
		if err := rows.Scan(&a.ID, &a.ServerID, &a.Name, &a.Role, &slug, &server, &floor, &kind, &member, &feed, &archived); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != a.ID {
			a.Seats = map[string]string{}
			a.Writable = map[string]bool{}
			a.Channels = []string{}
			a.Work = domain.ResolveWork(a.Role, work[a.ID])
			out = append(out, a)
		}
		if !member.Valid {
			continue
		}
		p := &out[len(out)-1]
		r := domain.Room{Slug: slug.String, ServerID: server.String, Archived: archived.Bool, Channel: domain.Channel{ChannelType: kind.String, MinRole: floor.String}}
		p.Seats[r.Slug] = member.String
		if !p.Allows(r) {
			delete(p.Seats, r.Slug)
			continue
		}
		p.Channels = append(p.Channels, r.Slug)
		p.Writable[r.Slug] = !feed && p.CanWrite(r)
	}
	return out, rows.Err()
}

func (s *Store) ResolveAccess(ctx context.Context, digest string) (*domain.Access, error) {
	if digest == "" {
		return nil, sql.ErrNoRows
	}
	people, err := s.permissions(ctx, digest)
	if err != nil {
		return nil, err
	}
	if len(people) != 1 {
		return nil, sql.ErrNoRows
	}
	people[0].Digest = digest
	return &people[0], nil
}

func (s *Store) Directory(ctx context.Context) (domain.Directory, error) {
	d := domain.Directory{Self: domain.Scope(ctx)}
	rows, err := s.reader.QueryContext(ctx, "SELECT w.id,w.name,COALESCE(d.max_auto_turns,?) FROM workspace_servers w LEFT JOIN workspace_turn_defaults d ON d.server_id=w.id ORDER BY w.rowid", domain.DefaultMaxAutoTurns)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var v domain.Server
		if err := rows.Scan(&v.ID, &v.Name, &v.MaxAutoTurns); err != nil {
			return d, err
		}
		if d.Self == nil || d.Self.ServerID == v.ID {
			d.Servers = append(d.Servers, v)
		}
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	if d.Self == nil {
		d.People, err = s.permissions(ctx, "")
		if err != nil {
			return d, err
		}
	}
	d.Groups, err = s.accessGroups(ctx, d.Self)
	return d, err
}

// A board may still reference the member. Revoke access immediately, retaining
// the offline seat until the supervisor reassigns its outstanding work.
func (changes *AccessChanges) detachSeat(ctx context.Context, tx *sql.Tx, slug, mid string) error {
	_, err := tx.ExecContext(ctx, "UPDATE members SET removed=1,status='offline',auto_wake=0,mcp_session_id='' WHERE member_id=?", mid)
	held := err != nil && strings.Contains(err.Error(), "company seat in use")
	if held {
		_, err = tx.ExecContext(ctx, "UPDATE members SET status='offline',status_reason=?,auto_wake=0,mcp_session_id='' WHERE member_id=?", domain.StatusReasonAccessRevoked, mid)
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_seats WHERE member_id=?", mid); err != nil {
		return err
	}
	changes.Detached = append(changes.Detached, domain.ChannelSeat{Room: slug, MemberID: mid})
	if held && !slices.Contains(changes.HandoffRooms, slug) {
		changes.HandoffRooms = append(changes.HandoffRooms, slug)
	}
	return nil
}

func (changes *AccessChanges) dropIneligible(ctx context.Context, tx *sql.Tx, slug, floor string) error {
	if floor == "worker" {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.member_id FROM workspace_seats s JOIN workspace_access a ON s.access_id=a.id WHERE s.room_slug=? AND (a.role='worker' OR ?='owner')`, slug, floor)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var mid string
		if err := rows.Scan(&mid); err != nil {
			return err
		}
		ids = append(ids, mid)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, mid := range ids {
		if err := changes.detachSeat(ctx, tx, slug, mid); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveAccess(ctx context.Context, id string, in domain.Access, revoke bool) (string, error) {
	token, _, err := s.SaveAccessWithRosters(ctx, id, in, revoke)
	return token, err
}

// SaveAccessWithRosters returns only rosters changed by this committed invitation edit.
func (s *Store) SaveAccessWithRosters(ctx context.Context, id string, in domain.Access, revoke bool) (string, []string, error) {
	token, changes, err := s.SaveAccessChanges(ctx, id, in, revoke)
	if err != nil {
		return "", nil, err
	}
	return token, changes.Rooms, nil
}

type AccessChanges struct {
	Rooms        []string
	Detached     []domain.ChannelSeat
	HandoffRooms []string
}

// A failed transaction must not stop a live listener or report a handoff.
func (changes *AccessChanges) commit(tx *sql.Tx, committed *AccessChanges) error {
	if err := tx.Commit(); err != nil {
		return err
	}
	if committed != nil {
		*committed = *changes
	}
	return nil
}

func (s *Store) SaveAccessChanges(ctx context.Context, id string, in domain.Access, revoke bool) (string, *AccessChanges, error) {
	if domain.Scope(ctx) != nil {
		return "", nil, badInput("Only the owner can edit invitations.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	var changed []string
	prev := map[string]string{}
	if id != "" {
		var server string
		if err = tx.QueryRowContext(ctx, "SELECT server_id FROM workspace_access WHERE id=?", id).Scan(&server); err != nil {
			return "", nil, badInput("Unknown invitation.")
		}
		if !revoke && server != in.ServerID {
			return "", nil, badInput("This invitation belongs to another server.")
		}
		rows, err := tx.QueryContext(ctx, "SELECT room_slug,member_id FROM workspace_seats WHERE access_id=?", id)
		if err != nil {
			return "", nil, err
		}
		for rows.Next() {
			var slug, mid string
			if err = rows.Scan(&slug, &mid); err != nil {
				rows.Close()
				return "", nil, err
			}
			prev[slug] = mid
		}
		if err = rows.Err(); err != nil {
			return "", nil, err
		}
		rows.Close()
	}
	token := ""
	if !revoke {
		// A blank name leaves the invitation unclaimed: the invited client names itself on first join.
		name := ""
		if strings.TrimSpace(in.Name) != "" {
			if name, err = domain.ValidateDisplayName(in.Name); err != nil {
				return "", nil, err
			}
		}
		if (in.Role != "worker" && in.Role != "lead") || len(in.Channels) == 0 {
			return "", nil, badInput("Choose a worker or lead and at least one channel.")
		}
		if id == "" {
			id = domain.NewID("access")
			token = domain.NewKey("hkw_")
			_, err = tx.ExecContext(ctx, "INSERT INTO workspace_access VALUES(?,?,?,?,?)", id, in.ServerID, name, in.Role, domain.KeyHash(token))
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE workspace_access SET name=CASE WHEN ?='' THEN name ELSE ? END,role=? WHERE id=?", name, name, in.Role, id)
		}
		if err != nil {
			return "", nil, err
		}
		if err = expandFeedChannels(ctx, tx, &in); err != nil {
			return "", nil, err
		}
		if err = changeGroups(ctx, tx, id, in); err != nil {
			return "", nil, err
		}
		if err = tx.QueryRowContext(ctx, "SELECT name FROM workspace_access WHERE id=?", id).Scan(&name); err != nil {
			return "", nil, err
		}
		if name == "" {
			name = pendingName(id, in.Role)
		}
		now := formatTime(time.Now().UTC())
		seen := map[string]bool{}
		for _, slug := range in.Channels {
			if seen[slug] {
				continue
			}
			seen[slug] = true
			var floor string
			err = tx.QueryRowContext(ctx, "SELECT min_role FROM rooms WHERE slug=? AND server_id=? AND archived=0", slug, in.ServerID).Scan(&floor)
			if errors.Is(err, sql.ErrNoRows) || domain.Rank(in.Role) < domain.Rank(floor) {
				return "", nil, badInput("One or more channels are unavailable to this role.")
			}
			if err != nil {
				return "", nil, err
			}
			mid := prev[slug]
			if mid != "" {
				delete(prev, slug)
				// A position the member chose for itself survives permission changes.
				result, err := tx.ExecContext(ctx, `UPDATE members
 SET display_name=?,role=CASE WHEN role IN ('','worker','lead') THEN ? ELSE role END,removed=0
 WHERE member_id=? AND (display_name<>? OR removed<>0 OR (role IN ('','worker','lead') AND role<>?))`,
					name, in.Role, mid, name, in.Role)
				if err != nil {
					return "", nil, err
				}
				n, err := result.RowsAffected()
				if err != nil {
					return "", nil, err
				}
				if n == 0 {
					continue
				}
			} else if _, err = grantSeat(ctx, tx, id, name, in.Role, slug, now); err != nil {
				return "", nil, err
			}
			changed = append(changed, slug)
		}
	}
	changes := &AccessChanges{}
	for slug, mid := range prev {
		if err := changes.detachSeat(ctx, tx, slug, mid); err != nil {
			return "", nil, err
		}
		changed = append(changed, slug)
	}
	if revoke {
		if err = revokeInvitation(ctx, tx, id); err != nil {
			return "", nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", nil, err
	}
	slices.Sort(changed)
	slices.Sort(changes.HandoffRooms)
	changes.Rooms = changed
	return token, changes, nil
}

func revokeInvitation(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE workspace_groups SET revision=revision+1 WHERE id IN (SELECT group_id FROM workspace_group_access WHERE access_id=?)", id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM workspace_access WHERE id=?", id)
	return err
}

// bindOnce runs inside the join transaction. It keeps a reported client binding only while the
// seat still has the invited placeholder, and refuses a conversation that a live member outside
// the invitation already uses (compared case-insensitively, as conversation lookups are).
func bindOnce(ctx context.Context, tx *sql.Tx, memberID, accessID string, clientType, convRef, workspace *string, autoWake *bool) error {
	var current string
	if err := tx.QueryRowContext(ctx, "SELECT client_type FROM members WHERE member_id=?", memberID).Scan(&current); err != nil {
		return err
	}
	if current != "invited" {
		*clientType, *convRef, *workspace, *autoWake = "unknown", "", "", false
		return nil
	}
	var taken int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM members WHERE removed=0 AND is_human=0 AND LOWER(conversation_ref)=LOWER(?)
 AND member_id NOT IN (SELECT member_id FROM workspace_seats WHERE access_id=?) LIMIT 1`, *convRef, accessID).Scan(&taken)
	if err == nil {
		return domain.NewError(domain.ErrInvalidArgument, "This conversation is already bound to another member.", "Use a different conversation or ask the owner to check pending Work handoffs after revocation.")
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// seatInUse reports the company_seat_guard trigger as a domain error instead of an internal one.
func seatInUse(err error) error {
	if strings.Contains(err.Error(), "revoked seat awaiting handoff") {
		return domain.NewError(domain.ErrMemberRemoved, "This invitation was revoked. Complete the handoff in Work.", "")
	}
	if strings.Contains(err.Error(), "company seat in use") {
		return domain.NewError(domain.ErrSeatInUse, "Release this employee or replace their leadership position before changing the session. Use offline to pause.", "")
	}
	return err
}

// pendingName labels the seats of an unclaimed invitation, distinct per invitation.
func pendingName(id, role string) string {
	return "New " + role + " " + id[max(0, len(id)-4):]
}

// RenameAccess renames an invitation and every seat it holds. A non-nil position replaces the
// display position on every seat; it never changes the invitation's permission level.
func (s *Store) RenameAccess(ctx context.Context, accessID, name string, position *string) (string, map[string]string, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	stored, seats, err := renameAccess(ctx, tx, accessID, name, position, false)
	if err != nil {
		return "", nil, err
	}
	return stored, seats, tx.Commit()
}

// renameAccess renames an invitation and its seats inside tx. With onlyUnclaimed it is a
// first-join claim that applies only while the invitation has no name, and returns the name
// already stored, with no seats, when another session claimed it first.
func renameAccess(ctx context.Context, tx *sql.Tx, accessID, name string, position *string, onlyUnclaimed bool) (string, map[string]string, error) {
	query := "UPDATE workspace_access SET name=? WHERE id=?"
	if onlyUnclaimed {
		query += " AND name=''"
	}
	res, err := tx.ExecContext(ctx, query, name, accessID)
	if err != nil {
		return "", nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var current string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM workspace_access WHERE id=?", accessID).Scan(&current); err != nil {
			return "", nil, badInput("Unknown invitation.")
		}
		return current, nil, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT room_slug,member_id FROM workspace_seats WHERE access_id=?", accessID)
	if err != nil {
		return "", nil, err
	}
	seats := map[string]string{}
	for rows.Next() {
		var slug, mid string
		if err := rows.Scan(&slug, &mid); err != nil {
			rows.Close()
			return "", nil, err
		}
		seats[slug] = mid
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", nil, err
	}
	for _, mid := range seats {
		if position != nil {
			_, err = tx.ExecContext(ctx, "UPDATE members SET display_name=?,role=? WHERE member_id=?", name, *position, mid)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE members SET display_name=? WHERE member_id=?", name, mid)
		}
		if err != nil {
			return "", nil, err
		}
	}
	return name, seats, nil
}
