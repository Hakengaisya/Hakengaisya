package hub

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func planProblem(msg string) error {
	return domain.NewError(domain.ErrInvalidArgument, msg, "Refresh company_inbox and the source checklists.")
}

func roomHeld(r domain.Room) bool {
	return r.Archived || r.Paused || r.MaxAutoTurns > 0 && r.AutoTurnsUsed >= r.MaxAutoTurns
}

func (s *Service) plannerAccess(ctx context.Context, room, id, session string) (domain.Room, error) {
	var empty domain.Room
	a := domain.Scope(ctx)
	if a == nil || session == "" || !a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) ||
		id == "" || a.Seats[room] != id || !a.Writable[room] {
		return empty, planProblem("Join the project with planning and dispatch roles.")
	}
	fresh, err := s.ResolveAccess(ctx, a.Digest)
	if err != nil || fresh.ID != a.ID || fresh.ServerID != a.ServerID || fresh.Role != a.Role ||
		!maps.Equal(fresh.Seats, a.Seats) || !maps.Equal(fresh.Writable, a.Writable) || !slices.Equal(fresh.Work, a.Work) {
		return empty, planProblem("Access changed.")
	}
	r, err := s.store.GetRoom(ctx, room)
	if err != nil || !a.Allows(r) || checkWorkChannel(r) != nil {
		return empty, planProblem("Select an accessible project.")
	}
	actor, err := s.store.GetMember(ctx, room, id)
	if err != nil || actor.MCPSessionID != session || actor.Muted || actor.Removed || actor.IsHuman || actor.Status == domain.StatusOffline {
		return empty, planProblem("Rejoin with your current project seat.")
	}
	return r, nil
}

func (s *Service) planningSeat(ctx context.Context, room, id, session string) (domain.Room, *taskBoard, error) {
	r, board, _, err := s.planningView(ctx, room, id, session)
	return r, board, err
}

func (s *Service) planningView(ctx context.Context, room, id, session string) (domain.Room, *taskBoard, map[string][]string, error) {
	var empty domain.Room
	r, err := s.plannerAccess(ctx, room, id, session)
	if err != nil {
		return empty, nil, nil, err
	}
	view, err := s.store.Company(ctx, room)
	if err != nil {
		return empty, nil, nil, err
	}
	var board taskBoard
	if len(view.Board) > 0 {
		if err = json.Unmarshal(view.Board, &board); err != nil {
			return empty, nil, nil, err
		}
	}
	for _, d := range board.Departments {
		if d.Lead == id {
			return r, &board, view.WorkRoles, nil
		}
	}
	return empty, nil, nil, planProblem("Only this department's lead can prepare its next assignment.")
}

func leadCanAssign(board *taskBoard, b domain.WorkBrief) bool {
	lead, staff, found := board.department(b.Department)
	return found && lead == b.MemberID && (lead == b.Worker || slices.Contains(staff, b.Worker))
}

func workPolicySpace(r rune) bool {
	return (r >= '\t' && r <= '\r') || r == '\ufeff' || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Zs, r)
}

// The controller measures trimmed labels in UTF-16 units. Roadmap fields also have rune limits.
func validWorkLabel(value string) bool {
	text := strings.TrimFunc(value, workPolicySpace)
	return text != "" && len(utf16.Encode([]rune(text))) <= 500
}

func deliverableText(brief domain.WorkBrief) bool {
	if !validWorkLabel(brief.Title) || !validWorkLabel(brief.Acceptance) {
		return false
	}
	for _, path := range brief.Writes {
		if strings.TrimFunc(path, workPolicySpace) == "" {
			return false
		}
	}
	return true
}

func normalizeBriefConstraints(values []string) ([]string, error) {
	if len(values) > 12 {
		return nil, planProblem("Supply up to 12 task constraints.")
	}
	var out []string
	for _, value := range values {
		rule := strings.TrimFunc(value, workPolicySpace)
		if !validWorkLabel(rule) {
			return nil, planProblem("Supply a task constraint of up to 500 characters.")
		}
		if slices.Contains(out, rule) {
			return nil, planProblem("Remove duplicate task constraints.")
		}
		out = append(out, rule)
	}
	return out, nil
}

func normalizeBriefPaths(values []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		path := strings.TrimRight(strings.ReplaceAll(value, "\\", "/"), "/")
		key := policyLowerPath(path)
		if path != strings.TrimSpace(path) || path == "" || len(path) >= 256 || strings.ContainsAny(path, "?:*\x00") || seen[key] {
			return nil, planProblem("Use unique workspace-relative paths.")
		}
		for _, part := range strings.Split(path, "/") {
			if part == "" || part == "." || part == ".." {
				return nil, planProblem("Use exact workspace-relative paths.")
			}
		}
		seen[key] = true
		out = append(out, path)
	}
	return out, nil
}

