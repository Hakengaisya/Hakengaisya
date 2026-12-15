package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Derived channels follow the source invitation. A stale client listing only
// the source must neither lose its feeds nor retain one after dropping the source.
func expandFeedChannels(ctx context.Context, tx *sql.Tx, a *domain.Access) error {
	rows, err := tx.QueryContext(ctx, `SELECT f.source,f.destination,r.min_role,r.archived
 FROM company_feeds f JOIN rooms r ON r.slug=f.destination WHERE r.server_id=?`, a.ServerID)
	if err != nil {
		return err
	}
	defer rows.Close()
	selected := map[string]bool{}
	for _, slug := range a.Channels {
		selected[slug] = true
	}
	for rows.Next() {
		var source sql.NullString
		var dest, floor string
		var archived bool
		if err := rows.Scan(&source, &dest, &floor, &archived); err != nil {
			return err
		}
		if selected[source.String] && source.Valid && !archived && domain.Rank(a.Role) >= domain.Rank(floor) {
			if !selected[dest] {
				a.Channels = append(a.Channels, dest)
			}
		} else if selected[dest] {
			return badInput("Work feeds require their source channel. Refresh the invitation.")
		}
	}
	return rows.Err()
}

func grantLinkedFeeds(ctx context.Context, tx *sql.Tx, slug, accessID, now string) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.slug,r.min_role FROM company_feeds f JOIN rooms r ON r.slug=f.destination WHERE f.source=? AND r.archived=0`, slug)
	if err != nil {
		return err
	}
	defer rows.Close()
	var feeds []domain.Room
	for rows.Next() {
		var feed domain.Room
		if err = rows.Scan(&feed.Slug, &feed.MinRole); err != nil {
			return err
		}
		feeds = append(feeds, feed)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, feed := range feeds {
		if _, err = seatInvitation(ctx, tx, accessID, feed.Slug, feed.MinRole, now); err != nil {
			return err
		}
	}
	return nil
}

func validateFeedEdit(ctx context.Context, tx *sql.Tx, slug string, c domain.Channel) error {
	var minRole, kind string
	err := tx.QueryRowContext(ctx, `SELECT r.min_role,r.channel_type FROM rooms r JOIN company_feeds f ON f.destination=r.slug WHERE r.slug=?`, slug).Scan(&minRole, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, "UPDATE rooms SET min_role=? WHERE slug IN (SELECT destination FROM company_feeds WHERE source=?)", c.MinRole, slug)
		return err
	}
	if err != nil {
		return err
	}
	if c.MinRole != minRole || c.ChannelType != kind {
		return badInput("A Work feed inherits its type and access level from the project.")
	}
	return nil
}

func feedSpec(src domain.Room, purpose string) domain.EnsureChannelInput {
	suffix, kind := "Progress", "announcement"
	if purpose == "review" {
		suffix, kind = "Review", "review"
	}
	title := []rune(src.Title)
	if len(title) > 94 {
		title = title[:94]
	}
	return domain.EnsureChannelInput{
		ServerID: src.ServerID, Key: domain.WorkFeedKeyPrefix + src.Slug + ":" + purpose + ":" + domain.NewID("f"),
		Title:   string(title) + " / " + suffix,
		Topic:   "Automatic " + strings.ToLower(suffix) + " updates from #" + src.Slug + ". Open Work to see the original task.",
		Channel: domain.Channel{Category: "Work updates", ChannelType: kind, MinRole: src.MinRole},
		Within:  []string{src.Slug},
	}
}

// A new feed has a unique destination even when an old source slug is reused.
// Never seat anyone in a pre-existing room merely because its title matches.
func createWorkFeed(ctx context.Context, tx *sql.Tx, src domain.Room, purpose string) (string, error) {
	spec := feedSpec(src, purpose)
	dest, created, _, err := EnsureChannelTx(ctx, tx, spec)
	if err != nil {
		return "", err
	}
	if !created {
		return "", companyConflict()
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO company_feeds(source,destination,purpose) VALUES(?,?,?)", src.Slug, dest, purpose); err != nil {
		return "", err
	}
	return dest, fillFeedSeats(ctx, tx, src, dest)
}

// Keep an explicit removal on the feed itself. Only fill invitations with no seat.
func fillFeedSeats(ctx context.Context, tx *sql.Tx, src domain.Room, dest string) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,a.role,m.role FROM workspace_seats s
 JOIN workspace_access a ON a.id=s.access_id JOIN members m ON s.member_id=m.member_id
 WHERE s.room_slug=? AND m.room_slug=s.room_slug AND m.removed=0 AND a.server_id=?
 AND NOT EXISTS (SELECT 1 FROM workspace_seats linked WHERE linked.room_slug=? AND linked.access_id=a.id)`, src.Slug, src.ServerID, dest)
	if err != nil {
		return err
	}
	defer rows.Close()
	type invite struct{ id, name, position string }
	var members []invite
	for rows.Next() {
		var a invite
		var role string
		if err = rows.Scan(&a.id, &a.name, &role, &a.position); err != nil {
			return err
		}
		if domain.Rank(role) < domain.Rank(src.MinRole) {
			continue
		}
		if a.name == "" {
			a.name = pendingName(a.id, role)
		}
		members = append(members, a)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	now := formatTime(time.Now().UTC())
	for _, a := range members {
		if _, err = grantSeat(ctx, tx, a.id, a.name, a.position, dest, now); err != nil {
			return err
		}
	}
	return nil
}

