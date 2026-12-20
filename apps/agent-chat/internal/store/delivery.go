package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const deliverySchema = `
CREATE TABLE IF NOT EXISTS delivery_cards (
 question_id TEXT PRIMARY KEY REFERENCES questions(id) ON DELETE CASCADE,
 project TEXT NOT NULL,
 task TEXT NOT NULL,
 version INTEGER NOT NULL,
 snapshot TEXT NOT NULL,
 review TEXT NOT NULL DEFAULT '',
 local_merge TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS delivery_card_task ON delivery_cards(project,task,version);
CREATE TABLE IF NOT EXISTS delivery_requests (
 question_id TEXT NOT NULL REFERENCES delivery_cards(question_id) ON DELETE CASCADE,
 request_id TEXT NOT NULL,
 actor TEXT NOT NULL,
 digest TEXT NOT NULL,
 PRIMARY KEY(question_id,request_id)
);`

func deliveryQuestion(in domain.AskUserInput, c domain.DeliveryCard) domain.AskUserInput {
	in.Kind = domain.QuestionKindApproval
	in.Title = "Delivery review and local merge"
	in.Description = "The assigned supervisor reviews the delivery. The owner decides local merge permission separately. No Git operation runs."
	in.Questions = []domain.QuestionItemInput{
		{ID: "review", Kind: domain.QuestionKindApproval, Prompt: "Accept this delivery?", Options: []domain.QuestionOption{
			{ID: "accept", Label: "Accept"}, {ID: "return", Label: "Return for changes"}, {ID: "defer", Label: "Decide later"},
		}},
		{ID: "merge", Kind: domain.QuestionKindApproval, Prompt: "Authorize a local merge?", Options: []domain.QuestionOption{
			{ID: "allow", Label: "Allow"}, {ID: "deny", Label: "Do not allow"}, {ID: "defer", Label: "Decide later"},
		}},
	}
	// The discussion may have a wider audience than the project.
	switch {
	case peerSignoff(c):
		in.Title = "Peer review and local merge"
		in.Description = "Independent peers decide acceptance in Work. Vote there or use company_action with op=vote. A chat reply does not count. Only the owner can allow a local merge. No Git operation runs."
		in.Questions = in.Questions[1:]
	case c.Reviewer == "human_"+c.Project:
		in.Description = "The workspace owner decides acceptance and local merge permission separately. No Git operation runs."
	case c.ReviewPolicy != nil && c.ReviewPolicy.Mode == "cross_review" && (c.ReviewPolicy.Required > 1 || len(c.ReviewPolicy.Reviewers) > 0 || len(c.ReviewVotes) > 0):
		in.Description = "Independent reviewers vote in Work. The supervisor signs after the ballot. The owner decides local merge permission separately. No Git operation runs."
	}
	return in
}

func staleDelivery() error {
	return domain.NewError(domain.ErrDeliveryChanged, "Delivery or decision changed. Refresh the card and check the latest evidence.", "")
}
func deliveryForbidden() error {
	return domain.NewError(domain.ErrPermissionDenied, "This decision requires the assigned reviewer or the workspace owner.", "")
}

type workDelivery struct {
	domain.PeerReview
	ID, Title, State, Worker, Reviewer, Acceptance, Result, Evidence, Department string
	Version                                                                      int
}

func parseDeliveries(raw []byte) ([]workDelivery, error) {
	var board struct {
		Jobs        []workDelivery
		Departments []struct{ ID, Lead string }
	}
	if err := json.Unmarshal(raw, &board); err != nil {
		return nil, err
	}
	leads := make(map[string]string, len(board.Departments))
	for _, d := range board.Departments {
		leads[d.ID] = d.Lead
	}
	for i := range board.Jobs {
		j := &board.Jobs[i]
		if j.Reviewer == "" && j.State == "review" {
			j.Reviewer = leads[j.Department]
		}
	}
	return board.Jobs, nil
}

