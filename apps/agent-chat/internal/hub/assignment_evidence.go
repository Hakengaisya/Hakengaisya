package hub

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type taskRequirements = domain.WorkRequirements

// CompareAssignments reads only the selected department's measured submissions.
func (s *Service) CompareAssignments(ctx context.Context, slug, task string) (domain.AssignmentEvidence, error) {
	var empty domain.AssignmentEvidence
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return empty, err
	}
	if err = checkWorkChannel(room); err != nil {
		return empty, err
	}
	a := domain.Scope(ctx)
	denied := domain.NewError(domain.ErrPermissionDenied, "Only the department lead or owner can compare assignments.", "")
	if room.Archived || a != nil && (!a.May(domain.WorkDispatch) || !a.CanWrite(room)) {
		return empty, denied
	}
	view, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	var board taskBoard
	if len(view.Board) == 0 {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Open a project first.", "")
	}
	if err = json.Unmarshal(view.Board, &board); err != nil {
		return empty, err
	}
	idx := -1
	for i, job := range board.Jobs {
		if job.ID == task && job.State == "queued" && job.Dispute == "" {
			idx = i
			break
		}
	}
	if idx < 0 {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Choose a queued delivery task.", "")
	}
	job := board.Jobs[idx]
	var ids []string
	vacancy := false
	for _, team := range board.Departments {
		if team.ID == job.Department && (a == nil || team.Lead == a.Seats[room.Slug]) {
			ids = append([]string{team.Lead}, team.Staff...)
			vacancy = team.Capacity != nil && *team.Capacity > len(team.Staff)
			break
		}
	}
	if len(ids) == 0 {
		return empty, denied
	}
	var requirements taskRequirements
	if json.Unmarshal(job.Requirements, &requirements) != nil || requirements.TaskType == "" || requirements.Difficulty == "" {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Set the task's work type and difficulty first.", "")
	}
	hold := board.queueStatus()[task]
	if hold.DuplicateOf != "" {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Compare the original task instead.", "")
	}
	if len(hold.WaitingFor) > 0 {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Wait for prerequisite acceptance first.", "")
	}
	members, err := s.store.ListMembers(ctx, room.Slug, false)
	if err != nil {
		return empty, err
	}
	events, err := s.store.RoomUsageEvents(ctx, room.ServerID, room.Slug)
	if err != nil {
		return empty, err
	}
	teamCount := len(ids)
	var reserved map[string]bool
	if vacancy && !roomHeld(room) && hold.BlockedBy == "" && job.Worker == "" && max(1, job.GoalVersion) == max(1, len(board.Goals)) {
		ids = append(ids, channelCandidates(&board, members, view.WorkRoles, job.ReviewPolicy)...)
		if len(ids) > teamCount {
			reserved, err = s.store.ReservedStaff(ctx, room.Slug)
			if err != nil {
				return empty, err
			}
		}
	}
	result := compareSeats(&board, job.Department, ids, requirements, members, events, job.ReviewPolicy, view.WorkRoles)
	for i := teamCount; i < len(result); i++ {
		if reserved[result[i].Member] && result[i].Availability == "available" {
			result[i].Availability = "busy"
		}
	}
	if hold.BlockedBy != "" {
		reviews := board.reviewReservations(idx)
		for i, row := range result {
			if row.Availability == "available" && reviews[row.Member] != "" {
				result[i].Availability = "review_hold"
			}
		}
	}
	snapshot, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	if snapshot.Revision != view.Revision || !maps.EqualFunc(snapshot.WorkRoles, view.WorkRoles, slices.Equal) {
		return empty, domain.NewError(domain.ErrRoomMismatch, "The board or work roles changed. Check the current task.", "")
	}
	if a != nil {
		fresh, err := s.ResolveAccess(ctx, a.Digest)
		if err != nil || fresh.Seats[room.Slug] != a.Seats[room.Slug] || !fresh.May(domain.WorkDispatch) || !fresh.Writable[room.Slug] {
			return empty, denied
		}
	}
	return domain.AssignmentEvidence{Room: room.Slug, Task: job.ID, Version: job.Version, Revision: view.Revision, Requirements: job.Requirements, Members: result[:teamCount], Pool: result[teamCount:]}, nil
}