func reservedBy(tb *taskBoard, writes []string) string {
	for _, j := range tb.Jobs {
		switch j.State {
		case "review", "assigned", "working", "stopping":
			if writePathsOverlap(writes, j.Writes) {
				return j.ID
			}
		}
	}
	return ""
}

// Keep a superseded reference pinned until the planner explicitly chooses another input.
func preparedInputHold(board *taskBoard, brief domain.WorkBrief) (string, string) {
	pending := ""
	for _, id := range brief.DependsOn {
		idx := -1
		for i := range board.Jobs {
			if board.Jobs[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 || board.Jobs[idx].Department != brief.Department || board.Jobs[idx].Dispute != "" {
			return "input_retired", ""
		}
		switch planInputStatus(board, idx) {
		case "accepted":
			continue
		case "pending":
			if pending == "" {
				pending = id
			}
		default:
			return "input_retired", id
		}
	}
	if pending != "" {
		return "input_pending", pending
	}
	return "", ""
}

func (s *Service) PrepareWork(ctx context.Context, b domain.WorkBrief, session string) (domain.Continuation, error) {
	result := domain.Continuation{Room: b.Room, Action: "prepared"}
	room, board, err := s.planningSeat(ctx, b.Room, b.MemberID, session)
	if err != nil {
		return result, err
	}
	a := domain.Scope(ctx)
	if roomHeld(room) || !a.Writable[b.SourceRoom] || !a.Writable[b.TodoRoom] || b.SourceRoom == b.TodoRoom ||
		!leadCanAssign(board, b) || strings.TrimSpace(b.Title) == "" || len([]rune(b.Title)) > 200 ||
		strings.TrimSpace(b.Details) == "" || len([]rune(b.Details)) > 4000 || strings.TrimSpace(b.Acceptance) == "" ||
		len([]rune(b.Acceptance)) > 500 || b.Writes == nil || len(b.Writes) > 32 {
		return result, planProblem("Supply a current source, separate Todo, team worker, delivery scope, explicit writes and acceptance.")
	}
	if b.Requirements != nil && !b.Requirements.Valid() {
		return result, planProblem("Choose a supported task type and difficulty.")
	}
	if len(b.DependsOn) > 12 {
		return result, planProblem("Select up to 12 prerequisite tasks.")
	}
	b.DependsOn = slices.Clone(b.DependsOn)
	slices.Sort(b.DependsOn)
	for i, id := range b.DependsOn {
		if id == "" || (i > 0 && id == b.DependsOn[i-1]) {
			return result, planProblem("Select each prerequisite once.")
		}
	}
	if why, _ := preparedInputHold(board, b); why == "input_retired" {
		return result, planProblem("Choose current tasks in this department. Use handoff for other departments.")
	}
	b.Constraints, err = normalizeBriefConstraints(b.Constraints)
	if err != nil {
		return result, err
	}
	b.Writes, err = normalizeBriefPaths(b.Writes)
	if err != nil {
		return result, err
	}
	if !deliverableText(b) {
		return result, planProblem("Use nonblank task labels and write paths. Acceptance must fit 500 UTF-16 units.")
	}
	items, err := s.store.Roadmap(ctx, b.SourceRoom)
	if err != nil {
		return result, err
	}
	index := slices.IndexFunc(items, func(it domain.RoadmapItem) bool { return it.ID == b.Item })
	if index < 0 {
		return result, planProblem("No current source item.")
	}
	p := domain.PreparedWork{WorkBrief: b, Round: items[index].ReworkCount, GoalVersion: max(1, len(board.Goals))}
	raw, _ := json.Marshal(p)
	p.PlanID = "plan_" + domain.KeyHash(string(raw))[:32]
	if p.PlanID, err = s.store.PrepareWork(ctx, p, session); err != nil {
		return result, err
	}
	result.PlanID = p.PlanID
	s.emitPlanChange(ctx, b.Room)
	return result, nil
}

func (s *Service) emitPlanChange(ctx context.Context, slug string) {
	if view, err := s.store.Company(ctx, slug); err == nil {
		s.emit("company.updated", slug, map[string]any{"revision": view.Revision})
	}
}

func (s *Service) ConfirmPlanGoal(ctx context.Context, room, id, session string, reviewed domain.SavedBrief, changes ...domain.PlanInputChange) (domain.Continuation, error) {
	var empty domain.Continuation
	if reviewed.Brief.Room != room || reviewed.Brief.MemberID != id || reviewed.Brief.Writes == nil ||
		reviewed.GoalVersion < 1 || reviewed.CurrentGoal <= reviewed.GoalVersion || reviewed.Revision < 1 {
		return empty, planProblem("Review one unchanged brief against a newer project goal.")
	}
	if _, err := s.plannerAccess(ctx, room, id, session); err != nil {
		return empty, err
	}
	next, err := s.store.ConfirmPlanGoal(ctx, session, reviewed, changes, checkGoalConfirmation)
	if err != nil {
		return empty, err
	}
	s.emitPlanChange(ctx, room)
	return domain.Continuation{Room: room, Action: "goal_confirmed", PlanID: next}, nil
}

func checkGoalConfirmation(p domain.PreparedWork, raw json.RawMessage, goal int, changes []domain.PlanInputChange) ([]string, error) {
	var board taskBoard
	if err := json.Unmarshal(raw, &board); err != nil {
		return nil, err
	}
	if p.GoalVersion >= goal || goal != max(1, len(board.Goals)) || !leadCanAssign(&board, p.WorkBrief) {
		return nil, planProblem("Recheck the goal, department and intended employee.")
	}
	if !deliverableText(p.WorkBrief) || p.Requirements != nil && !p.Requirements.Valid() {
		return nil, planProblem("Review the brief and prepare valid scope before dispatch.")
	}
	if len(changes) > 0 {
		inputs, err := confirmInputChanges(&board, p.WorkBrief, changes)
		if err != nil {
			return nil, err
		}
		p.DependsOn = inputs
	}
	if reason, _ := preparedInputHold(&board, p.WorkBrief); reason == "input_retired" {
		return nil, planProblem("Review the retired prerequisites and prepare an updated brief.")
	}
	return p.DependsOn, nil
}

func (s *Service) ReassignWork(ctx context.Context, room, id, session, planID, worker string) (domain.Continuation, error) {
	out := domain.Continuation{Room: room, Action: "reassigned"}
	if _, _, err := s.planningSeat(ctx, room, id, session); err != nil {
		return out, err
	}
	next, err := s.store.EditWorkPlan(ctx, room, session, planID, worker, nil, checkPlanReassignment)
	if err != nil {
		return out, err
	}
	out.PlanID = next
	s.emitPlanChange(ctx, room)
	return out, nil
}

func (s *Service) SetPlanHold(ctx context.Context, room, id, session, planID string, hold bool) (domain.Continuation, error) {
	var out domain.Continuation
	if _, _, err := s.planningSeat(ctx, room, id, session); err != nil {
		return out, err
	}
	next, err := s.store.EditWorkPlan(ctx, room, session, planID, "", &hold, checkPlanHold)
	if err != nil {
		return out, err
	}
	out = domain.Continuation{Room: room, PlanID: next, Action: "resumed"}
	if hold {
		out.Action, out.Reason = "held", "plan_held"
	}
	s.emitPlanChange(ctx, room)
	return out, nil
}

func checkPlanHold(p domain.PreparedWork, raw json.RawMessage, _ domain.Member, _ map[string][]string) error {
	var board taskBoard
	if err := json.Unmarshal(raw, &board); err != nil {
		return err
	}
	lead, _, found := board.department(p.Department)
	if !found || lead != p.MemberID {
		return planProblem("Check the current department lead.")
	}
	if !p.Held && (!leadCanAssign(&board, p.WorkBrief) || p.GoalVersion != max(1, len(board.Goals))) {
		return planProblem("Check the department, employee and current goal before resuming.")
	}
	return nil
}

func checkPlanReassignment(p domain.PreparedWork, raw json.RawMessage, worker domain.Member, roles map[string][]string) error {
	var tb taskBoard
	if err := json.Unmarshal(raw, &tb); err != nil {
		return err
	}
	if !leadCanAssign(&tb, p.WorkBrief) || p.GoalVersion != max(1, len(tb.Goals)) {
		return planProblem("Check the current department, employee and project goal.")
	}
	if !deliverableText(p.WorkBrief) {
		return planProblem("Correct the brief before changing the employee.")
	}
	if reason, _ := preparedInputHold(&tb, p.WorkBrief); reason == "input_retired" {
		return planProblem("Choose a current prerequisite before changing the employee.")
	}
	if hold := employeeHold(&tb, p.Worker, worker, roles); hold != "" {
		return planProblem("Choose an available employee with execution access.")
	}
	return nil
}

func (s *Service) WithdrawWork(ctx context.Context, room, id, session, planID string) (domain.Continuation, error) {
	out := domain.Continuation{Room: room, Action: "withdrawn", PlanID: planID}
	if _, _, err := s.planningSeat(ctx, room, id, session); err != nil {
		return out, err
	}
	err := s.store.WithdrawWorkPlan(ctx, room, planID)
	if err == nil {
		s.emitPlanChange(ctx, room)
	}
	return out, err
}

// ContinueOnDuty never masks a committed receipt or a completed wait.
func (s *Service) ContinueOnDuty(ctx context.Context, room, id, session string) *domain.Continuation {
	a := domain.Scope(ctx)
	if a == nil || !a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) || a.Seats[room] != id {
		return nil
	}
	next, err := s.ContinueWork(ctx, room, id, session, true)
	if err == nil {
		return &next
	}
	if _, _, e := s.planningSeat(ctx, room, id, session); e != nil {
		return nil
	}
	return &domain.Continuation{Room: room, Action: "held", Reason: "refresh_before_retry"}
}

// ContinueWork runs on explicit advancement or an opted-in foreground wait. An inbox read only previews it.
func (s *Service) ContinueWork(ctx context.Context, room, id, session string, advance bool) (domain.Continuation, error) {
	return s.continueWork(ctx, room, id, session, advance, planningFilter{})
}

type planningFilter struct {
	source, item, updatedAt string
}

// InspectWork narrows only the planning fallback. Existing work still has priority.
func (s *Service) InspectWork(ctx context.Context, b domain.WorkBrief, session string) (domain.Continuation, error) {
	if b.SourceRoom == "" && b.Item != "" || b.Item == "" && b.ExpectedUpdatedAt != "" {
		return domain.Continuation{}, planProblem("Specify source_room for an item and item for a revision.")
	}
	filter := planningFilter{item: b.Item, updatedAt: b.ExpectedUpdatedAt}
	if b.SourceRoom != "" {
		slug, err := domain.ValidateSlug(b.SourceRoom)
		if err != nil {
			return domain.Continuation{}, err
		}
		filter.source = slug
	}
	return s.continueWork(ctx, b.Room, b.MemberID, session, false, filter)
}

func (s *Service) continueWork(ctx context.Context, room, id, session string, advance bool, filter planningFilter) (domain.Continuation, error) {
	r, board, queue, err := s.plannerWork(ctx, room, id, session)
	if err != nil {
		return domain.Continuation{}, err
	}
	out := domain.Continuation{Room: room, Action: "held", Reason: "channel_held"}
	if roomHeld(r) {
		return out, nil
	}
	plans, err := s.store.WorkPlans(ctx, room)
	if err != nil {
		return out, err
	}
	if len(plans) > 0 {
		out.PlanID = plans[0].PlanID
	}
	if current := queue.priority; current.Action != "" {
		current.Room, current.PlanID = room, out.PlanID
		return current, nil
	}
	var fallback, blocker domain.Continuation
	blockedLists := make(map[string]bool)
	for _, p := range plans {
		if prior, blocked := queue.before(board, p); blocked {
			if blocker.Action == "" {
				blocker = prior
				blocker.PlanID = p.PlanID
				blocker.Room = room
			}
			continue
		}
		if blockedLists[p.TodoRoom] {
			continue
		}
		next, err := s.tryPrepared(ctx, board, p, session, advance)
		if err != nil {
			return domain.Continuation{}, err
		}
		switch next.Action {
		case "dispatch_existing":
			// A pending Todo takes priority only in its own destination.
			blockedLists[p.TodoRoom] = true
			if fallback.Action != "dispatch_existing" {
				fallback = next
			}
		case "held":
			if next.Reason == "todo_full" {
				blockedLists[p.TodoRoom] = true
			}
			if fallback.Action == "" {
				fallback = next
			}
		default:
			return next, nil
		}
	}
	// Only independent plans reached tryPrepared. Their existing Todo is actionable.
	if fallback.Action == "dispatch_existing" {
		return fallback, nil
	}
	if len(queue.waiting) != 0 {
		if blocker.Action == "" {
			blocker = queue.first(board)
			blocker.Room, blocker.PlanID = room, out.PlanID
		}
		blocker.NeedsStaff = true
		return s.withPlanningOptions(ctx, blocker, id, session, filter)
	}
	if fallback.Action == "" {
		fallback = domain.Continuation{Room: room, Action: "idle", Reason: "no_eligible_source"}
	}
	return s.withPlanningOptions(ctx, fallback, id, session, filter)
}

func (s *Service) planningOptions(ctx context.Context, filter planningFilter) ([]domain.PlanCandidate, error) {
	rooms, err := s.store.ListRooms(ctx, false)
	if err != nil {
		return nil, err
	}
	// Attaching a listener changes room recency. Use the same stable order as invitationSeats.
	var sources []string
	for _, r := range rooms {
		if filter.source != "" && filter.source != r.Slug {
			continue
		}
		if r.ChannelType == "roadmap" && !roomHeld(r) && domain.Scope(ctx).CanWrite(r) {
			sources = append(sources, r.Slug)
		}
	}
	slices.Sort(sources)
	const limit = 8
	var lists [][]domain.PlanCandidate
	depth := 0
	for _, slug := range sources {
		list, err := s.store.PlanCandidates(ctx, slug, filter.item, filter.updatedAt)
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			continue
		}
		lists = append(lists, list)
		depth = max(depth, len(list))
		if len(lists) == limit {
			break
		}
	}
	var options []domain.PlanCandidate
	for i := range depth {
		for _, list := range lists {
			if i >= len(list) {
				continue
			}
			options = append(options, list[i])
			if len(options) == limit {
				return options, nil
			}
		}
	}
	return options, nil
}

