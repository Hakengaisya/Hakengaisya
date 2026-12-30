package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// A policy change is evaluated on a snapshot. Apply rechecks the snapshot in the write transaction.
type DismissalSnapshot struct {
	Preview  domain.DismissalSeat
	Board    json.RawMessage
	Revision int64
	Roster   []domain.Member
	Work     map[string][]string
	Invited  []string
}
type DismissalChange struct {
	Member string
	Stamp  string
	Commit *domain.CompanyCommit
	Notice string
}
type DismissalNotice struct {
	Message  domain.Message
	Revision int64
}

type DismissalResult struct {
	Detached   []domain.ChannelSeat
	Notices    []DismissalNotice
	Roadmaps   []string
	Deliveries []string
}

func dismissalContext(ctx context.Context, tx *sql.Tx, server, invitation string) (string, error) {
	if domain.Scope(ctx) != nil {
		return "", domain.NewError(domain.ErrPermissionDenied, "Only the owner can dismiss employees.", "")
	}
	if invitation == "" {
		if server == "" {
			return "", badInput("Choose a server.")
		}
		return server, nil
	}
	var actual string
	if err := tx.QueryRowContext(ctx, "SELECT server_id FROM workspace_access WHERE id=?", invitation).Scan(&actual); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", badInput("This invitation no longer exists.")
		}
		return "", err
	}
	if server != "" && actual != server {
		return "", badInput("This invitation belongs to another server.")
	}
	return actual, nil
}

// Normalized local agent IDs never contain an underscore. Only grantSeat uses an access ID here.
const orphanedInvitation = `m.removed=0 AND m.is_human=0 AND m.client_type<>'system' AND m.status='offline'
 AND m.mcp_session_id='' AND m.auto_wake=0
 AND (m.status_reason='access_revoked' OR
     (length(m.agent_id)=20 AND substr(m.agent_id,1,7)='access_' AND substr(m.agent_id,8) NOT GLOB '*[^0123456789abcdefghjkmnpqrstvwxyz]*'))
 AND NOT EXISTS(SELECT 1 FROM workspace_seats s WHERE s.member_id=m.member_id)
 AND NOT EXISTS(SELECT 1 FROM local_agents l WHERE l.member_id=m.member_id)`

type dismissalTarget struct {
	domain.ChannelSeat
	former bool
}

