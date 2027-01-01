package hub

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/installer"
)

//go:embed policy
var roomPolicy embed.FS

type companyChange struct {
	PeerDecision *struct {
		Revision                           int64
		Version                            int
		Decision, Reviewer, Evidence, Note string
	} `json:"peerDecision,omitempty"`
	NextClaim   *domain.ClaimHint `json:"nextClaim,omitempty"`
	Inbox       json.RawMessage   `json:"inbox"`
	Dispatch    json.RawMessage   `json:"dispatch"`
	ID          string            `json:"id"`
	Reused      bool              `json:"reused"`
	StopReceipt bool              `json:"stopReceipt"`
	Decision    bool              `json:"decision"`
	Board       json.RawMessage   `json:"board"`
	Revision    int64             `json:"revision"`
	Message     string            `json:"message"`
	Targets     []string          `json:"targets"`
	Error       string            `json:"error"`
}

// Run only the controller bundled at build time. Room data travels as encoded JSON.
func applyCompanyPolicy(ctx context.Context, input any) (companyChange, error) {
	var result companyChange
	bundle, err := roomPolicy.ReadFile("policy/company.cjs")
	if err != nil {
		return result, fmt.Errorf("missing company policy, run npm run company:build")
	}
	data, err := json.Marshal(input)
	if err != nil {
		return result, err
	}
	child, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	node, err := installer.PolicyRuntime()
	if err != nil {
		return result, fmt.Errorf("locate company runtime: %w", err)
	}
	cmd := exec.CommandContext(child, node, "--input-type=commonjs", "-")
	hideWindowAttr(cmd)
	cmd.Env = []string{}
	for _, k := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "LANG", "HOME", "USERPROFILE"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	var code bytes.Buffer
	code.WriteString("globalThis.companyRequest = JSON.parse(Buffer.from('")
	code.WriteString(base64.StdEncoding.EncodeToString(data))
	code.WriteString("','base64').toString('utf8'));\n")
	code.Write(bundle)
	cmd.Stdin = &code
	out, err := cmd.Output()
	if err != nil {
		return result, fmt.Errorf("company policy engine unavailable, verify Node 24 and the bundled build: %w", err)
	}
	if err = json.Unmarshal(out, &result); err != nil {
		return result, err
	}
	if result.Error != "" {
		return result, domain.NewError(domain.ErrInvalidArgument, result.Error, "Refresh company_board before retrying.")
	}
	if len(result.Inbox) == 0 && (result.Revision <= 0 || len(result.Board) == 0 || (!result.Reused && result.Message == "")) {
		return result, fmt.Errorf("invalid controller output")
	}
	return result, nil
}