// Planning suggestions cannot replace the lead's current work or authorize a dispatch.
func (s *Service) withPlanningOptions(ctx context.Context, out domain.Continuation, id, session string, filter planningFilter) (domain.Continuation, error) {
	options, err := s.planningOptions(ctx, filter)
	if err != nil {
		return domain.Continuation{}, err
	}
	current, board, queue, err := s.plannerWork(ctx, out.Room, id, session)
	if err != nil {
		return domain.Continuation{}, err
	}
	if roomHeld(current) {
		return domain.Continuation{Room: out.Room, Action: "held", Reason: "channel_held"}, nil
	}
	if existing := queue.first(board); existing.Action != "" {
		existing.Room, existing.PlanID = out.Room, out.PlanID
		if queue.priority.Action != "" {
			return existing, nil
		}
		if !queue.stillWaiting(board, out) {
			out = existing
		}
		out.NeedsStaff = true
	} else if out.Reason == "queued" {
		return domain.Continuation{Room: out.Room, Action: "held", Reason: "refresh_before_retry"}, nil
	}
	out.Candidates = options
	if out.Action == "idle" && len(out.Candidates) > 0 {
		out.Action, out.Reason = "plan", "inspect_pending_items"
	}
	return out, nil
}

// Prepared deliveries use create without a handoff source. Match the controller before attempting a new link.
func matchingDelivery(tb *taskBoard, p domain.PreparedWork) string {
	key := taskScopeKey(p.Title, p.Acceptance, p.Writes)
	for _, j := range tb.Jobs {
		if closedTask(j.State) || j.From != "" {
			continue
		}
		if r := j.Replacement; j.State == "stopping" && r != nil && r.Department == p.Department && taskScopeKey(r.Title, r.Acceptance, r.Writes) == key {
			return j.ID
		}
		if j.Department == p.Department && taskScopeKey(j.Title, j.Acceptance, j.Writes) == key {
			return j.ID
		}
	}
	return ""
}