func channelCandidates(board *taskBoard, members []domain.Member, work map[string][]string, review *domain.ReviewPolicy) []string {
	occupied := map[string]bool{board.Director: true}
	for _, team := range board.Departments {
		occupied[team.Lead] = true
		for _, id := range team.Staff {
			occupied[id] = true
		}
	}
	type binding struct{ client, ref, workspace string }
	key := func(m domain.Member) binding {
		return binding{m.ClientType, strings.ToLower(strings.TrimSpace(m.ConversationRef)), m.Workspace}
	}
	bound := map[binding]bool{}
	reviewing := map[[2]string]bool{}
	for _, m := range members {
		k := key(m)
		if k.ref == "" {
			continue
		}
		if occupied[m.MemberID] {
			bound[k] = true
		}
		if review != nil && slices.Contains(review.Reviewers, m.MemberID) {
			reviewing[[2]string{strings.ToLower(strings.TrimSpace(k.client)), k.ref}] = true
		}
	}
	var ids []string
	for _, m := range members {
		id := m.MemberID
		k := key(m)
		if bound[k] || reviewing[[2]string{strings.ToLower(strings.TrimSpace(k.client)), k.ref}] {
			continue
		}
		if occupied[id] || m.IsHuman || m.Removed || m.Muted || m.Status == domain.StatusOffline || managedClient(m.ClientType) ||
			review != nil && slices.Contains(review.Reviewers, id) {
			continue
		}
		if roles, invited := work[id]; invited && !slices.Contains(roles, domain.WorkExecute) {
			continue
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// ComparePreparedWork uses the current planner's visible plans and the same local evidence as Assign.
func (s *Service) ComparePreparedWork(ctx context.Context, slug, id, session, planID string) (domain.PlanEvidence, error) {
	return s.comparePlan(ctx, slug, planComparison{planner: id, session: session, planID: planID})
}

func (s *Service) CompareOwnerPlan(ctx context.Context, slug, reference string, revision int64) (domain.PlanEvidence, error) {
	if domain.Scope(ctx) != nil || len(reference) != 64 || revision < 1 {
		return domain.PlanEvidence{}, planProblem("Choose a current plan on the local owner's board.")
	}
	return s.comparePlan(ctx, slug, planComparison{reference: reference, revision: revision})
}

type planComparison struct {
	planner, session, planID string
	reference                string
	revision                 int64
}

func (s *Service) comparePlan(ctx context.Context, slug string, target planComparison) (domain.PlanEvidence, error) {
	var empty domain.PlanEvidence
	viewer := func() (domain.Room, error) {
		if target.reference == "" {
			room, _, err := s.planningSeat(ctx, slug, target.planner, target.session)
			return room, err
		}
		room, err := s.store.GetRoom(ctx, slug)
		if err != nil || checkWorkChannel(room) != nil || !canPreviewWork(nil, room) {
			return domain.Room{}, planProblem("Select an active project.")
		}
		return room, nil
	}
	room, err := viewer()
	if err != nil {
		return empty, err
	}
	view, err := s.store.Company(ctx, slug)
	if err != nil {
		return empty, err
	}
	if target.reference != "" && view.Revision != target.revision {
		return empty, planProblem("The board changed. Refresh Upcoming work.")
	}
	var board taskBoard
	if len(view.Board) == 0 {
		return empty, planProblem("Choose a project with a current plan.")
	}
	if err = json.Unmarshal(view.Board, &board); err != nil {
		return empty, err
	}
	plans, err := s.store.VisibleWorkPlans(ctx, slug, view.Revision)
	if err != nil {
		return empty, err
	}
	var plan domain.PreparedWork
	for _, row := range plans {
		if target.reference != "" {
			identity := domain.PlanSummary{PlanID: row.Plan.PlanID, SourceTitle: row.SourceTitle, TodoTitle: row.TodoTitle}
			if ownerPlanReference(slug, identity) != target.reference {
				continue
			}
		} else if row.Plan.PlanID != target.planID || row.Plan.MemberID != target.planner {
			continue
		}
		plan = row.Plan
		break
	}
	lead, staff, found := board.department(plan.Department)
	if plan.PlanID == "" || plan.Room != slug || !found || lead != plan.MemberID {
		return empty, planProblem("Choose a current plan you manage in this channel.")
	}
	profile := domain.WorkRequirements{TaskType: "implementation", Difficulty: "standard"}
	if plan.Requirements != nil {
		profile = *plan.Requirements
	}
	if !profile.Valid() {
		return empty, planProblem("Check the work type and difficulty.")
	}
	events, err := s.store.RoomUsageEvents(ctx, room.ServerID, slug)
	if err != nil {
		return empty, err
	}
	// Plans and checklist titles can change without advancing the board.
	latest, err := viewer()
	if err != nil {
		return empty, err
	}
	members, err := s.store.ListMembers(ctx, slug, false)
	if err != nil {
		return empty, err
	}
	current, err := s.store.Company(ctx, slug)
	if err != nil {
		return empty, err
	}
	if current.Revision != view.Revision || !maps.EqualFunc(current.WorkRoles, view.WorkRoles, slices.Equal) {
		return empty, planProblem("Work changed. Refresh plans before comparing employees.")
	}
	summaries, err := s.planSummariesForBoard(ctx, latest, current, &board, members)
	if err != nil {
		return empty, err
	}
	for _, row := range summaries {
		if row.PlanID != plan.PlanID || row.Worker != plan.Worker || row.Department != plan.Department ||
			target.reference != "" && ownerPlanReference(slug, row) != target.reference {
			continue
		}
		rows := compareSeats(&board, plan.Department, append([]string{lead}, staff...), profile, members, events, nil, current.WorkRoles)
		reserved := map[string]bool{}
		for _, job := range board.Jobs {
			if job.State == "review" && job.Workspace.PathKey == "" && writePathsOverlap(plan.Writes, job.Writes) {
				reserved[job.Worker] = true
			}
		}
		for i, seat := range rows {
			if seat.Availability == "available" && reserved[seat.Member] {
				rows[i].Availability = "review_hold"
			}
		}
		return domain.PlanEvidence{Room: slug, PlanID: target.planID, Reference: target.reference, Department: plan.Department, Worker: plan.Worker,
			Revision: view.Revision, Reason: row.Reason, Requirements: profile, Members: rows}, nil
	}
	return empty, planProblem("The plan changed. Refresh plans before comparing employees.")
}

func compareSeats(board *taskBoard, team string, ids []string, requirements taskRequirements, members []domain.Member, events []domain.UsageEvent, policy *domain.ReviewPolicy, work map[string][]string) []domain.SeatEvidence {
	roster := map[string]domain.Member{}
	for _, m := range members {
		if !m.IsHuman && !m.Removed {
			roster[m.MemberID] = m
		}
	}
	matching := map[string]bool{}
	occupied := board.occupiedSeats()
	for _, j := range board.Jobs {
		var req taskRequirements
		if j.Department == team && j.Dispute == "" && json.Unmarshal(j.Requirements, &req) == nil && req == requirements {
			matching[j.ID] = true
		}
	}
	type history struct {
		tasks taskReport
		total domain.UsageTotals
	}
	results := map[string]*history{}
	for _, e := range events {
		m, ok := roster[e.MemberID]
		if !ok || !matching[e.Task] || e.Department != team || e.ClientType != m.ClientType {
			continue
		}
		if results[e.MemberID] == nil {
			results[e.MemberID] = &history{}
		}
		h := results[e.MemberID]
		h.tasks.record(e)
		addUsage(&h.total, e)
	}
	out := make([]domain.SeatEvidence, 0, len(ids))
	for _, id := range ids {
		m, found := roster[id]
		roles, invited := work[id]
		row := domain.SeatEvidence{Member: id, Availability: "available"}
		switch {
		case !found:
			row.Availability = "removed"
		case managedClient(m.ClientType):
			row.Availability = "chat_only"
		case m.Muted:
			row.Availability = "muted"
		case m.Status == domain.StatusOffline:
			row.Availability = "offline"
		case occupied[id]:
			row.Availability = "busy"
		case policy != nil && slices.Contains(policy.Reviewers, id):
			row.Availability = "reviewer"
		case invited && !slices.Contains(roles, domain.WorkExecute):
			row.Availability = "no_execute"
		}
		if h := results[id]; h != nil {
			row.Submissions = h.total.Submissions
			row.Rework = h.total.Rework
			row.Accepted = h.tasks.acceptedSummary()
		}
		out = append(out, row)
	}
	return out
}