// Keep the controller journals in SQLite and return compact assignment data. An invitation below
// Lead also loses the usage other workers reported, the same limit Usage applies.
func publicCompany(ctx context.Context, slug string, view domain.CompanyView) (domain.CompanyView, error) {
	if len(view.Board) == 0 {
		return view, nil
	}
	a := domain.Scope(ctx)
	own := a != nil && a.Role != "lead"
	var board map[string]json.RawMessage
	if err := json.Unmarshal(view.Board, &board); err != nil {
		return domain.CompanyView{}, err
	}
	var jobs []map[string]json.RawMessage
	if err := json.Unmarshal(board["jobs"], &jobs); err != nil {
		return domain.CompanyView{}, err
	}
	var tasks taskBoard
	if err := json.Unmarshal(board["jobs"], &tasks.Jobs); err != nil {
		return domain.CompanyView{}, err
	}
	managed := make(map[string]bool)
	if (a == nil || a.Writable[slug] && a.May(domain.WorkDispatch)) && len(board["departments"]) > 0 {
		if err := json.Unmarshal(board["departments"], &tasks.Departments); err != nil {
			return domain.CompanyView{}, err
		}
		for _, team := range tasks.Departments {
			if a != nil && team.Lead != "" && team.Lead == a.Seats[slug] {
				managed[team.ID] = true
			}
		}
	}
	holds := tasks.queueStatus()
	for i, job := range jobs {
		delete(job, "waiting_for")
		delete(job, "blocked_by")
		delete(job, "review_holds")
		delete(job, "duplicate_of")
		current := tasks.Jobs[i]
		if receipt := view.Receipt; receipt != nil && receipt.ID != "" && receipt.ID == current.ID {
			receipt.Version = current.Version
			receipt.GoalVersion = max(1, current.GoalVersion)
			receipt.State = current.State
		}
		hold := holds[current.ID]
		if len(hold.WaitingFor) > 0 {
			job["waiting_for"], _ = json.Marshal(hold.WaitingFor)
		}
		if hold.BlockedBy != "" {
			job["blocked_by"], _ = json.Marshal(hold.BlockedBy)
			if a == nil || managed[current.Department] {
				if reviews := tasks.reviewReservations(i); len(reviews) != 0 {
					job["review_holds"], _ = json.Marshal(reviews)
				}
			}
		}
		if hold.DuplicateOf != "" {
			job["duplicate_of"], _ = json.Marshal(hold.DuplicateOf)
		}
		delete(job, "run")
		delete(job, "dispatch")
		delete(job, "binding")
		delete(job, "review_bindings")
		if own {
			if current.Worker == a.Seats[slug] && current.State != "stopping" {
				var history []struct {
					Decision  string `json:"decision"`
					Criterion string `json:"criterion"`
					Evidence  string `json:"evidence"`
					Version   int    `json:"version"`
					Result    string `json:"result"`
				}
				if json.Unmarshal(job["review_history"], &history) == nil && len(history) > 0 && history[len(history)-1].Decision == "returned" {
					job["correction"], _ = json.Marshal(history[len(history)-1])
				}
			}
			delete(job, "review_history")
			if current.Worker != a.Seats[slug] {
				delete(job, "usage")
			}
		}
	}
	delete(board, "sessions")
	var goals []struct {
		Version int `json:"version"`
	}
	if data := board["goals"]; len(data) > 0 {
		if err := json.Unmarshal(data, &goals); err != nil {
			return domain.CompanyView{}, err
		}
	}
	version := 1
	if len(goals) > 0 {
		version = goals[len(goals)-1].Version
	}
	board["goal_version"], _ = json.Marshal(version)
	if own {
		delete(board, "goals")
	}
	board["jobs"], _ = json.Marshal(jobs)
	view.Board, _ = json.Marshal(board)
	return view, nil
}

func checkWorkChannel(room domain.Room) error {
	if room.ChannelType == "announcement" && room.Feed == nil {
		return domain.NewError(domain.ErrInvalidArgument, "Choose a project channel for Work.", "")
	}
	if room.ChannelType == "roadmap" {
		return domain.NewError(domain.ErrInvalidArgument, "Use the roadmap tools in this channel.", "")
	}
	if room.Feed != nil {
		return domain.NewError(domain.ErrInvalidArgument, "Open Work in the source channel.", room.Feed.Source)
	}
	return nil
}

func (s *Service) CompanyBoard(ctx context.Context, slug string) (domain.CompanyView, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return domain.CompanyView{}, err
	}
	if err = checkWorkChannel(room); err != nil {
		return domain.CompanyView{}, err
	}
	view, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return domain.CompanyView{}, err
	}
	if !room.Archived {
		view.Approvals, err = s.store.DeliveryBoard(ctx, room.Slug, view.Board)
		// Resume dispute checks left pending, for example across a Hub restart, and open a verdict
		// card missed between a commit and its creation. A failed card is retried on the next read.
		if bytes.Contains(view.Board, []byte(`"disputes"`)) {
			_ = s.ensureVerdictCards(room.Slug, view.Board)
			s.kickArena(room.Slug)
		}
	}
	if err != nil {
		return domain.CompanyView{}, err
	}
	return s.companyWithFollowUps(ctx, room.Slug, view)
}

func (s *Service) companyWithFollowUps(ctx context.Context, slug string, view domain.CompanyView) (domain.CompanyView, error) {
	if view.Revision > 0 {
		refs, err := s.store.FollowUps(ctx, slug, view.Revision)
		if err != nil {
			// A committed action must still return its receipt.
			if view.Receipt == nil {
				return domain.CompanyView{}, err
			}
		} else {
			view.FollowUps = refs
			open, e := s.store.OpenFollowUps(ctx, slug, view.Revision, "", "")
			if e != nil && view.Receipt == nil {
				return domain.CompanyView{}, e
			}
			if len(open) > 0 {
				view.Unanswered = map[string][]domain.OpenFollowUp{}
				for _, ref := range open {
					view.Unanswered[ref.Task] = append(view.Unanswered[ref.Task], ref)
				}
			}
		}
	}
	return publicCompany(ctx, slug, view)
}