func employeeHold(tb *taskBoard, id string, worker domain.Member, roles map[string][]string) string {
	if tb.occupiedSeats()[id] {
		return "worker_busy"
	}
	return executionHold(id, worker, roles)
}

func executionHold(id string, worker domain.Member, roles map[string][]string) string {
	if id == "" || worker.MemberID != id || worker.IsHuman || worker.Removed || worker.Muted || worker.Status == domain.StatusOffline || managedClient(worker.ClientType) {
		return "worker_unavailable"
	}
	if assigned, ok := roles[id]; ok && !slices.Contains(assigned, domain.WorkExecute) {
		return "worker_missing_execute"
	}
	return ""
}

func workerHold(tb *taskBoard, p domain.PreparedWork, worker domain.Member, roles map[string][]string) (string, string) {
	if !deliverableText(p.WorkBrief) {
		return "brief_text_invalid", ""
	}
	if reason, task := preparedInputHold(tb, p.WorkBrief); reason != "" {
		return reason, task
	}
	if hold := employeeHold(tb, p.Worker, worker, roles); hold != "" {
		return hold, ""
	}
	if id := matchingDelivery(tb, p); id != "" {
		return "matching_task", id
	}
	if conflict := reservedBy(tb, p.Writes); conflict != "" {
		return "write_conflict", conflict
	}
	return "", ""
}

