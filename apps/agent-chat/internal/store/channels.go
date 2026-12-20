package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const maxChannelMembers = 64

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// channelSlug derives a new channel's slug from its title: the server prefix the seeded
// channels use, the title in slug form and a random suffix, so equal titles never collide.
func channelSlug(serverID, title string) string {
	base := strings.Trim(slugJunk.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(base) > 30 {
		base = strings.TrimRight(base[:30], "-")
	}
	if base == "" {
		base = "channel"
	}
	prefix := ""
	if serverID != "home" {
		prefix = serverID + "-"
	}
	return prefix + base + "-" + domain.NewID("c")[2:6]
}

// Resolve implicit bindings at the write boundary. A feed, an archived room or a
// conflicting client must never decide which session a newly granted channel resumes.
func invitationBinding(ctx context.Context, tx *sql.Tx, accessID, slug string) (domain.Member, error) {
	var count int
	var client, ref, workspace sql.NullString
	var wake sql.NullBool
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*),MIN(client_type),MIN(conversation_ref),MIN(workspace),MIN(wake)
    FROM (
        SELECT m.client_type,MIN(m.conversation_ref) conversation_ref,m.workspace,MIN(m.auto_wake) wake
        FROM workspace_seats s JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug
        JOIN workspace_access a ON a.id=s.access_id
        JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id AND r.archived=0
        WHERE s.access_id=? AND m.removed=0 AND m.is_human=0
          AND (r.min_role='worker' OR r.min_role='lead' AND a.role='lead')
          AND NOT EXISTS (SELECT 1 FROM company_feeds f WHERE f.destination IN (s.room_slug,?))
          AND m.client_type NOT IN ('invited','','unknown','web','human','codex-worker','claude-worker','omp-worker','antigravity-worker')
          AND trim(m.conversation_ref)<>'' AND lower(m.conversation_ref) NOT GLOB 'access_*' AND m.conversation_ref NOT LIKE '-%'
          AND NOT (m.status='offline' AND m.status_reason IN (?,?))
        GROUP BY m.client_type,lower(m.conversation_ref),m.workspace
    )`, accessID, slug, domain.StatusReasonExplicitOffline, domain.StatusReasonLeftRoom).Scan(&count, &client, &ref, &workspace, &wake)
	if err != nil || count != 1 {
		return domain.Member{}, err
	}
	return domain.Member{ClientType: client.String, ConversationRef: ref.String, Workspace: workspace.String, AutoWake: wake.Bool}, nil
}

// A sleeping invitation needs its wake binding before the first mention.
func grantSeat(ctx context.Context, tx *sql.Tx, accessID, name, role, slug, now string) (string, error) {
	m, err := invitationBinding(ctx, tx, accessID, slug)
	if err != nil {
		return "", err
	}
	kind, conversation, ws, status := "invited", accessID, "", "offline"
	if m.AutoWake {
		kind, conversation, ws, status = m.ClientType, m.ConversationRef, m.Workspace, "idle"
	}
	mid := domain.NewID("mem")
	_, err = tx.ExecContext(ctx, `INSERT INTO members(member_id,room_slug,agent_id,display_name,role,client_type,conversation_ref,workspace,auto_wake,status,joined_at,last_seen_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, mid, slug, accessID, name, role, kind, conversation, ws, m.AutoWake, status, now, now)
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO workspace_seats VALUES(?,?,?)", accessID, slug, mid)
	}
	return mid, err
}