func lookupJob(raw []byte, task string) (workDelivery, error) {
	jobs, err := parseDeliveries(raw)
	if err != nil {
		return workDelivery{}, err
	}
	for _, j := range jobs {
		if j.ID == task {
			return j, nil
		}
	}
	return workDelivery{}, staleDelivery()
}

func peerSignoff(c domain.DeliveryCard) bool {
	return c.ReviewPolicy.PeerSignoff(c.Reviewer, c.Project)
}

func bindJob(c domain.DeliveryCard, slug string, opened int64, j workDelivery) domain.DeliveryCard {
	c.ProjectOpening = opened
	c.Task, c.Project, c.Title, c.Version, c.CurrentVersion, c.State = j.ID, slug, j.Title, j.Version, j.Version, j.State
	c.Worker, c.Reviewer, c.Acceptance, c.Result, c.Evidence = j.Worker, j.Reviewer, j.Acceptance, j.Result, j.Evidence
	c.PeerReview = j.PeerReview
	// Votes change during review. Only the policy belongs to the immutable submission.
	j.PeerReview = domain.PeerReview{ReviewPolicy: j.ReviewPolicy}
	identity, _ := json.Marshal([]any{c.Server, slug, opened, j})
	c.Fingerprint = domain.KeyHash(string(identity))
	return c
}

// Include the immutable opening event to distinguish a project deleted and recreated at the same slug.
func deliverySnapshot(ctx context.Context, db historyReader, slug, task string) (domain.DeliveryCard, error) {
	var c domain.DeliveryCard
	var board string
	var opened int64
	err := db.QueryRowContext(ctx, `SELECT r.server_id,r.title,b.board,m.id FROM company_rooms b JOIN rooms r ON r.slug=b.room_slug
 JOIN company_events e ON e.room_slug=b.room_slug AND e.revision=1 JOIN messages m ON m.room_slug=e.room_slug AND m.seq=e.seq
 WHERE r.slug=? AND r.archived=0 AND r.channel_type NOT IN ('announcement','roadmap')`, slug).Scan(&c.Server, &c.ProjectTitle, &board, &opened)
	if errors.Is(err, sql.ErrNoRows) {
		return c, staleDelivery()
	}
	if err != nil {
		return c, err
	}
	j, err := lookupJob([]byte(board), task)
	if err != nil {
		return c, err
	}
	c = bindJob(c, slug, opened, j)
	for id, dest := range map[string]*string{j.Worker: &c.WorkerName, j.Reviewer: &c.ReviewerName} {
		if id == domain.PeerPanel {
			continue
		}
		if id == "human_"+slug {
			*dest = "Workspace owner"
			continue
		}
		if id == "" {
			continue
		}
		if err := db.QueryRowContext(ctx, "SELECT display_name FROM members WHERE member_id=? AND room_slug=? AND removed=0", id, slug).Scan(dest); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return c, err
		}
	}
	if peerSignoff(c) {
		c.ReviewerName = "Independent peers"
	}
	return c, nil
}