func canPreviewWork(a *domain.Access, room domain.Room) bool {
	return !room.Archived && (a == nil || a.Writable[room.Slug] && a.CanWrite(room) && a.May(domain.WorkPlan) && a.May(domain.WorkDispatch))
}

func (s *Service) ListPreparedWork(ctx context.Context, room, id, session, after string) (domain.PlanPage, error) {
	var page domain.PlanPage
	if _, _, err := s.planningSeat(ctx, room, id, session); err != nil {
		return page, err
	}
	rows, err := s.visiblePlanSummaries(ctx, room)
	if err != nil {
		return page, err
	}
	if after != "" {
		i := slices.IndexFunc(rows, func(r domain.PlanSummary) bool { return r.PlanID == after })
		if i < 0 {
			return page, planProblem("The plan list changed. Restart without after_plan.")
		}
		rows = rows[i+1:]
	}
	const limit = 20
	if len(rows) > limit {
		page.NextAfter = rows[limit-1].PlanID
		rows = rows[:limit]
	}
	page.Room, page.Plans = room, rows
	return page, nil
}

func publicUpcoming(rows []domain.PlanSummary, err error) ([]domain.UpcomingWork, error) {
	if err != nil {
		return nil, err
	}
	out := make([]domain.UpcomingWork, len(rows))
	for i, row := range rows {
		out[i] = row.UpcomingWork
	}
	return out, nil
}

