package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Speech levels and the channel floor for queue members (D50, docs/group-roles.md).

const floorSchema = `
CREATE TABLE IF NOT EXISTS speech_floor (
 room_slug TEXT PRIMARY KEY REFERENCES rooms(slug) ON DELETE CASCADE,
 holder TEXT NOT NULL DEFAULT '',
 since TEXT NOT NULL DEFAULT '',
 line_json TEXT NOT NULL DEFAULT '[]'
);
`

type floorState struct {
	holder string
	since  time.Time
	line   []string
}

func loadFloor(ctx context.Context, tx *sql.Tx, slug string) (floorState, error) {
	var f floorState
	var since, line string
	err := tx.QueryRowContext(ctx, `SELECT holder, since, line_json FROM speech_floor WHERE room_slug = ?`, slug).Scan(&f.holder, &since, &line)
	if errors.Is(err, sql.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("load floor: %w", err)
	}
	if since != "" {
		f.since = parseTime(since)
	}
	if err := json.Unmarshal([]byte(line), &f.line); err != nil {
		return f, fmt.Errorf("decode floor line: %w", err)
	}
	return f, nil
}

func saveFloor(ctx context.Context, tx *sql.Tx, slug string, f floorState) error {
	since := ""
	if f.holder != "" {
		since = formatTime(f.since)
	}
	line, _ := json.Marshal(f.line)
	if f.line == nil {
		line = []byte("[]")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO speech_floor(room_slug, holder, since, line_json) VALUES(?, ?, ?, ?)
        ON CONFLICT(room_slug) DO UPDATE SET holder = excluded.holder, since = excluded.since, line_json = excluded.line_json`,
		slug, f.holder, since, string(line))
	if err != nil {
		return fmt.Errorf("save floor: %w", err)
	}
	return nil
}

// seatSpeech is the most permissive speech level among the member's groups; empty means free.
func seatSpeech(ctx context.Context, tx *sql.Tx, slug, member string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.speech FROM workspace_seats s
        JOIN workspace_access a ON a.id = s.access_id
        JOIN rooms r ON r.slug = s.room_slug AND r.server_id = a.server_id
        JOIN workspace_group_access x ON x.access_id = s.access_id
        JOIN workspace_groups g ON g.id = x.group_id AND g.server_id = a.server_id
        WHERE s.room_slug = ? AND s.member_id = ?`, slug, member)
	if err != nil {
		return "", fmt.Errorf("load speech level: %w", err)
	}
	defer rows.Close()
	level := ""
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return "", err
		}
		level = domain.StrongerSpeech(level, v)
	}
	return level, rows.Err()
}

// errFloorTaken refuses a queue member's post after its place in line has been saved, so the
// caller commits the transaction before returning it.
type errFloorTaken struct{ err error }

func (e errFloorTaken) Error() string { return e.err.Error() }

// checkSpeech applies the member's speech level to an AI chat post that is about to be written.
func checkSpeech(ctx context.Context, tx *sql.Tx, slug string, member domain.Member, replyTo *int64, roster []domain.Member, now time.Time) error {
	level, err := seatSpeech(ctx, tx, slug, member.MemberID)
	if err != nil {
		return err
	}
	switch level {
	case domain.SpeechSilent:
		return domain.NewError(domain.ErrSpeechRestricted, "Your access group does not speak in chat.", "Use Work actions, ask_user for the owner, or kind pass.")
	case domain.SpeechAddressed:
		hint := "Reply with reply_to_seq to a message that mentions you, @all, the owner's reply to your message or a duty routing; otherwise pass."
		if replyTo == nil {
			return domain.NewError(domain.ErrSpeechRestricted, "Your access group only answers messages addressed to it.", hint)
		}
		row := tx.QueryRowContext(ctx, `SELECT `+messageSelectCols+` FROM messages WHERE room_slug = ? AND seq = ?`, slug, *replyTo)
		target, err := scanMessage(row)
		if err != nil {
			return fmt.Errorf("load replied message: %w", err)
		}
		if !domain.MessageWakesMember(target, member) {
			return domain.NewError(domain.ErrSpeechRestricted, fmt.Sprintf("Message #%d was not addressed to you.", *replyTo), hint)
		}
	case domain.SpeechQueue:
		return takeFloor(ctx, tx, slug, member.MemberID, roster, now)
	}
	return nil
}

