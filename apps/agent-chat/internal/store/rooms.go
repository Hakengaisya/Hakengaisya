package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type scanner interface {
	Scan(dest ...any) error
}

func scanRoom(sc scanner) (domain.Room, error) {
	var (
		r           domain.Room
		pausedInt   int
		archivedInt int
		feed        domain.WorkFeed
		floorLine   string
		createdAt   string
		updatedAt   string
	)
	err := sc.Scan(
		&r.Slug,
		&r.Title,
		&r.Topic,
		&r.Workspace,
		&r.JoinCode,
		&pausedInt,
		&archivedInt,
		&r.MaxAutoTurns,
		&r.AutoTurnsUsed,
		&r.LatestSeq,
		&r.HumanLastReadSeq,
		&createdAt,
		&updatedAt,
		&r.OnlineCount,
		&r.MemberCount,
		&r.OpenQuestionCount, &r.ServerID, &r.Category, &r.ChannelType, &r.MinRole, &r.FollowServer, &r.CommentsEnabled, &r.HistoryRevision, &r.ReplyMode, &r.DutyGroup, &r.DutyGroupName, &r.FloorHolder, &floorLine, &feed.Source, &feed.Purpose, &feed.Shared,
	)
	if err != nil {
		return domain.Room{}, err
	}
	if err := json.Unmarshal([]byte(floorLine), &r.FloorLine); err != nil {
		return domain.Room{}, fmt.Errorf("decode floor line: %w", err)
	}
	if r.ReplyMode == "" {
		r.ReplyMode = domain.ReplyModeDuty
	}
	if feed.Purpose != "" {
		r.Feed = &feed
	}
	r.Paused = pausedInt == 1
	r.Archived = archivedInt == 1
	r.CreatedAt = parseTime(createdAt)
	r.UpdatedAt = parseTime(updatedAt)
	if r.LatestSeq > r.HumanLastReadSeq {
		r.UnreadCount = r.LatestSeq - r.HumanLastReadSeq
	}
	return r, nil
}

const roomSelectCols = `
	r.slug, r.title, r.topic, r.workspace, r.join_code, r.paused, r.archived, r.max_auto_turns, r.auto_turns_used,
	r.latest_seq, r.human_last_read_seq, r.created_at, r.updated_at,
	COALESCE((SELECT COUNT(*) FROM members m WHERE m.room_slug = r.slug AND m.removed = 0 AND m.is_human = 0 AND m.status IN ('online', 'listening', 'thinking', 'working')), 0) AS online_count,
	COALESCE((SELECT COUNT(*) FROM members m WHERE m.room_slug = r.slug AND m.removed = 0 AND m.is_human = 0), 0) AS member_count,
	COALESCE((SELECT COUNT(*) FROM questions q WHERE q.room_slug = r.slug AND q.status = 'open'), 0) AS open_question_count, r.server_id, r.category, r.channel_type, r.min_role,r.follow_server,r.comments_enabled,r.history_revision,r.reply_mode,r.duty_group,
    COALESCE((SELECT name FROM workspace_groups WHERE id=r.duty_group),''),
    COALESCE((SELECT holder FROM speech_floor WHERE room_slug=r.slug),''),
    COALESCE((SELECT line_json FROM speech_floor WHERE room_slug=r.slug),'[]'),
    COALESCE((SELECT source FROM company_feeds WHERE destination=r.slug),''),
    COALESCE((SELECT purpose FROM company_feeds WHERE destination=r.slug),''),
    COALESCE((SELECT server_id IS NOT NULL FROM company_feeds WHERE destination=r.slug),0)
`