func ownerPlanReference(slug string, row domain.PlanSummary) string {
	identity, _ := json.Marshal([]string{slug, row.PlanID, row.SourceTitle, row.TodoTitle})
	return domain.KeyHash("owner-plan\n" + string(identity))
}

func (s *Service) OwnerUpcoming(ctx context.Context, slug string) ([]domain.OwnerUpcoming, error) {
	if domain.Scope(ctx) != nil {
		return nil, planProblem("Use the local owner's board.")
	}
	rows, err := s.visiblePlanSummaries(ctx, slug)
	if err != nil {
		return nil, err
	}
	out := make([]domain.OwnerUpcoming, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.OwnerUpcoming{
			UpcomingWork: row.UpcomingWork, Reference: ownerPlanReference(slug, row),
			OwnerHeld: row.OwnerHeld, LeadHeld: row.Held, SourceTitle: row.SourceTitle, TodoTitle: row.TodoTitle,
		})
	}
	return out, nil
}

func (s *Service) CurrentOwnerTodo(ctx context.Context, slug, reference string, revision int64) (domain.OwnerTodo, error) {
	var empty domain.OwnerTodo
	if domain.Scope(ctx) != nil || revision < 1 || len(reference) != 64 {
		return empty, planProblem("Use the local owner's board.")
	}
	rows, err := s.visiblePlanSummaries(ctx, slug)
	if err != nil {
		return empty, err
	}
	for _, row := range rows {
		if row.Reason == "todo_pending" && row.PendingTodo != "" && row.BoardRevision == revision &&
			ownerPlanReference(slug, row) == reference {
			return domain.OwnerTodo{Project: slug, Reference: reference, Revision: revision, Room: row.TodoRoom, Item: row.PendingTodo}, nil
		}
	}
	return empty, planProblem("The plan or Todo list changed. Refresh Upcoming work.")
}

func (s *Service) SetOwnerPlanHold(ctx context.Context, slug, reference string, hold bool) error {
	return s.changeOwnerPlan(ctx, slug, reference, func(row domain.PlanSummary) error {
		return s.store.SetOwnerPlanHold(ctx, slug, row, hold)
	})
}

func (s *Service) ReassignOwnerPlan(ctx context.Context, slug, reference, worker string, revision int64) error {
	return s.changeOwnerPlan(ctx, slug, reference, func(row domain.PlanSummary) error {
		return s.store.ReassignOwnerPlan(ctx, slug, row, worker, revision, checkPlanReassignment)
	})
}

func (s *Service) changeOwnerPlan(ctx context.Context, slug, reference string, change func(domain.PlanSummary) error) error {
	if domain.Scope(ctx) != nil {
		return planProblem("Use the local owner's board.")
	}
	rows, err := s.visiblePlanSummaries(ctx, slug)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if ownerPlanReference(slug, row) != reference {
			continue
		}
		if err = change(row); err != nil {
			return err
		}
		s.emitPlanChange(ctx, slug)
		return nil
	}
	return planProblem("This plan changed or was dispatched. Refresh Upcoming work.")
}

func (s *Service) UpcomingWork(ctx context.Context, slug string) ([]domain.UpcomingWork, error) {
	return publicUpcoming(s.visiblePlanSummaries(ctx, slug))
}