// QuestionSeat checks the current live binding without touching presence or the read cursor.
func (s *Service) QuestionSeat(ctx context.Context, slug, id, session string) bool {
	if slug == "" || id == "" || session == "" {
		return false
	}
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil || roomHeld(room) || checkWorkChannel(room) != nil {
		return false
	}
	m, err := s.store.GetMember(ctx, room.Slug, id)
	if err != nil || m.Removed || m.Muted || m.IsHuman || m.Status == domain.StatusOffline || m.MCPSessionID != session {
		return false
	}
	if a := domain.Scope(ctx); a != nil {
		if a.Seats[room.Slug] != id || !a.Writable[room.Slug] {
			return false
		}
		fresh, err := s.ResolveAccess(ctx, a.Digest)
		return err == nil && fresh.Seats[room.Slug] == id && fresh.Writable[room.Slug] && fresh.CanWrite(room)
	}
	return true
}

// CompanyInbox returns only the next steps for the requesting MCP conversation.
func (s *Service) CompanyInbox(ctx context.Context, slug, id, session string) (json.RawMessage, error) {
	return s.readCompanyInbox(ctx, slug, id, session, applyCompanyPolicy, 2)
}

func (s *Service) readCompanyInbox(ctx context.Context, slug, id, session string, evaluate func(context.Context, any) (companyChange, error), retries int) (json.RawMessage, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err = checkWorkChannel(room); err != nil {
		return nil, err
	}
	access := domain.Scope(ctx)
	if room.Archived || session == "" || (access != nil && (!access.CanWrite(room) || access.Seats[room.Slug] != id)) {
		return nil, domain.NewError(domain.ErrInvalidArgument, "Join using your own writable room seat.", "")
	}
	view, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return nil, err
	}
	actor, err := s.store.GetMember(ctx, room.Slug, id)
	if err != nil {
		return nil, err
	}
	if actor.IsHuman || actor.Removed || actor.Muted {
		return nil, domain.NewError(domain.ErrInvalidArgument, "This seat cannot read the Work inbox.", "")
	}
	offline := actor.Status == domain.StatusOffline
	if offline && actor.StatusReason != domain.StatusReasonMCPDisconnected && actor.StatusReason != domain.StatusReasonStaleTimeout {
		return nil, domain.NewError(domain.ErrInvalidArgument, "This seat is offline.", "Wait for an explicit return to duty.")
	}
	if actor.MCPSessionID != session || offline {
		return nil, domain.NewError(domain.ErrInvalidArgument, "Rejoin the room from the current work session.", "Use join_room with the original invitation in this MCP session and verify the seat before retrying company_inbox. A CLI watch renews chat only.")
	}
	held := room.Paused || room.MaxAutoTurns > 0 && room.AutoTurnsUsed >= room.MaxAutoTurns
	// Evaluate previous votes against the current seats, including offline voters.
	roster, err := s.store.ListMembers(ctx, room.Slug, false)
	if err != nil {
		return nil, err
	}
	request := map[string]any{
		"inbox": true, "board": view.Board, "actor": id, "room": room.Slug, "leadSeats": view.LeadSeats,
		"workerOnly": access != nil && access.Role != "lead", "held": held, "roster": roster,
		"workRoles": view.WorkRoles, "invitedSeats": view.InvitedSeats, "reviewSeats": view.ReviewSeats,
	}
	if _, root, ok := arenaRoot(room); ok {
		request["worktreeRoot"] = filepath.ToSlash(root)
	}
	result, err := evaluate(ctx, request)
	if err != nil {
		return nil, err
	}
	if len(result.Inbox) == 0 {
		return nil, fmt.Errorf("missing company inbox")
	}
	if access != nil {
		fresh, err := s.ResolveAccess(ctx, access.Digest)
		if err != nil || fresh.Seats[room.Slug] != id || fresh.Role != access.Role || !fresh.Writable[room.Slug] {
			return nil, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
		}
	}
	snapshot, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return nil, err
	}
	current, err := s.store.GetMember(ctx, room.Slug, id)
	if err != nil {
		return nil, err
	}
	latest, err := s.store.GetRoom(ctx, room.Slug)
	if err != nil {
		return nil, err
	}
	nowHeld := latest.Paused || latest.MaxAutoTurns > 0 && latest.AutoTurnsUsed >= latest.MaxAutoTurns
	if current.MCPSessionID != session || current.Removed || current.Muted || current.Status == domain.StatusOffline || latest.Archived {
		return nil, domain.NewError(domain.ErrRoomMismatch, "The work seat changed. Rejoin the channel before reading the inbox.", "")
	}
	if snapshot.Revision != view.Revision || held != nowHeld {
		// A concurrent transition can finish while the controller prepares this read.
		if retries > 0 && ctx.Err() == nil {
			return s.readCompanyInbox(ctx, slug, id, session, evaluate, retries-1)
		}
		return nil, domain.NewError(domain.ErrRoomMismatch, "Work changed during the read. Check company_inbox again.", "")
	}
	inbox, err := s.withDeliveryReceipts(ctx, room.Slug, id, view.Board, result.Inbox)
	if err != nil {
		return nil, err
	}
	if !held && view.Revision > 0 {
		lessons, lookupErr := s.store.WorkLessons(ctx, room.Slug, id, session, view.Revision)
		reminders, noteErr := s.store.WorkNoteReminders(ctx, room.Slug, id, session, view.Revision)
		if lookupErr != nil || noteErr != nil || len(lessons) > 0 || len(reminders) > 0 {
			var body map[string]json.RawMessage
			if err = json.Unmarshal(inbox, &body); err != nil {
				return nil, err
			}
			if noteErr != nil {
				body["reminders_unavailable"] = json.RawMessage("true")
			} else if len(reminders) > 0 {
				body["work_log_due"], err = json.Marshal(reminders)
				if err != nil {
					return nil, err
				}
			}
			if lookupErr != nil {
				body["lessons_unavailable"] = json.RawMessage("true")
			} else if len(lessons) > 0 {
				body["prior_lessons"], err = json.Marshal(lessons)
				if err != nil {
					return nil, err
				}
			}
			inbox, err = json.Marshal(body)
			if err != nil {
				return nil, err
			}
		}
	}
	if !held && view.Revision > 0 {
		unanswered, e := s.store.OpenFollowUps(ctx, room.Slug, view.Revision, id, session)
		if e != nil || len(unanswered) > 0 {
			var body map[string]json.RawMessage
			if err = json.Unmarshal(inbox, &body); err != nil {
				return nil, err
			}
			if e != nil {
				body["follow_ups_unavailable"] = json.RawMessage("true")
			} else {
				if len(unanswered) > 12 {
					unanswered = unanswered[:12]
					body["more_unanswered_follow_ups"] = json.RawMessage("true")
				}
				if body["unanswered_follow_ups"], err = json.Marshal(unanswered); err != nil {
					return nil, err
				}
			}
			if inbox, err = json.Marshal(body); err != nil {
				return nil, err
			}
		}
	}
	questions, queryErr := s.store.RoomQuestions(ctx, room.Slug, id, session)
	if len(questions) > 0 || queryErr != nil {
		var body map[string]json.RawMessage
		if err = json.Unmarshal(inbox, &body); err != nil {
			return nil, err
		}
		if queryErr != nil {
			body["room_questions_unavailable"] = json.RawMessage("true")
		} else {
			if len(questions) > 12 {
				questions = questions[:12]
				body["more_room_questions"] = json.RawMessage("true")
			}
			body["room_questions"], err = json.Marshal(questions)
			if err != nil {
				return nil, err
			}
		}
		inbox, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
	}
	if current.LastReadSeq < latest.LatestSeq {
		refs, e := s.store.PendingMentions(ctx, room.Slug, id, session)
		if e != nil || len(refs) > 0 {
			var body map[string]json.RawMessage
			if err = json.Unmarshal(inbox, &body); err != nil {
				return nil, err
			}
			if e != nil {
				body["mentions_unavailable"] = json.RawMessage("true")
				return json.Marshal(body)
			}
			if len(refs) > 12 {
				refs = refs[:12]
				body["more_mentions"] = json.RawMessage("true")
			}
			body["pending_mentions"], err = json.Marshal(refs)
			if err != nil {
				return nil, err
			}
			inbox, err = json.Marshal(body)
		}
	}
	if err != nil || held || access == nil || !access.May(domain.WorkPlan) {
		return inbox, err
	}
	waiting, err := s.waitingWork(ctx, latest, view.Board, id)
	if err != nil {
		return nil, err
	}
	hints, err := s.store.LinkableTasks(ctx, room.Slug)
	if err != nil {
		return inbox, err
	}
	var next *domain.Continuation
	if access.May(domain.WorkDispatch) {
		if step, e := s.ContinueWork(ctx, room.Slug, id, session, false); e == nil && step.Action != "current" {
			next = &step
		}
	}
	if next == nil && len(hints) == 0 && len(waiting) == 0 {
		return inbox, nil
	}
	var payload map[string]json.RawMessage
	if err = json.Unmarshal(inbox, &payload); err != nil {
		return nil, err
	}
	if next != nil {
		if payload["continuation"], err = json.Marshal(next); err != nil {
			return nil, err
		}
	}
	if len(waiting) > 12 {
		waiting = waiting[:12]
		payload["more_waiting"] = json.RawMessage("true")
	}
	if len(waiting) > 0 {
		if payload["waiting"], err = json.Marshal(waiting); err != nil {
			return nil, err
		}
	}
	if len(hints) > 12 {
		hints = hints[:12]
	}
	if len(hints) > 0 {
		if payload["roadmap_sync_hint"], err = json.Marshal(hints); err != nil {
			return nil, err
		}
	}
	return json.Marshal(payload)
}