func (s *Store) hydrateRooms(ctx context.Context, rooms []domain.Room) error {
	if len(rooms) == 0 {
		return nil
	}
	for i := range rooms {
		if rooms[i].ChannelType == "announcement" && rooms[i].Feed == nil {
			if err := historyCounts(ctx, s.reader, &rooms[i]); err != nil {
				return err
			}
		}
		if err := roomAttention(ctx, s.reader, &rooms[i]); err != nil {
			return fmt.Errorf("count channel activity: %w", err)
		}
	}
	bySlug := make(map[string]int, len(rooms))
	seen := make(map[string]map[string]bool, len(rooms))
	for i := range rooms {
		slug := rooms[i].Slug
		bySlug[slug] = i
		seen[slug] = make(map[string]bool)
		if w := strings.TrimSpace(rooms[i].Workspace); w != "" {
			nw := domain.NormalizeWorkspacePath(w)
			seen[slug][nw] = true
			rooms[i].Workspaces = append(rooms[i].Workspaces, w)
		}
	}

	var (
		rows *sql.Rows
		err  error
	)
	if len(rooms) == 1 {
		rows, err = s.reader.QueryContext(ctx, `
			SELECT room_slug, workspace
			FROM members
			WHERE room_slug = ? AND removed = 0 AND is_human = 0 AND workspace != ''
			ORDER BY last_seen_at DESC
		`, rooms[0].Slug)
	} else {
		rows, err = s.reader.QueryContext(ctx, `
			SELECT room_slug, workspace
			FROM members
			WHERE removed = 0 AND is_human = 0 AND workspace != ''
			ORDER BY last_seen_at DESC
		`)
	}
	if err != nil {
		return fmt.Errorf("hydrate room workspaces: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var slug, ws string
		if err := rows.Scan(&slug, &ws); err != nil {
			return fmt.Errorf("scan room workspace: %w", err)
		}
		idx, ok := bySlug[slug]
		if !ok {
			continue
		}
		ws = strings.TrimSpace(ws)
		if ws == "" {
			continue
		}
		nw := domain.NormalizeWorkspacePath(ws)
		if seen[slug][nw] {
			continue
		}
		seen[slug][nw] = true
		rooms[idx].Workspaces = append(rooms[idx].Workspaces, ws)
	}
	return rows.Err()
}

func (s *Store) personalCursor(ctx context.Context, r *domain.Room) error {
	a := domain.Scope(ctx)
	if a == nil {
		return nil
	}
	r.JoinCode = ""
	var mine int64
	if err := s.reader.QueryRowContext(ctx, "SELECT last_read_seq FROM members WHERE member_id=? AND room_slug=? AND removed=0", a.Seats[r.Slug], r.Slug).Scan(&mine); err != nil {
		return err
	}
	// human_last_read_seq stays the owner's cursor; a member's own progress is reported separately.
	r.MyLastReadSeq = &mine
	r.UnreadCount = max(0, r.LatestSeq-mine)
	return nil
}

func (s *Store) ListRooms(ctx context.Context, includeArchived bool) ([]domain.Room, error) {
	query := `SELECT ` + roomSelectCols + ` FROM rooms r `
	if !includeArchived {
		query += `WHERE r.archived = 0 `
	}
	query += `ORDER BY r.archived ASC, r.updated_at DESC, r.slug ASC`
	rows, err := s.reader.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list rooms: %w", err)
	}
	defer rows.Close()

	rooms := make([]domain.Room, 0)
	for rows.Next() {
		r, err := scanRoom(rows)
		if err != nil {
			return nil, fmt.Errorf("scan room: %w", err)
		}
		if a := domain.Scope(ctx); a != nil {
			if !a.Allows(r) {
				continue
			}
		}
		rooms = append(rooms, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if domain.Scope(ctx) != nil {
		for i := range rooms {
			if err := s.personalCursor(ctx, &rooms[i]); err != nil {
				return nil, err
			}
		}
	}
	if err := s.hydrateRooms(ctx, rooms); err != nil {
		return nil, err
	}
	return rooms, nil
}

func (s *Store) GetRoom(ctx context.Context, slug string) (domain.Room, error) {
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return domain.Room{}, err
	}
	row := s.reader.QueryRowContext(ctx, `SELECT `+roomSelectCols+` FROM rooms r WHERE r.slug = ?`, norm)
	r, err := scanRoom(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Room{}, domain.NewError(domain.ErrRoomNotFound, "room not found: "+norm, "Call list_rooms to see available rooms or create_room to create one.")
	}
	if err != nil {
		return domain.Room{}, fmt.Errorf("get room: %w", err)
	}
	if a := domain.Scope(ctx); a != nil {
		if !a.Allows(r) {
			return domain.Room{}, domain.NewError(domain.ErrRoomNotFound, "No access to this channel.", "")
		}
		if err := s.personalCursor(ctx, &r); err != nil {
			return domain.Room{}, err
		}
	}
	slice := []domain.Room{r}
	if err := s.hydrateRooms(ctx, slice); err != nil {
		return domain.Room{}, err
	}
	return slice[0], nil
}

func (s *Store) GetRoomByJoinCode(ctx context.Context, rawCode string) (domain.Room, error) {
	code, err := domain.ValidateJoinCode(rawCode)
	if err != nil {
		return domain.Room{}, err
	}
	if code == "" {
		return domain.Room{}, domain.NewError(domain.ErrInvalidArgument, "join_code must not be empty", "")
	}
	row := s.reader.QueryRowContext(ctx, `SELECT `+roomSelectCols+` FROM rooms r WHERE r.join_code = ?`, code)
	r, err := scanRoom(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Room{}, domain.NewError(domain.ErrRoomNotFound, "no room matches join_code: "+code, "Call list_rooms to check active rooms and join codes.")
	}
	if err != nil {
		return domain.Room{}, fmt.Errorf("get room by join_code: %w", err)
	}
	if a := domain.Scope(ctx); a != nil {
		if !a.Allows(r) {
			return domain.Room{}, domain.NewError(domain.ErrRoomNotFound, "No access to this channel.", "")
		}
		if err := s.personalCursor(ctx, &r); err != nil {
			return domain.Room{}, err
		}
	}
	slice := []domain.Room{r}
	if err := s.hydrateRooms(ctx, slice); err != nil {
		return domain.Room{}, err
	}
	return slice[0], nil
}

func allocateUniqueJoinCodeTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		code := domain.NewJoinCode()
		var exists int
		err := q.QueryRowContext(ctx, `SELECT 1 FROM rooms WHERE join_code = ? LIMIT 1`, code).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return code, nil
		}
		if err != nil {
			return "", fmt.Errorf("check join_code uniqueness: %w", err)
		}
	}
	return "", fmt.Errorf("unable to allocate unique join_code")
}