func (s *Service) visiblePlanSummaries(ctx context.Context, slug string) ([]domain.PlanSummary, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return nil, err
	}
	if err = checkWorkChannel(room); err != nil {
		return nil, err
	}
	a := domain.Scope(ctx)
	if !canPreviewWork(a, room) {
		return nil, domain.NewError(domain.ErrPermissionDenied, "Use a project you manage.", "")
	}
	view, err := s.store.Company(ctx, slug)
	if err != nil {
		return nil, err
	}
	var board taskBoard
	if len(view.Board) > 0 {
		if err = json.Unmarshal(view.Board, &board); err != nil {
			return nil, err
		}
	}
	members, err := s.store.ListMembers(ctx, slug, false)
	if err != nil {
		return nil, err
	}
	out, err := s.planSummariesForBoard(ctx, room, view, &board, members)
	if err != nil {
		return nil, err
	}
	if err := s.recheckPlanViewer(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) recheckPlanViewer(ctx context.Context) error {
	if a := domain.Scope(ctx); a != nil {
		fresh, err := s.ResolveAccess(ctx, a.Digest)
		if err != nil || fresh.ID != a.ID || fresh.ServerID != a.ServerID || fresh.Role != a.Role || !maps.Equal(fresh.Seats, a.Seats) ||
			!maps.Equal(fresh.Writable, a.Writable) || !slices.Equal(fresh.Work, a.Work) {
			return domain.NewError(domain.ErrPermissionDenied, "Your project access changed.", "")
		}
	}
	return nil
}

func (s *Service) upcomingForBoard(ctx context.Context, room domain.Room, view domain.CompanyView, board *taskBoard, members []domain.Member) ([]domain.UpcomingWork, error) {
	return publicUpcoming(s.planSummariesForBoard(ctx, room, view, board, members))
}

func (s *Service) planSummariesForBoard(ctx context.Context, room domain.Room, view domain.CompanyView, board *taskBoard, members []domain.Member) ([]domain.PlanSummary, error) {
	a := domain.Scope(ctx)
	plans, err := s.store.VisibleWorkPlans(ctx, room.Slug, view.Revision)
	if err != nil {
		return nil, err
	}
	if len(plans) == 0 {
		return []domain.PlanSummary{}, nil
	}
	roster := map[string]domain.Member{}
	for _, m := range members {
		roster[m.MemberID] = s.withListener(m)
	}
	queues := make(map[string]plannerQueue)
	retired := make(map[string]string)
	for i := range board.Jobs {
		job := &board.Jobs[i]
		if job.Dispute == "" && (job.State == "cancelled" || job.State == "stopping") {
			retired[job.ID] = job.Department
		}
	}
	out := make([]domain.PlanSummary, 0, len(plans))
	for _, row := range plans {
		p := row.Plan
		lead, _, found := board.department(p.Department)
		if a != nil && (!found || lead != p.MemberID || lead != a.Seats[room.Slug]) {
			continue
		}
		planning := roster[p.MemberID]
		roles := view.WorkRoles[p.MemberID]
		worker := roster[p.Worker]
		item := domain.UpcomingWork{Title: p.Title, Department: p.Department, Worker: p.Worker, Listening: worker.ListenerActive}
		if current := max(1, len(board.Goals)); p.GoalVersion > 0 && p.GoalVersion < current {
			item.GoalVersion, item.CurrentGoal = p.GoalVersion, current
		}
		switch {
		case roomHeld(room):
			item.Reason = "channel_held"
		case row.Reason == "planner_access" || !slices.Contains(roles, domain.WorkPlan) || !slices.Contains(roles, domain.WorkDispatch):
			item.Reason = "planner_access"
		case p.OwnerHeld:
			item.Reason = "owner_held"
		case p.Held:
			item.Reason = "plan_held"
		case !leadCanAssign(board, p.WorkBrief) || p.GoalVersion != max(1, len(board.Goals)):
			item.Reason = "scope_changed"
		case planning.MemberID == "" || planning.Muted || planning.Status == domain.StatusOffline || planning.MCPSessionID == "":
			item.Reason = "planner_offline"
		default:
			queue, seen := queues[p.MemberID]
			if !seen {
				queue = inspectQueue(board, p.MemberID, roster, view.WorkRoles)
				queues[p.MemberID] = queue
			}
			if prior, ok := queue.before(board, p); ok {
				item.Reason, item.Task = "planner_busy", prior.Task
				if prior.Action == "dispatch_existing" {
					item.Reason = "queued"
				}
			} else if row.Reason != "" {
				item.Reason = row.Reason
			} else {
				item.Reason, item.Task = workerHold(board, p, worker, view.WorkRoles)
				if item.Reason == "" {
					item.Reason = "ready"
				}
			}
		}
		// A pause or goal change can mask every retired prerequisite in the primary wait.
		if found && lead == p.MemberID && item.Reason != "planner_access" && item.Reason != "channel_held" {
			for _, id := range p.DependsOn {
				if department, ok := retired[id]; ok && department == p.Department {
					item.RetiredInputIDs = append(item.RetiredInputIDs, id)
				}
			}
		}
		out = append(out, domain.PlanSummary{
			UpcomingWork: item, PlanID: p.PlanID, SourceRoom: p.SourceRoom, Item: p.Item, TodoRoom: p.TodoRoom,
			Held: p.Held, OwnerHeld: p.OwnerHeld, SourceTitle: row.SourceTitle, TodoTitle: row.TodoTitle,
			PendingTodo: row.PendingTodo, BoardRevision: view.Revision,
		})
	}
	return out, nil
}