func (s *Service) actionView(ctx context.Context, slug string, view domain.CompanyView) (domain.CompanyView, error) {
	if view.Receipt != nil && strings.HasPrefix(view.Receipt.ID, "T") {
		// A committed action must still return its receipt if optional suggestions fail.
		if hints, err := s.store.LinkableTasks(ctx, slug); err == nil {
			for _, h := range hints {
				if h.Task.ID == view.Receipt.ID {
					view.RoadmapSyncHint = []domain.RoadmapSyncHint{h}
					break
				}
			}
		}
	}
	return s.companyWithFollowUps(ctx, slug, view)
}

func (s *Service) CompanyAction(ctx context.Context, slug, memberID, session string, owner bool, change json.RawMessage) (domain.CompanyView, error) {
	return s.companyAction(ctx, slug, memberID, session, owner, false, change, nil, nil, false)
}

func (s *Service) CompanyMemberAction(ctx context.Context, slug string, change json.RawMessage) (domain.CompanyView, error) {
	a := domain.Scope(ctx)
	if a == nil || a.Seats[slug] == "" {
		return domain.CompanyView{}, domain.NewError(domain.ErrInvalidArgument, "Use your own room invitation.", "")
	}
	return s.companyAction(ctx, slug, a.Seats[slug], "", false, true, change, nil, nil, false)
}