func (s *Store) CreateRoom(ctx context.Context, in domain.CreateRoomInput) (domain.Room, error) {
	slug, err := domain.ValidateSlug(in.Slug)
	if err != nil {
		return domain.Room{}, err
	}
	title, err := domain.ValidateTitle(in.Title)
	if err != nil {
		return domain.Room{}, err
	}
	topic, err := domain.ValidateTopic(in.Topic)
	if err != nil {
		return domain.Room{}, err
	}
	workspace, err := domain.ValidateShortMeta("workspace", in.Workspace, 512)
	if err != nil {
		return domain.Room{}, err
	}
	if in.CommentsEnabled && (in.ChannelType != "announcement" || domain.Scope(ctx) != nil) {
		return domain.Room{}, badInput("Only an owner can enable comments on announcements.")
	}
	if err := in.Channel.Validate(); err != nil {
		return domain.Room{}, err
	}
	if in.ServerID == "" {
		in.ServerID = "home"
	}
	if len(in.AccessIDs) > 0 && domain.Scope(ctx) != nil {
		return domain.Room{}, domain.NewError(domain.ErrPermissionDenied, "Only the owner may select invitations when creating a channel.", "")
	}
	if len(in.AccessIDs) > maxChannelMembers {
		return domain.Room{}, badInput(fmt.Sprintf("Select at most %d members at once.", maxChannelMembers))
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return domain.Room{}, err
	}
	defer tx.Rollback()
	maxTurns, err := serverTurns(ctx, tx, in.ServerID)
	if err != nil {
		return domain.Room{}, err
	}
	if in.MaxAutoTurns != nil {
		if err := domain.ValidateMaxAutoTurns(*in.MaxAutoTurns); err != nil {
			return domain.Room{}, err
		}
		maxTurns = *in.MaxAutoTurns
	}

	joinCode, err := allocateUniqueJoinCodeTx(ctx, tx)
	if err != nil {
		return domain.Room{}, err
	}

	now := formatTime(time.Now().UTC())
	_, err = tx.ExecContext(ctx, `
		INSERT INTO rooms (slug, title, topic, workspace, join_code, paused, max_auto_turns, auto_turns_used, latest_seq, human_last_read_seq, created_at, updated_at,server_id,category,channel_type,min_role,follow_server,comments_enabled)
		VALUES (?, ?, ?, ?, ?, 0, ?, 0, 0, 0, ?, ?,?,?,?,?,?,?)
	`, slug, title, topic, workspace, joinCode, maxTurns, now, now, in.ServerID, in.Category, in.ChannelType, in.MinRole, in.MaxAutoTurns == nil, in.CommentsEnabled)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "primary key") {
			return domain.Room{}, domain.NewError(domain.ErrRoomAlreadyExists, "room already exists: "+slug, "Use join_room to enter the existing room.")
		}
		return domain.Room{}, s.translateErr(fmt.Errorf("create room: %w", err))
	}

	seen := make(map[string]bool, len(in.AccessIDs))
	for _, id := range in.AccessIDs {
		if id == "" || seen[id] {
			return domain.Room{}, badInput("Select each server invitation once.")
		}
		seen[id] = true
		var allowed bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_access WHERE id=? AND server_id=?)", id, in.ServerID).Scan(&allowed); err != nil {
			return domain.Room{}, err
		}
		if !allowed {
			return domain.Room{}, badInput("An invitation changed or belongs to another server. Refresh the member list.")
		}
		if _, err = seatInvitation(ctx, tx, id, slug, in.MinRole, now); err != nil {
			return domain.Room{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.Room{}, s.translateErr(err)
	}
	return s.GetRoom(ctx, slug)
}