// EnsureChannelTx creates the channel a server keeps under in.Key, or reuses it, and seats
// in.Creator and the invitations behind in.Members. It runs inside the caller's write
// transaction and checks no caller permission beyond in.Creator and in.Within. It returns the
// channel's slug, whether it was created, and in.Creator's seat.
func EnsureChannelTx(ctx context.Context, tx *sql.Tx, in domain.EnsureChannelInput) (slug string, created bool, seat string, err error) {
	key := strings.TrimSpace(in.Key)
	if in.Creator != "" {
		var lead bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_access WHERE id=? AND server_id=? AND role='lead')", in.Creator, in.ServerID).Scan(&lead); err != nil {
			return "", false, "", err
		}
		if !lead {
			return "", false, "", domain.NewError(domain.ErrPermissionDenied, "Lead access has changed.", "")
		}
	}
	if key == "" || utf8.RuneCountInString(key) > 200 {
		return "", false, "", badInput("Give the channel a key of 1 to 200 characters.")
	}
	if len(in.Members) > maxChannelMembers {
		return "", false, "", badInput(fmt.Sprintf("Seat at most %d members at once.", maxChannelMembers))
	}
	var (
		floor    string
		archived bool
	)
	err = tx.QueryRowContext(ctx, "SELECT slug,min_role,archived FROM rooms WHERE server_id=? AND channel_key=?", in.ServerID, key).Scan(&slug, &floor, &archived)
	switch {
	case err == nil:
		if archived {
			return "", false, "", badInput("The channel for this key is archived. Ask the owner to restore it.")
		}
		if in.Creator != "" {
			// Reusing a channel by key never seats an outsider: only its members may add others.
			if seat, err = liveSeat(ctx, tx, in.Creator, slug); err != nil {
				return "", false, "", err
			}
			if seat == "" {
				return "", false, "", badInput("A channel with this key exists and you are not in it. Ask its members or the owner.")
			}
		}
	case errors.Is(err, sql.ErrNoRows):
		if slug, err = createKeyedChannel(ctx, tx, key, &in); err != nil {
			return "", false, "", err
		}
		floor, created = in.MinRole, true
	default:
		return "", false, "", err
	}

	now := formatTime(time.Now().UTC())
	if in.Creator != "" && seat == "" {
		if seat, err = seatInvitation(ctx, tx, in.Creator, slug, floor, now); err != nil {
			return "", false, "", err
		}
	}
	for _, mid := range in.Members {
		access, err := memberInvitation(ctx, tx, mid, in.ServerID, in.Creator, in.Within)
		if err != nil {
			return "", false, "", err
		}
		if _, err = seatInvitation(ctx, tx, access, slug, floor, now); err != nil {
			return "", false, "", err
		}
	}
	return slug, created, seat, nil
}

func createKeyedChannel(ctx context.Context, tx *sql.Tx, key string, in *domain.EnsureChannelInput) (string, error) {
	if err := in.Channel.Validate(); err != nil {
		return "", err
	}
	title, err := domain.ValidateTitle(in.Title)
	if err != nil {
		return "", err
	}
	topic, err := domain.ValidateTopic(in.Topic)
	if err != nil {
		return "", err
	}
	limit, err := serverTurns(ctx, tx, in.ServerID)
	if err != nil {
		return "", err
	}
	code, err := allocateUniqueJoinCodeTx(ctx, tx)
	if err != nil {
		return "", err
	}
	slug := channelSlug(in.ServerID, title)
	now := formatTime(time.Now().UTC())
	_, err = tx.ExecContext(ctx, `INSERT INTO rooms(slug,title,topic,category,channel_type,min_role,server_id,join_code,max_auto_turns,channel_key,created_at,updated_at,follow_server)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,1)`, slug, title, topic, in.Category, in.ChannelType, in.MinRole, in.ServerID, code, limit, key, now, now)
	return slug, err
}