func (s *Service) tryPrepared(ctx context.Context, tb *taskBoard, p domain.PreparedWork, session string, advance bool) (domain.Continuation, error) {
	result := domain.Continuation{Room: p.Room, PlanID: p.PlanID, Action: "held", Reason: "scope_changed"}
	if p.OwnerHeld {
		result.Reason = "owner_held"
		return result, nil
	}
	if p.Held {
		result.Reason = "plan_held"
		return result, nil
	}
	if !leadCanAssign(tb, p.WorkBrief) || p.GoalVersion != max(1, len(tb.Goals)) {
		return result, nil
	}
	for _, slug := range []string{p.SourceRoom, p.TodoRoom} {
		r, err := s.store.GetRoom(ctx, slug)
		if err != nil || r.ChannelType != "roadmap" || roomHeld(r) || !domain.Scope(ctx).CanWrite(r) {
			result.Reason = "checklist_held"
			return result, nil
		}
	}
	pending, full, err := s.store.CheckPrepared(ctx, p, session)
	if err != nil {
		if _, ok := domain.AsError(err); !ok {
			return result, err
		}
		result.Reason = "source_changed"
		return result, nil
	}
	if pending != "" {
		result.Action, result.Reason, result.Todo = "dispatch_existing", "todo_pending", pending
		return result, nil
	}
	if full {
		result.Reason = "todo_full"
		return result, nil
	}
	worker, err := s.store.GetMember(ctx, p.Room, p.Worker)
	if err != nil {
		result.Reason = "worker_unavailable"
		return result, nil
	}
	view, err := s.store.Company(ctx, p.Room)
	if err != nil {
		return result, err
	}
	if hold, task := workerHold(tb, p, worker, view.WorkRoles); hold != "" {
		result.Reason, result.Task = hold, task
		return result, nil
	}
	if !advance {
		result.Action, result.Reason = "advance", "ready"
		return result, nil
	}
	source := &domain.ChecklistSource{Room: p.TodoRoom, Prepared: &p}
	create := map[string]any{"op": "create", "request_id": p.PlanID, "department": p.Department,
		"goal_version": p.GoalVersion, "worker": p.Worker, "title": p.Title, "acceptance": p.Acceptance, "writes": p.Writes}
	if p.Requirements != nil {
		create["requirements"] = p.Requirements
	}
	if len(p.Constraints) > 0 {
		create["constraints"] = p.Constraints
	}
	if len(p.DependsOn) > 0 {
		create["depends_on"] = p.DependsOn
	}
	change, err := json.Marshal(create)
	if err != nil {
		return result, err
	}
	view, err = s.companyAction(ctx, p.Room, p.MemberID, session, false, false, change, source, nil, false)
	if err != nil {
		if s.StillAllowed(ctx, p.Room) && s.StillAllowed(ctx, p.TodoRoom) && s.StillAllowed(ctx, p.SourceRoom) {
			if now, e := (&boards{s: s}).get(ctx, p.Room); e == nil {
				for _, j := range now.Jobs {
					if j.RequestID == p.PlanID {
						result.Action, result.Reason, result.Task, result.Version = "current", j.State, j.ID, j.Version
						return result, nil
					}
				}
			}
		}
		return result, err
	}
	if view.Receipt == nil || source.Item == "" {
		return result, planProblem("Recheck the dispatch receipt.")
	}
	result.Action, result.Reason, result.Todo = "assigned", "", source.Item
	result.Task, result.Version = view.Receipt.ID, view.Receipt.Version
	return result, nil
}