func dismissalTargets(ctx context.Context, tx *sql.Tx, server, invitation string) ([]dismissalTarget, error) {
	query := `SELECT r.slug,m.member_id,s.member_id IS NULL FROM rooms r JOIN members m ON m.room_slug=r.slug
 LEFT JOIN workspace_seats s ON s.member_id=m.member_id WHERE r.server_id=? AND `
	args := []any{server}
	if invitation == "" {
		query += orphanedInvitation
	} else {
		// Only an exact invitation ID can link a detached seat to a current grant.
		query += `((s.access_id=? AND s.room_slug=r.slug AND m.is_human=0) OR (m.agent_id=? AND ` + orphanedInvitation + `))`
		args = append(args, invitation, invitation)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY r.slug,m.member_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dismissalTarget
	for rows.Next() {
		var v dismissalTarget
		if err = rows.Scan(&v.Room, &v.MemberID, &v.former); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func dismissalSnapshot(ctx context.Context, tx *sql.Tx, seat dismissalTarget, invitation string) (DismissalSnapshot, error) {
	var out DismissalSnapshot
	p := &out.Preview
	p.Room, p.Member, p.Former = seat.Room, seat.MemberID, seat.former
	var board string
	var original domain.Member
	var server, created, floor string
	var archived bool
	err := tx.QueryRowContext(ctx, `SELECT r.title,r.server_id,r.created_at,r.min_role,r.archived,m.display_name,m.client_type,m.workspace,m.conversation_ref,
 COALESCE(b.board,''),COALESCE(b.revision,0)
 FROM rooms r JOIN members m ON m.room_slug=r.slug LEFT JOIN company_rooms b ON r.slug=b.room_slug
 WHERE r.slug=? AND m.member_id=?`, seat.Room, seat.MemberID).Scan(&p.Title, &server, &created, &floor, &archived, &p.Name, &original.ClientType, &original.Workspace, &original.ConversationRef, &board, &out.Revision)
	if err != nil {
		return out, err
	}
	var jobs struct {
		Director    string
		Departments []struct {
			ID, Name, Lead, Parent string
			Staff                  []string
		}
		Jobs []struct {
			ID, Worker, Reviewer, State string
			Replacement                 *struct{ Worker string }
			ReviewVotes                 []domain.PeerVote `json:"review_votes"`
		}
	}
	if board != "" {
		if err = json.Unmarshal([]byte(board), &jobs); err != nil {
			return out, err
		}
		if jobs.Director == p.Member {
			p.Positions = append(p.Positions, domain.DismissalRole{ID: "director", Name: "Project director"})
		}
		occupied := map[string]bool{jobs.Director: true}
		busy := map[string]bool{}
		team := map[string]string{}
		for _, d := range jobs.Departments {
			occupied[d.Lead] = true
			for _, id := range d.Staff {
				team[id] = d.ID
			}
			if d.Lead == p.Member {
				p.Positions = append(p.Positions, domain.DismissalRole{ID: d.ID, Name: d.Name, TopLevel: d.Parent == ""})
			}
			if slices.Contains(d.Staff, p.Member) {
				p.Staff = append(p.Staff, d.Name)
			}
		}
		for _, j := range jobs.Jobs {
			if j.State == "cancelled" || j.State == "accepted" {
				continue
			}
			if j.Worker != "" {
				busy[j.Worker] = true
			}
			if j.Replacement != nil {
				busy[j.Replacement.Worker] = true
			}
			switch {
			case j.Worker == p.Member && (j.State == "working" || j.State == "stopping"):
				p.Stopping = append(p.Stopping, j.ID)
			case j.Worker == p.Member && j.State == "assigned" || j.Replacement != nil && j.Replacement.Worker == p.Member:
				p.Requeue = append(p.Requeue, j.ID)
			case j.Reviewer == p.Member || j.Worker == p.Member || slices.ContainsFunc(j.ReviewVotes, func(v domain.PeerVote) bool { return v.Member == p.Member }):
				p.Review = append(p.Review, j.ID)
			}
		}
		if len(p.Positions)+len(p.Staff)+len(p.Stopping)+len(p.Requeue)+len(p.Review) > 0 {
			out.Board = json.RawMessage(board)
			auth, err := companySeats(ctx, tx, p.Room)
			if err != nil {
				return out, err
			}
			out.Work, out.Invited = auth.work, auth.invited
			rows, err := tx.QueryContext(ctx, "SELECT "+memberSelectCols+" FROM members WHERE room_slug=? AND removed=0 AND is_human=0 ORDER BY member_id", p.Room)
			if err != nil {
				return out, err
			}
			defer rows.Close()
			for rows.Next() {
				member, err := scanMember(rows)
				if err != nil {
					return out, err
				}
				out.Roster = append(out.Roster, member)
				id := member.MemberID
				work, ok := auth.work[id]
				if archived || floor == "owner" || !ok || id == p.Member || occupied[id] || busy[id] || member.Muted || member.Status == domain.StatusOffline ||
					strings.HasSuffix(member.ClientType, "-worker") || (!slices.Contains(work, domain.WorkPlan) && !slices.Contains(work, domain.WorkDispatch)) {
					continue
				}
				for i, role := range p.Positions {
					if team[id] != "" && !slices.ContainsFunc(p.Positions, func(pos domain.DismissalRole) bool { return pos.ID == team[id] }) {
						continue
					}
					p.Positions[i].Candidates = append(role.Candidates, domain.DismissalCandidate{ID: id, Name: member.DisplayName, Staff: team[id] != ""})
				}
			}
			if err = rows.Err(); err != nil {
				return out, err
			}
		}
	}
	var planIDs string
	err = tx.QueryRowContext(ctx, `SELECT count(*),coalesce(group_concat(plan_id,','),'') FROM (
 SELECT plan_id FROM prepared_work WHERE project=? AND (json_extract(brief,'$.member_id')=? OR json_extract(brief,'$.worker')=?) ORDER BY plan_id)`, p.Room, p.Member, p.Member).Scan(&p.Plans, &planIDs)
	if err != nil {
		return out, err
	}
	bindings := map[string][]string{}
	for _, position := range p.Positions {
		for _, choice := range position.Candidates {
			bindings[choice.ID] = nil
		}
	}
	for _, m := range out.Roster {
		if _, ok := bindings[m.MemberID]; ok {
			bindings[m.MemberID] = []string{m.ClientType, m.ConversationRef, m.Workspace}
		}
	}
	stamp, err := json.Marshal([]any{server, created, invitation, p, out.Revision, planIDs, original.ClientType, original.ConversationRef, original.Workspace, bindings})
	if err != nil {
		return out, err
	}
	p.Stamp = domain.KeyHash(string(stamp))
	return out, nil
}

func (s *Store) PreviewDismissal(ctx context.Context, server, invitation string) (domain.DismissalPreview, []DismissalSnapshot, error) {
	var preview domain.DismissalPreview
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return preview, nil, err
	}
	defer tx.Rollback()
	server, err = dismissalContext(ctx, tx, server, invitation)
	if err != nil {
		return preview, nil, err
	}
	preview.Server, preview.Invitation = server, invitation
	preview.Seats = []domain.DismissalSeat{}
	if invitation != "" {
		if err = tx.QueryRowContext(ctx, "SELECT name FROM workspace_access WHERE id=?", invitation).Scan(&preview.Name); err != nil {
			return preview, nil, err
		}
	}
	seats, err := dismissalTargets(ctx, tx, server, invitation)
	if err != nil {
		return preview, nil, err
	}
	var snapshots []DismissalSnapshot
	for _, seat := range seats {
		current, err := dismissalSnapshot(ctx, tx, seat, invitation)
		if err != nil {
			return preview, nil, err
		}
		preview.Seats = append(preview.Seats, current.Preview)
		snapshots = append(snapshots, current)
	}
	return preview, snapshots, nil
}

func (s *Store) ApplyDismissal(ctx context.Context, server, invitation string, selected []DismissalChange) (DismissalResult, error) {
	var out DismissalResult
	if len(selected) == 0 && invitation == "" {
		return out, badInput("Select at least one former seat.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	server, err = dismissalContext(ctx, tx, server, invitation)
	if err != nil {
		return out, err
	}
	seats, err := dismissalTargets(ctx, tx, server, invitation)
	if err != nil {
		return out, err
	}
	available := map[string]dismissalTarget{}
	for _, seat := range seats {
		available[seat.MemberID] = seat
	}
	snapshots := map[string]DismissalSnapshot{}
	for _, change := range selected {
		seat, ok := available[change.Member]
		if !ok {
			return DismissalResult{}, companyConflict()
		}
		delete(available, change.Member)
		snapshot, err := dismissalSnapshot(ctx, tx, seat, invitation)
		if err != nil {
			return DismissalResult{}, err
		}
		if change.Stamp != snapshot.Preview.Stamp || (change.Commit == nil) != (len(snapshot.Board) == 0) {
			return DismissalResult{}, companyConflict()
		}
		snapshots[change.Member] = snapshot
	}
	for _, seat := range available {
		if !seat.former {
			return DismissalResult{}, companyConflict()
		}
	}
	previous := map[string]*domain.CompanyCommit{}
	for _, change := range selected {
		snapshot := snapshots[change.Member]
		seat := domain.ChannelSeat{MemberID: change.Member, Room: snapshot.Preview.Room}
		if c := change.Commit; c != nil {
			if prior := previous[seat.Room]; prior != nil {
				snapshot.Revision, snapshot.Board = prior.Revision, prior.Board
			}
			if c.Revision != snapshot.Revision+1 {
				return DismissalResult{}, companyConflict()
			}
			previous[seat.Room] = c
			room, err := scanRoom(tx.QueryRowContext(ctx, "SELECT "+roomSelectCols+" FROM rooms r WHERE r.slug=?", seat.Room))
			if err != nil {
				return DismissalResult{}, err
			}
			msg, err := appendFeedNotice(ctx, tx, &room, change.Notice, "", time.Now().UTC())
			if err != nil {
				return DismissalResult{}, err
			}
			actor := domain.Member{MemberID: "human_" + seat.Room, DisplayName: "Workspace owner", IsHuman: true}
			if _, err = tx.ExecContext(ctx, "UPDATE company_rooms SET board=?,revision=? WHERE room_slug=?", string(c.Board), c.Revision, seat.Room); err != nil {
				return DismissalResult{}, err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO company_events(room_slug,revision,seq,actor,action,task) VALUES(?,?,?,?,?,'')", seat.Room, c.Revision, msg.Seq, actor.MemberID, string(c.Action)); err != nil {
				return DismissalResult{}, err
			}
			if err = recordMilestone(ctx, tx, seat.Room, actor, c, msg.Seq); err != nil {
				return DismissalResult{}, err
			}
			if err = syncDismissalTasks(ctx, tx, seat.Room, snapshot.Board, c); err != nil {
				return DismissalResult{}, err
			}
			out.Notices = append(out.Notices, DismissalNotice{Message: *msg, Revision: c.Revision})
			out.Deliveries = append(out.Deliveries, c.ChangedDeliveries...)
			out.Roadmaps = append(out.Roadmaps, c.ChangedRoadmaps...)
		}
		// Do not silently fall back to an offline placeholder when a role is still occupied.
		if _, err = tx.ExecContext(ctx, "UPDATE members SET removed=1,status='offline',auto_wake=0,mcp_session_id='' WHERE member_id=? AND room_slug=?", seat.MemberID, seat.Room); err != nil {
			return DismissalResult{}, seatInUse(err)
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_seats WHERE member_id=?", seat.MemberID); err != nil {
			return DismissalResult{}, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM prepared_work WHERE project=? AND (json_extract(brief,'$.member_id')=? OR json_extract(brief,'$.worker')=?)", seat.Room, seat.MemberID, seat.MemberID); err != nil {
			return DismissalResult{}, err
		}
		out.Detached = append(out.Detached, seat)
	}
	if invitation != "" {
		if err = revokeInvitation(ctx, tx, invitation); err != nil {
			return DismissalResult{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return DismissalResult{}, err
	}
	return out, nil
}

func syncDismissalTasks(ctx context.Context, tx *sql.Tx, room string, before json.RawMessage, c *domain.CompanyCommit) error {
	old, err := parseDeliveries(before)
	if err != nil {
		return err
	}
	current, err := parseDeliveries(c.Board)
	if err != nil {
		return err
	}
	for i, job := range old {
		if i >= len(current) || current[i].ID != job.ID {
			return companyConflict()
		}
		next := current[i]
		if job.State != next.State || job.Version != next.Version {
			link := &domain.CompanyCommit{ID: job.ID, Board: c.Board, Action: c.Action}
			if err := updateTaskLinks(ctx, tx, room, link); err != nil {
				return err
			}
			c.ChangedRoadmaps = append(c.ChangedRoadmaps, link.ChangedRoadmaps...)
		}
		if job.State != "review" || job.Reviewer == next.Reviewer {
			continue
		}
		ids, err := tx.QueryContext(ctx, `UPDATE questions SET status='cancelled',answered_at=? WHERE status='open' AND id IN
 (SELECT question_id FROM delivery_cards WHERE project=? AND task=? AND version=?) RETURNING id`, formatTime(time.Now().UTC()), room, job.ID, job.Version)
		if err != nil {
			return err
		}
		for ids.Next() {
			var id string
			if err = ids.Scan(&id); err != nil {
				ids.Close()
				return err
			}
			c.ChangedDeliveries = append(c.ChangedDeliveries, id)
		}
		ids.Close()
		if err = ids.Err(); err != nil {
			return err
		}
	}
	return nil
}