// liveSeat returns the invitation's seat in the channel, or "" when it has none or the owner
// removed it from the channel.
func liveSeat(ctx context.Context, tx *sql.Tx, accessID, slug string) (string, error) {
	var mid string
	err := tx.QueryRowContext(ctx, `SELECT s.member_id FROM workspace_seats s JOIN members m ON m.member_id=s.member_id AND m.removed=0
 WHERE s.access_id=? AND s.room_slug=?`, accessID, slug).Scan(&mid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return mid, err
}

// memberInvitation resolves a member ID to the invitation holding that live seat on the
// server. A restricted caller may name only seats in the given channels, and none without any.
func memberInvitation(ctx context.Context, tx *sql.Tx, memberID, serverID string, creator string, within []string) (string, error) {
	query := `SELECT s.access_id FROM workspace_seats s JOIN workspace_access a ON a.id=s.access_id
 JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug AND m.removed=0
 JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
 WHERE s.member_id=? AND a.server_id=? AND r.archived=0
 AND (r.min_role='worker' OR (r.min_role='lead' AND a.role='lead'))`
	args := []any{memberID, serverID}
	if creator != "" {
		// Check both seats again under the write lock, including the source of a linked feed.
		query += ` AND EXISTS(SELECT 1 FROM workspace_seats own JOIN members active ON active.member_id=own.member_id AND active.removed=0
   WHERE own.room_slug=s.room_slug AND own.access_id=?)
   AND NOT EXISTS (SELECT 1 FROM company_feeds f WHERE f.destination=s.room_slug AND
     (SELECT count(*) FROM workspace_seats src JOIN members sm ON sm.member_id=src.member_id AND sm.removed=0
      JOIN rooms source ON source.slug=src.room_slug AND source.archived=0 AND source.server_id=a.server_id
      WHERE src.room_slug=f.source AND src.access_id IN (s.access_id,?)) < CASE WHEN s.access_id=? THEN 1 ELSE 2 END)`
		args = append(args, creator, creator, creator)
		if len(within) == 0 {
			return "", badInput("Seat only colleagues from channels you share; you hold none.")
		}
		query += " AND s.room_slug IN (?" + strings.Repeat(",?", len(within)-1) + ")"
		for _, room := range within {
			args = append(args, room)
		}
	}
	var access string
	err := tx.QueryRowContext(ctx, query, args...).Scan(&access)
	if errors.Is(err, sql.ErrNoRows) {
		return "", badInput("Seat only colleagues from channels you share: " + memberID + " is not one.")
	}
	return access, err
}

// seatInvitation returns the invitation's seat in the channel, granting one when it has none
// and its level meets the channel's. A seat the owner removed from the channel stays removed.
func seatInvitation(ctx context.Context, tx *sql.Tx, accessID, slug, floor, now string) (string, error) {
	var (
		mid     string
		removed bool
	)
	err := tx.QueryRowContext(ctx, `SELECT s.member_id, m.removed FROM workspace_seats s JOIN members m ON m.member_id=s.member_id
 WHERE s.access_id=? AND s.room_slug=?`, accessID, slug).Scan(&mid, &removed)
	if err == nil && removed {
		return "", badInput("The owner removed a member from this channel; only the owner can seat it again.")
	}
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return mid, err
	}
	var name, role string
	if err := tx.QueryRowContext(ctx, "SELECT name,role FROM workspace_access WHERE id=?", accessID).Scan(&name, &role); err != nil {
		return "", err
	}
	if domain.Rank(role) < domain.Rank(floor) {
		return "", badInput("A member's access level is below this channel's.")
	}
	if name == "" {
		name = pendingName(accessID, role)
	}
	mid, err = grantSeat(ctx, tx, accessID, name, role, slug, now)
	if err != nil {
		return "", err
	}
	return mid, grantLinkedFeeds(ctx, tx, slug, accessID, now)
}

// EnsureChannel runs EnsureChannelTx in its own write transaction.
func (s *Store) EnsureChannel(ctx context.Context, in domain.EnsureChannelInput) (slug string, created bool, seat string, err error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return "", false, "", err
	}
	defer tx.Rollback()
	if slug, created, seat, err = EnsureChannelTx(ctx, tx, in); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return "", false, "", s.translateErr(err)
	}
	return slug, created, seat, nil
}