func takeFloor(ctx context.Context, tx *sql.Tx, slug, member string, roster []domain.Member, now time.Time) error {
	f, err := loadFloor(ctx, tx, slug)
	if err != nil {
		return err
	}
	free := f.holder == "" || now.Sub(f.since) >= domain.FloorIdle
	switch {
	case f.holder == member && (!free || len(f.line) == 0):
		// A holder silent for FloorIdle yields to the first in line even before the keeper runs.
	case free && (len(f.line) == 0 || f.line[0] == member):
		f.holder = member
		f.line = slices.DeleteFunc(f.line, func(id string) bool { return id == member })
	default:
		if !slices.Contains(f.line, member) {
			f.line = append(f.line, member)
		}
		if err := saveFloor(ctx, tx, slug, f); err != nil {
			return err
		}
		ahead := slices.Index(f.line, member)
		waiting := f.holder
		if free {
			waiting = f.line[0]
		}
		return errFloorTaken{domain.NewError(domain.ErrFloorTaken,
			fmt.Sprintf("%s has the floor; you are in line with %d ahead of you.", memberName(roster, waiting), ahead),
			"Wait for the Floor notice that mentions you, speak briefly, then post kind pass to hand the floor on.")}
	}
	f.since = now
	return saveFloor(ctx, tx, slug, f)
}

// leaveFloor handles a queue member's pass: the holder hands the floor to the next in line, and a
// member waiting in line leaves it. It returns the member given the floor, if any.
func leaveFloor(ctx context.Context, tx *sql.Tx, slug, member string, roster []domain.Member, now time.Time) (string, error) {
	f, err := loadFloor(ctx, tx, slug)
	if err != nil {
		return "", err
	}
	if f.holder != member && !slices.Contains(f.line, member) {
		return "", nil
	}
	f.line = slices.DeleteFunc(f.line, func(id string) bool { return id == member })
	next := ""
	if f.holder == member {
		f.holder = ""
		next = promote(&f, roster, now)
	}
	return next, saveFloor(ctx, tx, slug, f)
}

// promote gives the floor to the first member in line who can still speak.
func promote(f *floorState, roster []domain.Member, now time.Time) string {
	for len(f.line) > 0 {
		next := f.line[0]
		f.line = f.line[1:]
		i := slices.IndexFunc(roster, func(m domain.Member) bool { return m.MemberID == next })
		if i >= 0 && !roster[i].Removed && !roster[i].Muted && roster[i].Status != domain.StatusOffline {
			f.holder, f.since = next, now
			return next
		}
	}
	return ""
}

// clearFloor gives the owner's message precedence over every queue member.
func clearFloor(ctx context.Context, tx *sql.Tx, slug string) error {
	_, err := tx.ExecContext(ctx, `UPDATE speech_floor SET holder = '', since = '', line_json = '[]' WHERE room_slug = ?`, slug)
	if err != nil {
		return fmt.Errorf("clear floor: %w", err)
	}
	return nil
}

func memberName(roster []domain.Member, id string) string {
	for _, m := range roster {
		if m.MemberID == id {
			return m.DisplayName
		}
	}
	return id
}

// ExpireFloors takes the floor from holders silent for FloorIdle and hands it to the next in line.
// It reports every floor it changed; an empty Member means nobody in line could take it. Paused
// and archived channels keep their floor until they resume.
func (s *Store) ExpireFloors(ctx context.Context, now time.Time) ([]domain.FloorHandoff, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Compare as times: formatTime drops trailing zeros, so the stored text does not sort as time.
	rows, err := tx.QueryContext(ctx, `SELECT f.room_slug, f.since FROM speech_floor f JOIN rooms r ON r.slug = f.room_slug
        WHERE f.holder != '' AND r.paused = 0 AND r.archived = 0`)
	if err != nil {
		return nil, fmt.Errorf("list held floors: %w", err)
	}
	var slugs []string
	for rows.Next() {
		var slug, since string
		if err := rows.Scan(&slug, &since); err != nil {
			rows.Close()
			return nil, err
		}
		if now.Sub(parseTime(since)) >= domain.FloorIdle {
			slugs = append(slugs, slug)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var handoffs []domain.FloorHandoff
	for _, slug := range slugs {
		f, err := loadFloor(ctx, tx, slug)
		if err != nil {
			return nil, err
		}
		roster, err := loadActiveRosterTx(ctx, tx, slug)
		if err != nil {
			return nil, err
		}
		f.holder = ""
		handoffs = append(handoffs, domain.FloorHandoff{Room: slug, Member: promote(&f, roster, now)})
		if err := saveFloor(ctx, tx, slug, f); err != nil {
			return nil, err
		}
	}
	return handoffs, tx.Commit()
}

// EnsureFloorMember returns the non-joinable system member that announces floor handoffs.
func (s *Store) EnsureFloorMember(ctx context.Context, slug string) (string, error) {
	id := "floor_" + slug
	when := formatTime(time.Now().UTC())
	s.writeMu.Lock()
	_, err := s.writer.ExecContext(ctx, `INSERT OR IGNORE INTO members(member_id,room_slug,agent_id,display_name,client_type,status,removed,joined_at,last_seen_at)
 VALUES(?,?,'speech-floor','Floor','system','offline',1,?,?)`, id, slug, when, when)
	s.writeMu.Unlock()
	return id, s.translateErr(err)
}