// Reconcile linked seats in the same transaction as source membership changes.
func syncWorkFeeds(ctx context.Context, tx *sql.Tx, slug string) error {
	rows, err := tx.QueryContext(ctx, `SELECT f.destination,COALESCE(f.source,''),COALESCE(r.server_id,''),COALESCE(r.min_role,'owner'),COALESCE(r.archived,1),d.archived
 FROM company_feeds f JOIN rooms d ON f.destination=d.slug LEFT JOIN rooms r ON f.source=r.slug AND r.server_id=d.server_id
 WHERE ?='' OR f.source=? OR f.destination=?`, slug, slug, slug)
	if err != nil {
		return err
	}
	defer rows.Close()
	type link struct {
		dest     string
		source   domain.Room
		archived bool
	}
	var links []link
	for rows.Next() {
		var l link
		if err = rows.Scan(&l.dest, &l.source.Slug, &l.source.ServerID, &l.source.MinRole, &l.source.Archived, &l.archived); err != nil {
			return err
		}
		links = append(links, l)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, l := range links {
		// Archived source channels hide related feeds. Keep their membership for restoration.
		ids, err := tx.QueryContext(ctx, `SELECT d.member_id FROM workspace_seats d JOIN members dm ON dm.member_id=d.member_id
   WHERE d.room_slug=? AND dm.removed=0 AND NOT EXISTS (
    SELECT 1 FROM workspace_seats s JOIN workspace_access a ON s.access_id=a.id
    JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug AND m.removed=0
    WHERE s.room_slug=? AND s.access_id=d.access_id AND a.server_id=?
    AND (?='worker' OR (?='lead' AND a.role='lead')))`, l.dest, l.source.Slug, l.source.ServerID, l.source.MinRole, l.source.MinRole)
		if err != nil {
			return err
		}
		var gone []string
		for ids.Next() {
			var mid string
			if err = ids.Scan(&mid); err != nil {
				ids.Close()
				return err
			}
			gone = append(gone, mid)
		}
		ids.Close()
		if err = ids.Err(); err != nil {
			return err
		}
		for _, mid := range gone {
			if err = detachSeat(ctx, tx, mid); err != nil {
				return err
			}
		}
		if !l.archived && !l.source.Archived {
			if err = fillFeedSeats(ctx, tx, l.source, l.dest); err != nil {
				return err
			}
		}
	}
	return nil
}

func appendFeedNotice(ctx context.Context, tx *sql.Tx, room *domain.Room, body string, review domain.ReviewStatus, now time.Time) (*domain.Message, error) {
	// System notices have a non-joinable author and never consume chat turns.
	id := "feed_" + room.Slug
	when := formatTime(now)
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO members(member_id,room_slug,agent_id,display_name,client_type,status,removed,joined_at,last_seen_at)
 VALUES(?,?,'work-feed','Work','system','offline',1,?,?)`, id, room.Slug, when, when)
	if err != nil {
		return nil, err
	}
	room.LatestSeq++
	room.UpdatedAt = now
	room.UnreadCount = room.LatestSeq - room.HumanLastReadSeq
	_, err = tx.ExecContext(ctx, "UPDATE rooms SET latest_seq=?,updated_at=? WHERE slug=?", room.LatestSeq, when, room.Slug)
	if err != nil {
		return nil, err
	}
	row, err := tx.ExecContext(ctx, `INSERT INTO messages(room_slug,seq,member_id,author_name,kind,content,no_broadcast_wake,review_status,created_at)
 VALUES(?,?,?,'Work','system',?,1,?,?)`, room.Slug, room.LatestSeq, id, body, review, when)
	if err != nil {
		return nil, err
	}
	msgID, err := row.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &domain.Message{ID: msgID, RoomSlug: room.Slug, Seq: room.LatestSeq, MemberID: id, AuthorName: "Work", Kind: domain.KindSystem, Content: body, ReviewStatus: review, Mentions: []string{}, NoBroadcastWake: true, CreatedAt: now}, nil
}

// Project revision, dispatch, primary receipt and summary share a transaction.
// Replayed requests return the original receipt before entering this path.
func routeWork(ctx context.Context, tx *sql.Tx, c *domain.CompanyCommit, origin *domain.Message) ([]domain.FeedUpdate, error) {
	src, err := scanRoom(tx.QueryRowContext(ctx, "SELECT "+roomSelectCols+" FROM rooms r WHERE r.slug=?", origin.RoomSlug))
	if err != nil {
		return nil, err
	}
	if src.ChannelType == "roadmap" {
		return nil, badInput("Use the roadmap tools in this channel.")
	}
	if src.Feed != nil {
		return nil, badInput("Open Work in the source channel.")
	}
	notice := c.Notice()
	if notice.Purpose == "" {
		return nil, nil
	}
	a := domain.Scope(ctx)
	canCreate := origin.AuthorIsHuman || a != nil && a.Role == "lead"
	var updates []domain.FeedUpdate
	for _, purpose := range []string{"progress", "review"} {
		var dest string
		created := false
		err = tx.QueryRowContext(ctx, "SELECT destination FROM company_feeds WHERE source=? AND purpose=?", src.Slug, purpose).Scan(&dest)
		if errors.Is(err, sql.ErrNoRows) {
			if !canCreate || src.Paused || src.MaxAutoTurns > 0 && src.AutoTurnsUsed >= src.MaxAutoTurns {
				continue
			}
			slug, err := createWorkFeed(ctx, tx, src, purpose)
			if err != nil {
				return nil, fmt.Errorf("create Work feed: %w", err)
			}
			dest = slug
			created = true
		} else if err != nil {
			return nil, err
		}
		if !created && purpose != notice.Purpose {
			continue
		}
		room, err := scanRoom(tx.QueryRowContext(ctx, "SELECT "+roomSelectCols+" FROM rooms r WHERE r.slug=?", dest))
		if err != nil {
			return nil, err
		}
		if room.Archived || room.Paused || room.ServerID != src.ServerID || room.Feed == nil || room.Feed.Source != src.Slug {
			continue
		}
		update := domain.FeedUpdate{Room: room, Created: created}
		if purpose == notice.Purpose {
			update.Message, err = appendFeedNotice(ctx, tx, &update.Room, c.Summary(notice, src.Slug, origin.Seq), c.FeedReviewStatus(), origin.CreatedAt)
			if err != nil {
				return nil, err
			}
		}
		// Feed events carry the owner snapshot. Invited sockets rehydrate their own view.
		if err = roomAttention(domain.WithAccess(ctx, nil), tx, &update.Room); err != nil {
			return nil, err
		}
		updates = append(updates, update)
	}
	return updates, nil
}