func maySeeDelivery(ctx context.Context, db historyReader, chat, project string) (string, error) {
	var server string
	var from, to domain.Room
	err := db.QueryRowContext(ctx, `SELECT a.server_id,a.min_role,p.min_role,a.channel_type,p.channel_type
 FROM rooms a JOIN rooms p ON p.server_id=a.server_id WHERE a.slug=? AND p.slug=? AND a.archived=0 AND p.archived=0
 AND NOT EXISTS(SELECT 1 FROM company_feeds WHERE destination IN (a.slug,p.slug))`, chat, project).Scan(&server, &from.MinRole, &to.MinRole, &from.ChannelType, &to.ChannelType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", deliveryForbidden()
	}
	if err != nil {
		return "", err
	}
	if from.ChannelType == "announcement" || from.ChannelType == "roadmap" || to.ChannelType == "announcement" || to.ChannelType == "roadmap" {
		return "", deliveryForbidden()
	}
	if a := domain.Scope(ctx); a != nil {
		for slug, floor := range map[string]string{chat: from.MinRole, project: to.MinRole} {
			var valid bool
			err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_seats s JOIN workspace_access a ON a.id=s.access_id
    JOIN members m ON m.room_slug=s.room_slug AND m.member_id=s.member_id WHERE a.id=? AND a.digest=? AND a.role=? AND a.server_id=?
    AND s.room_slug=? AND s.member_id=? AND m.removed=0)`, a.ID, a.Digest, a.Role, server, slug, a.Seats[slug]).Scan(&valid)
			if err != nil {
				return "", err
			}
			if !valid || domain.Rank(a.Role) < domain.Rank(floor) {
				return "", deliveryForbidden()
			}
		}
		return a.Seats[project], nil
	}
	return "human_" + project, nil
}

func prepareDeliveryCard(ctx context.Context, tx *sql.Tx, chat, member, qid string, ref domain.DeliveryRef) (domain.DeliveryCard, error) {
	var empty domain.DeliveryCard
	actor, err := maySeeDelivery(ctx, tx, chat, ref.Project)
	if err != nil {
		return empty, err
	}
	c, err := deliverySnapshot(ctx, tx, ref.Project, ref.Task)
	if err != nil {
		return empty, err
	}
	if c.State != "review" || c.DeliveryRef != ref || c.Worker == "" || c.Reviewer == "" || c.Worker == c.Reviewer || c.Result == "" || c.Evidence == "" {
		return empty, staleDelivery()
	}
	if a := domain.Scope(ctx); a != nil {
		if member != a.Seats[chat] || actor != c.Worker && actor != c.Reviewer {
			return empty, deliveryForbidden()
		}
	} else if member != "human_"+chat {
		return empty, deliveryForbidden()
	}
	c.QuestionID, c.Chat = qid, chat
	return c, nil
}

func createDeliveryCard(ctx context.Context, tx *sql.Tx, c domain.DeliveryCard) error {
	ref, qid := c.DeliveryRef, c.QuestionID
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	// Retire an unreachable request before replacing it. Restoring its channel must never create a second live card.
	_, err = tx.ExecContext(ctx, `UPDATE questions SET status='cancelled',answered_at=?
 WHERE status='open' AND id IN (
 SELECT d.question_id FROM delivery_cards d JOIN questions q ON q.id=d.question_id
 JOIN rooms r ON r.slug=q.room_slug JOIN messages m ON m.room_slug=q.room_slug AND m.seq=q.message_seq
 WHERE d.project=? AND d.task=? AND d.version=? AND json_extract(d.snapshot,'$.fingerprint')=?
 AND (r.archived=1 OR r.channel_type IN ('announcement','roadmap') OR m.history_cleared<>0))`,
		formatTime(time.Now().UTC()), ref.Project, ref.Task, ref.Version, ref.Fingerprint)
	if err != nil {
		return err
	}
	var duplicate bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_cards d JOIN questions q ON q.id=d.question_id
 WHERE d.project=? AND d.task=? AND d.version=? AND q.status='open' AND json_extract(d.snapshot,'$.fingerprint')=?)`, ref.Project, ref.Task, ref.Version, ref.Fingerprint).Scan(&duplicate)
	if err != nil {
		return err
	}
	if duplicate {
		return badInput("This version already has an open approval card.")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO delivery_cards(question_id,project,task,version,snapshot) VALUES(?,?,?,?,?)", qid, c.Project, c.Task, c.Version, string(data))
	return err
}

func readDelivery(ctx context.Context, db historyReader, chat, qid string) (domain.DeliveryCard, string, error) {
	var c domain.DeliveryCard
	var raw, review, merge, status string
	var messageSeq int64
	err := db.QueryRowContext(ctx, `SELECT d.snapshot,d.review,d.local_merge,q.status,q.message_seq FROM delivery_cards d JOIN questions q ON q.id=d.question_id
 JOIN messages m ON m.room_slug=q.room_slug AND m.seq=q.message_seq WHERE d.question_id=? AND q.room_slug=? AND m.history_cleared=0`, qid, chat).Scan(&raw, &review, &merge, &status, &messageSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return c, "", deliveryForbidden()
	}
	if err != nil {
		return c, "", err
	}
	if err = json.Unmarshal([]byte(raw), &c); err != nil {
		return c, "", err
	}
	c.MessageSeq = messageSeq
	actor, err := maySeeDelivery(ctx, db, chat, c.Project)
	if err != nil {
		return domain.DeliveryCard{}, "", err
	}
	live, err := deliverySnapshot(ctx, db, c.Project, c.Task)
	if err != nil {
		return domain.DeliveryCard{}, "", err
	}
	return completeDelivery(ctx, c, live, actor, status, review, merge)
}

func completeDelivery(ctx context.Context, c, live domain.DeliveryCard, actor, status, review, merge string) (domain.DeliveryCard, string, error) {
	if review != "" {
		if err := json.Unmarshal([]byte(review), &c.Review); err != nil {
			return c, "", err
		}
	}
	if merge != "" {
		if err := json.Unmarshal([]byte(merge), &c.Merge); err != nil {
			return c, "", err
		}
	}
	if live.ProjectOpening != c.ProjectOpening || live.Server != c.Server {
		return domain.DeliveryCard{}, "", staleDelivery()
	}
	if live.DeliveryRef == c.DeliveryRef || (c.Review != nil && live.Version == c.Review.Version) {
		c.PeerReview = live.PeerReview
	}
	c.CurrentVersion, c.State = live.Version, live.State
	c.Closed = status != "open"
	c.Stale = live.DeliveryRef != c.DeliveryRef || live.State != "review"
	if c.Review != nil && c.Review.Decision == "accept" && live.State == "accepted" && live.Version == c.Version+1 && live.Worker == c.Worker && live.Result == c.Result && live.Evidence == c.Evidence {
		c.Stale = false
	}
	if c.Review != nil && c.Review.Actor != c.Reviewer && peerSignoff(c) && c.ReviewPolicy.Required == 1 {
		c.ReviewerName = c.Review.ActorName
		if c.ReviewerName == "" {
			c.ReviewerName = "Independent peers"
		}
	}
	if c.Closed && status == "cancelled" {
		c.Stale = true
	}
	if c.Stale && c.Merge != nil && c.Merge.Decision == "allow" {
		c.Merge.Decision = "expired"
	}
	scope := domain.Scope(ctx)
	owner := scope == nil
	if peerSignoff(c) && (c.Review == nil || c.ReviewPolicy.Required > 1) {
		c.ReviewerName = "Independent peers"
	}
	c.CanReview = !peerSignoff(c) && !c.Closed && !c.Stale && live.State == "review" && actor == c.Reviewer && actor != c.Worker && (owner || scope.May(domain.WorkReview))
	c.CanMerge = !c.Closed && !c.Stale && owner && (c.Merge == nil || c.Merge.Decision == "defer")
	return c, actor, nil
}

func (s *Store) Delivery(ctx context.Context, chat, qid string) (domain.DeliveryCard, error) {
	c, _, err := readDelivery(ctx, s.reader, chat, qid)
	return c, err
}

func (s *Store) DeliveryReplay(ctx context.Context, w domain.DeliveryWrite) (domain.DeliveryCard, bool, error) {
	c, actor, err := readDelivery(ctx, s.reader, w.Chat, w.QuestionID)
	if err != nil {
		return c, false, err
	}
	var who, digest string
	err = s.reader.QueryRowContext(ctx, "SELECT actor,digest FROM delivery_requests WHERE question_id=? AND request_id=?", w.QuestionID, w.Decision.RequestID).Scan(&who, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if actor != who || decisionDigest(w.Decision) != digest {
		return c, false, staleDelivery()
	}
	c, _, err = readDelivery(ctx, s.reader, w.Chat, w.QuestionID)
	c.Reused = true
	return c, true, err
}

func decisionDigest(d domain.DeliveryDecision) string {
	body, _ := json.Marshal(d)
	return domain.KeyHash(string(body))
}

func recordDelivery(ctx context.Context, tx *sql.Tx, w domain.DeliveryWrite, actor string, commit *domain.CompanyCommit, seq int64) error {
	c, expected, err := readDelivery(ctx, tx, w.Chat, w.QuestionID)
	if err != nil {
		return err
	}
	d := w.Decision
	if expected != actor || d.DeliveryRef != c.DeliveryRef || c.Closed || c.Stale {
		return staleDelivery()
	}
	if len(d.RequestID) < 8 || len(d.RequestID) > 100 || strings.TrimSpace(d.RequestID) != d.RequestID || strings.HasPrefix(d.RequestID, "board-") {
		return badInput("Supply a stable request ID.")
	}
	if d.Merge == "" && d.Review == "" {
		return badInput("Select at least one decision.")
	}
	if d.Merge != "" && !c.CanMerge || d.Review != "" && !c.CanReview {
		return deliveryForbidden()
	}
	if d.Merge != "" && d.Merge != "allow" && d.Merge != "deny" && d.Merge != "defer" {
		return badInput("Invalid local merge decision.")
	}
	if d.Review != "" && d.Review != "accept" && d.Review != "return" && d.Review != "defer" {
		return badInput("Invalid review decision.")
	}
	if d.Review == "return" && d.Merge == "allow" {
		return badInput("Do not allow a merge when requesting changes.")
	}
	at := formatTime(time.Now().UTC())
	receipt := domain.DecisionReceipt{Actor: actor, At: at, RequestID: d.RequestID, Version: c.Version}
	if d.Merge != "" {
		v := receipt
		v.Decision = d.Merge
		c.Merge = &v
	}
	if d.Review != "" {
		v := receipt
		v.Decision = d.Review
		c.Review = &v
	}
	if commit != nil {
		if d.Review != "accept" && d.Review != "return" || commit.ID != c.Task {
			return staleDelivery()
		}
		result, err := lookupJob(commit.Board, c.Task)
		if err != nil || result.Version != c.Version+1 || d.Review == "accept" && result.State != "accepted" || d.Review == "return" && result.State != "queued" {
			return staleDelivery()
		}
		c.Review.Version, c.Review.Revision, c.Review.Seq = result.Version, commit.Revision, seq
		c.Review.Note, c.Review.Evidence = strings.TrimSpace(d.Note), strings.TrimSpace(d.Evidence)
	} else if d.Review == "accept" || d.Review == "return" {
		return badInput("The board must commit this review.")
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO delivery_requests(question_id,request_id,actor,digest) VALUES(?,?,?,?)", w.QuestionID, d.RequestID, actor, decisionDigest(d))
	if err != nil {
		return staleDelivery()
	}
	return saveDecision(ctx, tx, w.QuestionID, c.Review, c.Merge)
}

func saveDecision(ctx context.Context, tx *sql.Tx, id string, review, merge *domain.DecisionReceipt) error {
	at := formatTime(time.Now().UTC())
	if merge == nil {
		var prior string
		if err := tx.QueryRowContext(ctx, "SELECT local_merge FROM delivery_cards WHERE question_id=?", id).Scan(&prior); err != nil {
			return err
		}
		if prior != "" {
			if err := json.Unmarshal([]byte(prior), &merge); err != nil {
				return err
			}
		}
	}
	if review != nil && review.Decision == "return" && merge != nil && merge.Decision == "allow" {
		merge.Decision = "expired"
		merge.ExpiredAt = at
	}
	encode := func(v *domain.DecisionReceipt) string {
		if v == nil {
			return ""
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	_, err := tx.ExecContext(ctx, "UPDATE delivery_cards SET review=?,local_merge=? WHERE question_id=?", encode(review), encode(merge), id)
	if err != nil {
		return err
	}
	done := review != nil && review.Decision != "defer" && (review.Decision == "return" || merge != nil && merge.Decision != "defer")
	if done {
		if _, err = tx.ExecContext(ctx, `UPDATE questions SET status='answered',answered_at=?,
 answered_by=coalesce((SELECT display_name FROM members WHERE member_id=?), 'Reviewer') WHERE id=? AND status='open'`, at, review.Actor, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE rooms SET updated_at=? WHERE slug=(SELECT room_slug FROM questions WHERE id=?)", at, id)
	return err
}

func (s *Store) RecordDeliveryChoice(ctx context.Context, w domain.DeliveryWrite) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	actor, err := maySeeDelivery(ctx, tx, w.Chat, w.Decision.Project)
	if err != nil {
		return err
	}
	if err = recordDelivery(ctx, tx, w, actor, nil, 0); err != nil {
		return err
	}
	return tx.Commit()
}

// Board actions and delivery cards share a single review transition and receipt.
func syncDeliveryCommit(ctx context.Context, tx *sql.Tx, slug, actor string, commit *domain.CompanyCommit, seq int64) error {
	if commit.Delivery != nil {
		if commit.Delivery.Decision.Project != slug {
			return staleDelivery()
		}
		if err := recordDelivery(ctx, tx, *commit.Delivery, actor, commit, seq); err != nil {
			return err
		}
		commit.ChangedDeliveries = append(commit.ChangedDeliveries, commit.Delivery.QuestionID)
		return nil
	}
	var action struct {
		Op, ID, Note, Evidence string
		Version                int
	}
	if err := json.Unmarshal(commit.Action, &action); err != nil {
		return err
	}
	if action.ID != "" && action.Op == "vote" {
		var active string
		err := tx.QueryRowContext(ctx, `SELECT d.question_id FROM delivery_cards d JOIN questions q ON q.id=d.question_id
 WHERE d.project=? AND d.task=? AND d.version=? AND q.status='open' ORDER BY q.rowid DESC LIMIT 1`, slug, action.ID, action.Version).Scan(&active)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		commit.ChangedDeliveries = append(commit.ChangedDeliveries, active)
		return nil
	}
	if action.ID == "" || action.Op != "accept" && action.Op != "return" && action.Op != "cancel" && action.Op != "revise" {
		return nil
	}
	var id, raw string
	err := tx.QueryRowContext(ctx, `SELECT d.question_id,d.snapshot FROM delivery_cards d JOIN questions q ON q.id=d.question_id
 WHERE d.project=? AND d.task=? AND d.version=? AND q.status='open' ORDER BY q.rowid DESC LIMIT 1`, slug, action.ID, action.Version).Scan(&id, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var snapshot domain.DeliveryCard
	if err = json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return err
	}
	if action.Op == "accept" || action.Op == "return" {
		// The normal board policy has already verified the reviewer. A chat grant is not needed to review on the board.
		current, err := deliverySnapshot(ctx, tx, slug, action.ID)
		if err != nil {
			return err
		}
		if current.ProjectOpening != snapshot.ProjectOpening {
			return nil
		}
		if commit.PeerSigner != "" {
			if !peerSignoff(current) || actor == snapshot.Worker {
				return staleDelivery()
			}
			actor = commit.PeerSigner
		}
		if current.DeliveryRef != snapshot.DeliveryRef || (commit.PeerSigner == "" && actor != snapshot.Reviewer) || actor == snapshot.Worker {
			return staleDelivery()
		}
		receipt := domain.DecisionReceipt{Decision: action.Op, Actor: actor, At: formatTime(time.Now().UTC()), RequestID: fmt.Sprintf("board-%d", commit.Revision), Version: action.Version + 1, Revision: commit.Revision, Seq: seq, Evidence: strings.TrimSpace(action.Evidence), Note: strings.TrimSpace(action.Note)}
		if commit.PeerSigner != "" {
			for _, member := range commit.Roster {
				if member.MemberID == actor {
					receipt.ActorName = member.DisplayName
					break
				}
			}
		}
		if err := saveDecision(ctx, tx, id, &receipt, nil); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE questions SET status='cancelled',answered_at=? WHERE id=? AND status='open'", formatTime(time.Now().UTC()), id); err != nil {
			return err
		}
	}
	commit.ChangedDeliveries = append(commit.ChangedDeliveries, id)
	return nil
}

// Read the board once and check cross-channel access once per discussion.
func (s *Store) DeliveryBoard(ctx context.Context, slug string, raw json.RawMessage) (map[string]domain.DeliveryCard, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	jobs, err := parseDeliveries(raw)
	if err != nil {
		return nil, err
	}
	var meta domain.DeliveryCard
	var opened int64
	if err := s.reader.QueryRowContext(ctx, `SELECT r.server_id,r.title,m.id FROM rooms r
 JOIN company_events e ON e.room_slug=r.slug AND e.revision=1 JOIN messages m ON m.room_slug=e.room_slug AND m.seq=e.seq
 WHERE r.slug=? AND r.archived=0`, slug).Scan(&meta.Server, &meta.ProjectTitle, &opened); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	names := map[string]string{}
	people, err := s.reader.QueryContext(ctx, "SELECT member_id,display_name FROM members WHERE room_slug=? AND removed=0", slug)
	if err != nil {
		return nil, err
	}
	for people.Next() {
		var id, name string
		if err := people.Scan(&id, &name); err != nil {
			people.Close()
			return nil, err
		}
		names[id] = name
	}
	people.Close()
	if err := people.Err(); err != nil {
		return nil, err
	}
	names["human_"+slug] = "Workspace owner"
	rows, err := s.reader.QueryContext(ctx, `SELECT d.task,q.room_slug,q.message_seq,q.status,d.snapshot,d.review,d.local_merge
 FROM delivery_cards d JOIN questions q ON q.id=d.question_id JOIN messages m ON m.room_slug=q.room_slug AND m.seq=q.message_seq
 WHERE d.project=? AND q.status<>'cancelled' AND m.history_cleared=0 ORDER BY q.rowid`, slug)
	if err != nil {
		return nil, err
	}
	type link struct {
		chat, status, snapshot, review, merge string
		seq                                   int64
	}
	latest := map[string]link{}
	for rows.Next() {
		var id string
		var l link
		if err := rows.Scan(&id, &l.chat, &l.seq, &l.status, &l.snapshot, &l.review, &l.merge); err != nil {
			rows.Close()
			return nil, err
		}
		latest[id] = l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	grants := map[string]string{}
	cards := map[string]domain.DeliveryCard{}
	for _, j := range jobs {
		item, linked := latest[j.ID]
		if !linked && j.State != "review" {
			continue
		}
		live := bindJob(meta, slug, opened, j)
		if linked {
			actor, ok := grants[item.chat]
			if !ok {
				actor, err = maySeeDelivery(ctx, s.reader, item.chat, slug)
				if err != nil {
					if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrPermissionDenied {
						return nil, err
					}
					actor = ""
				}
				grants[item.chat] = actor
			}
			if actor != "" {
				var c domain.DeliveryCard
				if err := json.Unmarshal([]byte(item.snapshot), &c); err != nil {
					return nil, err
				}
				c.MessageSeq = item.seq
				if c.ProjectOpening == opened && c.Server == meta.Server {
					resolved, _, err := completeDelivery(ctx, c, live, actor, item.status, item.review, item.merge)
					if err != nil {
						return nil, err
					}
					if c.Version == j.Version || resolved.Review != nil && resolved.Review.Version == j.Version {
						cards[j.ID] = resolved
						continue
					}
				}
			}
		}
		if j.State == "review" {
			live.WorkerName, live.ReviewerName = names[j.Worker], names[j.Reviewer]
			if peerSignoff(live) {
				live.ReviewerName = "Independent peers"
			}
			cards[j.ID] = live
		}
	}
	return cards, nil
}