// runner marks an owner-side action recorded by the Hub's own arena runner; no API sets it.
func (s *Service) companyAction(ctx context.Context, slug, memberID, session string, owner, memberBoard bool, change json.RawMessage, source *domain.ChecklistSource, delivery *domain.DeliveryWrite, runner bool) (domain.CompanyView, error) {
	var empty domain.CompanyView
	if !json.Valid(change) || len(change) > 32*1024 || !bytes.HasPrefix(bytes.TrimSpace(change), []byte("{")) {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Supply an action up to 32 KiB", "")
	}
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return empty, err
	}
	if err = checkWorkChannel(room); err != nil {
		return empty, err
	}
	if room.Archived {
		return empty, domain.NewError(domain.ErrRoomPaused, "Restore this archived room before making changes.", "")
	}
	access := domain.Scope(ctx)
	if access != nil && (owner || access.Seats[room.Slug] != memberID || !access.CanWrite(room)) {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Use your own writable room seat.", "")
	}
	var origin struct {
		Op        string                `json:"op"`
		RequestID string                `json:"request_id"`
		Source    *domain.MessageSource `json:"message_source"`
		Topology  json.RawMessage       `json:"topology"`
	}
	if err = json.Unmarshal(change, &origin); err != nil {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Invalid action or chat reference.", "")
	}
	if origin.Source != nil {
		if origin.Op != "create" || runner || source != nil || delivery != nil || !owner && (access == nil || !access.May(domain.WorkPlan)) {
			return empty, domain.NewError(domain.ErrPermissionDenied, "Only the owner or a member whose access groups allow planning may create a task from chat.", "")
		}
		if err = s.store.CheckMessageSource(ctx, room.Slug, origin.Source); err != nil {
			return empty, err
		}
	}
	if owner && !runner {
		if err = arenaPreflight(room, change); err != nil {
			return empty, err
		}
	}
	if owner {
		memberID = "human_" + room.Slug
		if _, err := s.store.GetMember(ctx, room.Slug, memberID); err != nil {
			human, hErr := s.store.EnsureHumanMember(ctx, room.Slug, "Human")
			if hErr != nil {
				return empty, hErr
			}
			memberID = human.MemberID
		}
	}
	actor, err := s.store.GetMember(ctx, room.Slug, memberID)
	if err != nil {
		return empty, err
	}
	wrongSession := !owner && !memberBoard && (session == "" || session != actor.MCPSessionID)
	if actor.Removed || actor.IsHuman != owner || wrongSession || (!owner && (actor.Status == domain.StatusOffline || actor.Muted)) {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	for attempt := 0; attempt < 3; attempt++ {
		view, err := s.store.Company(ctx, room.Slug)
		if err != nil {
			return empty, err
		}
		members, err := s.store.ListMembers(ctx, room.Slug, false)
		if err != nil {
			return empty, err
		}
		if origin.Topology != nil {
			if err := checkTopologyAction(room, view, access, change); err != nil {
				return empty, err
			}
		}
		var prior json.RawMessage
		if source != nil && source.Prepared != nil {
			var snapshot taskBoard
			if err = json.Unmarshal(view.Board, &snapshot); err != nil {
				return empty, err
			}
			if !leadCanAssign(&snapshot, source.Prepared.WorkBrief) || max(1, len(snapshot.Goals)) != source.Prepared.GoalVersion {
				return empty, planProblem("The goal or reporting line changed.")
			}
			if conflict := reservedBy(&snapshot, source.Prepared.Writes); conflict != "" {
				return empty, planProblem("Work scope reserved by " + conflict + ".")
			}
			queue := inspectQueue(&snapshot, source.Prepared.MemberID, queueRoster(members), view.WorkRoles)
			if _, blocked := queue.before(&snapshot, *source.Prepared); blocked {
				return empty, planProblem("Check existing work before dispatching this plan.")
			}
		}
		if origin.Op == "follow_up" {
			prior, err = s.store.PreviousFollowUp(ctx, room.Slug, memberID, origin.RequestID, view.Revision)
			if err != nil {
				return empty, err
			}
		}
		result, err := applyCompanyPolicy(ctx, map[string]any{
			"previousFollowUp": prior,
			"room":             room.Slug, "actor": memberID, "human": owner, "runner": owner && runner,
			"lead": access != nil && access.Role == "lead", "workerOnly": access != nil && access.Role != "lead",
			"held":  room.Paused || room.MaxAutoTurns > 0 && room.AutoTurnsUsed >= room.MaxAutoTurns,
			"board": view.Board, "change": change, "messageSource": origin.Source, "roster": members, "leadSeats": view.LeadSeats, "invitedSeats": view.InvitedSeats,
			"workRoles": view.WorkRoles, "reviewSeats": view.ReviewSeats,
		})
		if err != nil {
			return empty, err
		}
		receipt := &domain.CompanyReceipt{ID: result.ID, Revision: result.Revision, Reused: result.Reused, NextClaim: result.NextClaim}
		if result.Reused {
			if err = s.store.CheckMessageSource(ctx, room.Slug, origin.Source); err != nil {
				return empty, err
			}
			if source != nil {
				if !s.StillAllowed(ctx, source.Room) {
					return empty, domain.NewError(domain.ErrMemberRemoved, "Checklist access changed.", "")
				}
				if err := s.store.VerifyTaskLink(ctx, *source, room.Slug, result.ID); err != nil {
					return empty, err
				}
			}
			if !s.StillAllowed(ctx, room.Slug) {
				return empty, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
			}
			seq, err := s.store.CompanyEventSeq(ctx, room.Slug, result.Revision)
			if err != nil {
				return empty, err
			}
			receipt.Seq = seq
			view.Receipt = receipt
			return s.actionView(ctx, room.Slug, view)
		}
		commit := &domain.CompanyCommit{
			RequireActiveChannel: origin.Topology != nil || origin.Op == "staff_assign",
			StaffAssignment:      origin.Op == "staff_assign",
			Delivery:             delivery, Source: source, MessageSource: origin.Source, ID: result.ID, Revision: result.Revision, Board: result.Board, Targets: result.Targets,
			Roster: members, Session: session, MemberBoard: memberBoard, Action: change, LeadSeats: view.LeadSeats,
			InvitedSeats: view.InvitedSeats, WorkRoles: view.WorkRoles,
		}
		if review := result.PeerDecision; review != nil {
			if origin.Op != "vote" || owner || review.Revision != result.Revision ||
				(review.Decision != "accepted" && review.Decision != "returned") || review.Reviewer == "" {
				return empty, fmt.Errorf("invalid peer review result")
			}
			op := "accept"
			if review.Decision == "returned" {
				op = "return"
			}
			// Downstream consumers use the actual outcome. Preserve the closing ballot separately.
			commit.PeerSigner = review.Reviewer
			commit.Action, err = json.Marshal(map[string]any{
				"op": op, "id": result.ID, "version": review.Version, "signer": review.Reviewer,
				"note": review.Note, "evidence": review.Evidence, "vote": change,
			})
			if err != nil {
				return empty, err
			}
		}
		// Only a successful policy transition may yield a stop receipt.
		control := &domain.PostControlOptions{
			SkipAutoTurnCount: true, BypassChatGuards: result.StopReceipt,
			SuppressBroadcastWake: true, SuppressWakeWhenPaused: true,
		}
		names := []string{}
		for _, id := range result.Targets {
			for _, m := range members {
				if m.MemberID == id {
					names = append(names, "@"+m.DisplayName)
				}
			}
		}
		body := strings.TrimSpace(strings.Join(names, " ") + " " + result.Message)
		kind := domain.KindChat
		if result.Decision {
			kind = domain.KindDecision
		}
		author := memberID
		if runner {
			// Check results come from the Hub's runner, not from the owner speaking: an owner
			// author would trip agents' abort_if_human guards. Chat kind keeps mentions waking.
			if author, err = s.store.EnsureRunnerMember(ctx, room.Slug); err != nil {
				return empty, err
			}
			control.SystemAuthor = true
			control.BypassChatGuards = true
			commit.Runner = true
		}
		posted, err := s.PostMessage(ctx, domain.PostMessageInput{Room: room.Slug, MemberID: author, Kind: kind, Content: body, Company: commit, Control: control})
		if de, ok := domain.AsError(err); ok && de.Code == domain.ErrRoomMismatch && attempt < 2 {
			continue
		}
		if err != nil {
			return empty, err
		}
		if !posted.Posted || posted.Message == nil {
			return empty, fmt.Errorf("company event was not committed")
		}
		for _, id := range commit.ReleasedSeats {
			s.emit("member.removed", room.Slug, domain.Member{MemberID: id, RoomSlug: room.Slug, Removed: true, Status: domain.StatusOffline})
		}
		if commit.UnreportedUsage && s.sessionHome != "" {
			s.fillUsage(ctx, room.Slug, result.Revision)
		}
		for _, id := range commit.ChangedDeliveries {
			s.emitDelivery(ctx, id)
		}
		for _, id := range commit.ChangedVerdicts {
			s.emitVerdict(ctx, id)
		}
		for _, roadmap := range commit.ChangedRoadmaps {
			s.emit("roadmap.updated", roadmap, []domain.RoadmapItem{})
		}
		receipt.Seq = posted.Message.Seq
		if bytes.Contains(result.Board, []byte(`"disputes"`)) {
			// The action is committed; a card that fails to open here opens on the next board read.
			_ = s.ensureVerdictCards(room.Slug, result.Board)
			s.kickArena(room.Slug)
		}
		return s.actionView(ctx, room.Slug, domain.CompanyView{Revision: result.Revision, Board: result.Board, Receipt: receipt, Dispatch: result.Dispatch, LeadSeats: view.LeadSeats, InvitedSeats: view.InvitedSeats, WorkRoles: view.WorkRoles, ReviewSeats: view.ReviewSeats})
	}
	return empty, domain.NewError(domain.ErrRoomMismatch, "Concurrent change, refresh the project.", "")
}