// UpdateRoom updates room settings and returns the updated room along with any
// control-plane RoomEventKind that waiting agents should be notified of immediately.
func (s *Store) UpdateRoom(ctx context.Context, slug string, in domain.UpdateRoomInput) (domain.Room, domain.RoomEventKind, error) {
	return s.UpdateRoomWithChanges(ctx, slug, in, nil)
}

func (s *Store) UpdateRoomWithChanges(ctx context.Context, slug string, in domain.UpdateRoomInput, committed *AccessChanges) (domain.Room, domain.RoomEventKind, error) {
	var changes AccessChanges
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return domain.Room{}, "", err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return domain.Room{}, "", fmt.Errorf("begin update room tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		title            string
		topic            string
		workspace        string
		joinCode         string
		pausedInt        int
		archivedInt      int
		maxAutoTurns     int
		serverID         string
		followServer     bool
		autoTurnsUsed    int
		latestSeq        int64
		humanLastReadSeq int64
		channelType      string
		comments         bool
		replyMode        string
		dutyGroup        string
		feed             bool
	)
	err = tx.QueryRowContext(ctx, `
		SELECT title, topic, workspace, join_code, paused, archived, max_auto_turns, auto_turns_used, latest_seq, human_last_read_seq,server_id,follow_server,channel_type,comments_enabled,reply_mode,duty_group,EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=rooms.slug)
		FROM rooms WHERE slug = ?
	`, norm).Scan(&title, &topic, &workspace, &joinCode, &pausedInt, &archivedInt, &maxAutoTurns, &autoTurnsUsed, &latestSeq, &humanLastReadSeq, &serverID, &followServer, &channelType, &comments, &replyMode, &dutyGroup, &feed)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Room{}, "", domain.NewError(domain.ErrRoomNotFound, "room not found: "+norm, "")
	}
	if err != nil {
		return domain.Room{}, "", fmt.Errorf("load room for update: %w", err)
	}
	if a := domain.Scope(ctx); a != nil {
		if err := leadArchive(ctx, tx, a, norm, in); err != nil {
			return domain.Room{}, "", err
		}
	}

	if c := in.Channel; c != nil {
		if err := c.Validate(); err != nil {
			return domain.Room{}, "", err
		}
		if (c.ChannelType == "announcement" || c.ChannelType == "roadmap") && c.ChannelType != channelType {
			var pending bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_cards d JOIN questions q ON q.id=d.question_id
 WHERE q.status='open' AND (q.room_slug=? OR d.project=?))`, norm, norm).Scan(&pending); err != nil {
				return domain.Room{}, "", err
			}
			if pending {
				return domain.Room{}, "", badInput("Resolve or cancel the delivery decisions before changing this channel type.")
			}
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM verdict_cards v JOIN questions q ON q.id=v.question_id
 WHERE q.status='open' AND (q.room_slug=? OR v.project=?))`, norm, norm).Scan(&pending); err != nil {
				return domain.Room{}, "", err
			}
			if pending {
				return domain.Room{}, "", badInput("Decide or cancel the disputes awaiting a verdict before changing this channel type.")
			}
		}
		if c.ChannelType == "announcement" && channelType != "announcement" {
			var hasBoard bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM company_rooms WHERE room_slug=?)", norm).Scan(&hasBoard); err != nil {
				return domain.Room{}, "", err
			}
			if hasBoard {
				return domain.Room{}, "", badInput("Keep the existing project channel and create a separate announcement channel.")
			}
		}
		if channelType == "announcement" && c.ChannelType != channelType {
			var cleared bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM messages WHERE room_slug=? AND history_cleared<>0)", norm).Scan(&cleared); err != nil {
				return domain.Room{}, "", err
			}
			if cleared {
				return domain.Room{}, "", badInput("Restore previous messages before changing the channel type.")
			}
		}
		channelType = c.ChannelType
		if err := validateFeedEdit(ctx, tx, norm, *c); err != nil {
			return domain.Room{}, "", err
		}
		if err := changes.dropIneligible(ctx, tx, norm, c.MinRole); err != nil {
			return domain.Room{}, "", err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE rooms SET category=?, channel_type=?, min_role=? WHERE slug=?", c.Category, c.ChannelType, c.MinRole, norm); err != nil {
			return domain.Room{}, "", err
		}
	}
	if in.CommentsEnabled != nil {
		if domain.Scope(ctx) != nil || (channelType != "announcement" || feed) && *in.CommentsEnabled {
			return domain.Room{}, "", badInput("Only the owner can configure comments on announcement channels.")
		}
		comments = *in.CommentsEnabled
	}
	if channelType != "announcement" || feed {
		comments = false
	}
	wasPaused := pausedInt == 1
	newPaused := wasPaused
	newArchived := archivedInt == 1
	var event domain.RoomEventKind

	if in.Title != nil {
		v, err := domain.ValidateTitle(*in.Title)
		if err != nil {
			return domain.Room{}, "", err
		}
		title = v
	}
	if in.Topic != nil {
		v, err := domain.ValidateTopic(*in.Topic)
		if err != nil {
			return domain.Room{}, "", err
		}
		topic = v
	}
	if in.Workspace != nil {
		v, err := domain.ValidateShortMeta("workspace", *in.Workspace, 512)
		if err != nil {
			return domain.Room{}, "", err
		}
		workspace = v
	}
	if in.RegenerateJoinCode || joinCode == "" {
		nextCode, err := allocateUniqueJoinCodeTx(ctx, tx)
		if err != nil {
			return domain.Room{}, "", err
		}
		joinCode = nextCode
	}
	if in.Archived != nil {
		if *in.Archived && norm == domain.DefaultRoomSlug {
			return domain.Room{}, "", domain.NewError(domain.ErrInvalidArgument, "cannot archive default room #general", "You can rename #general's title or archive other channels.")
		}
		newArchived = *in.Archived
	}
	if in.MaxAutoTurns != nil {
		if err := domain.ValidateMaxAutoTurns(*in.MaxAutoTurns); err != nil {
			return domain.Room{}, "", err
		}
		maxAutoTurns = *in.MaxAutoTurns
		followServer = false
	}
	if in.FollowServer {
		if in.MaxAutoTurns != nil {
			return domain.Room{}, "", badInput("Choose an override or the server limit, not both.")
		}
		maxAutoTurns, err = serverTurns(ctx, tx, serverID)
		if err != nil {
			return domain.Room{}, "", err
		}
		followServer = true
	}
	if in.ResetAutoTurns {
		autoTurnsUsed = 0
		event = domain.RoomEventTurnsReset
	}
	if in.Paused != nil {
		newPaused = *in.Paused
		if newPaused && !wasPaused {
			event = domain.RoomEventPaused
		} else if !newPaused && wasPaused {
			autoTurnsUsed = 0
			event = domain.RoomEventResumed
		}
	}
	if in.ReplyMode != nil {
		mode, err := domain.ValidateReplyMode(*in.ReplyMode)
		if err != nil {
			return domain.Room{}, "", err
		}
		replyMode = mode
	}
	if in.DutyGroup != nil {
		dutyGroup = strings.TrimSpace(*in.DutyGroup)
		if dutyGroup != "" {
			var known bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_groups WHERE id=? AND server_id=?)`, dutyGroup, serverID).Scan(&known); err != nil {
				return domain.Room{}, "", fmt.Errorf("check duty group: %w", err)
			}
			if !known {
				return domain.Room{}, "", domain.NewError(domain.ErrInvalidArgument, "Choose a duty group from this channel's server.", "")
			}
		}
	}
	if in.HumanLastReadSeq != nil && *in.HumanLastReadSeq >= 0 {
		v := *in.HumanLastReadSeq
		if v > latestSeq {
			v = latestSeq
		}
		if v > humanLastReadSeq {
			humanLastReadSeq = v
		}
	}

	now := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `
		UPDATE rooms
		SET title = ?, topic = ?, workspace = ?, join_code = ?, paused = ?, archived = ?, max_auto_turns = ?, auto_turns_used = ?, human_last_read_seq = ?, follow_server=?, comments_enabled=?, reply_mode=?, duty_group=?, updated_at = ?
		WHERE slug = ?
	`, title, topic, workspace, joinCode, boolToInt(newPaused), boolToInt(newArchived), maxAutoTurns, autoTurnsUsed, humanLastReadSeq, followServer, comments, replyMode, dutyGroup, now, norm); err != nil {
		return domain.Room{}, "", s.translateErr(fmt.Errorf("update room: %w", err))
	}

	if in.Channel != nil || in.Archived != nil {
		if err = changes.syncWorkFeeds(ctx, tx, norm); err != nil {
			return domain.Room{}, "", err
		}
	}
	if err := changes.commit(tx, committed); err != nil {
		return domain.Room{}, "", s.translateErr(fmt.Errorf("commit update room: %w", err))
	}

	// A Lead's own view no longer holds a channel it archived; events carry the owner snapshot.
	updated, err := s.GetRoom(domain.WithAccess(ctx, nil), norm)
	if err != nil {
		return domain.Room{}, "", err
	}
	return updated, event, nil
}

// leadArchive admits the one channel change an invitation may make: a Lead archiving or
// restoring a channel it sits in, while one of its groups allows that. The server's default
// channel and Work feeds are not its to archive, nor a channel with work or delivery
// decisions in flight.
func leadArchive(ctx context.Context, tx *sql.Tx, a *domain.Access, slug string, in domain.UpdateRoomInput) error {
	if in.Archived == nil || in != (domain.UpdateRoomInput{Archived: in.Archived}) {
		return domain.NewError(domain.ErrPermissionDenied, "Only the owner can change this channel.", "")
	}
	var (
		server              string
		lead, seated, group bool
		feed                bool
		active, cards       int
		verdicts            int
	)
	err := tx.QueryRowContext(ctx, `SELECT r.server_id,
 EXISTS(SELECT 1 FROM workspace_access w WHERE w.id=? AND w.server_id=r.server_id AND w.role='lead'),
 EXISTS(SELECT 1 FROM workspace_seats s JOIN members m ON m.member_id=s.member_id AND m.removed=0 WHERE s.access_id=? AND s.room_slug=r.slug),
 EXISTS(SELECT 1 FROM workspace_group_access x JOIN workspace_groups g ON g.id=x.group_id WHERE x.access_id=? AND g.server_id=r.server_id AND g.archive_channels=1),
 EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=r.slug),
 (SELECT count(*) FROM json_each(b.board,'$.jobs') j WHERE json_extract(j.value,'$.state') NOT IN ('accepted','cancelled')),
 (SELECT count(*) FROM delivery_cards d JOIN questions q ON q.id=d.question_id WHERE q.status='open' AND (d.project=r.slug OR q.room_slug=r.slug)),
 (SELECT count(*) FROM verdict_cards v JOIN questions q ON q.id=v.question_id WHERE q.status='open' AND (v.project=r.slug OR q.room_slug=r.slug))
 FROM rooms r LEFT JOIN company_rooms b ON b.room_slug=r.slug WHERE r.slug=?`, a.ID, a.ID, a.ID, slug).Scan(&server, &lead, &seated, &group, &feed, &active, &cards, &verdicts)
	if err != nil {
		return err
	}
	switch {
	case !lead || !seated:
		return domain.NewError(domain.ErrPermissionDenied, "Only the owner or a Lead in this channel can archive it.", "")
	case !group:
		return domain.NewError(domain.ErrPermissionDenied, "None of your groups allows archiving channels.", "Ask the owner to allow it for one of your groups.")
	case slug == domain.DefaultRoomSlug || slug == server+"-general":
		return badInput("The default General channel is required by this server.")
	case feed:
		return badInput("Work feeds follow their project. Use set_work_feeds on the project channel.")
	case *in.Archived && active+cards > 0:
		return badInput("Finish or cancel the active Work tasks and delivery decisions before archiving this channel.")
	case *in.Archived && verdicts > 0:
		return badInput("Decide or cancel the disputes awaiting a verdict before archiving this channel.")
	}
	return nil
}

func (s *Store) DeleteRoom(ctx context.Context, slug string) error {
	return s.DeleteRoomAt(ctx, slug, "")
}

func (s *Store) DeleteRoomAt(ctx context.Context, slug, expected string) error {
	return s.DeleteRoomWithChanges(ctx, slug, expected, nil)
}

func (s *Store) DeleteRoomWithChanges(ctx context.Context, slug, expected string, committed *AccessChanges) error {
	if domain.Scope(ctx) != nil {
		return domain.NewError(domain.ErrPermissionDenied, "Only the owner can delete channels.", "")
	}
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return err
	}
	if norm == domain.DefaultRoomSlug {
		return domain.NewError(domain.ErrInvalidArgument, "cannot delete default room #general", "")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	preview, err := deletionPreview(ctx, tx, norm)
	if err != nil {
		return err
	}
	if expected != "" && preview.Fingerprint != expected {
		return domain.NewError(domain.ErrRoomMismatch, "This channel changed. Review the current contents before deleting it.", "")
	}
	if preview.Blocked != "" {
		return badInput(preview.Blocked)
	}
	// A directory can also contain files owned by another database or an upload in flight.
	files, err := tx.QueryContext(ctx, "SELECT id,local_path FROM attachments WHERE room_slug=?", norm)
	if err != nil {
		return err
	}
	var paths []string
	roomDir, err := s.removalDirectory(norm)
	if err != nil {
		files.Close()
		return err
	}
	for files.Next() {
		var id, path string
		if err := files.Scan(&id, &path); err != nil {
			files.Close()
			return err
		}
		if target, ok := safeChildPathUnderRoot(roomDir, path); ok && filepath.Dir(target) == roomDir && strings.HasPrefix(filepath.Base(target), id+"-") {
			paths = append(paths, target)
		}
	}
	files.Close()
	if err := files.Err(); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM rooms WHERE slug = ?`, norm)
	if err != nil {
		return s.translateErr(fmt.Errorf("delete room: %w", err))
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.NewError(domain.ErrRoomNotFound, "room not found: "+norm, "")
	}
	var changes AccessChanges
	if err = changes.syncWorkFeeds(ctx, tx, ""); err != nil {
		return err
	}
	if err = changes.commit(tx, committed); err != nil {
		return err
	}
	for _, p := range paths {
		if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() {
			_ = os.Remove(p)
		}
	}
	if len(paths) > 0 {
		_ = os.Remove(roomDir)
	}
	return nil
}
