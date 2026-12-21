package hub

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// The local owner can check every department before updating the project goal.
func (s *Service) GoalImpact(ctx context.Context, slug string, goal int, revision int64) (domain.GoalImpact, error) {
	var empty domain.GoalImpact
	if domain.Scope(ctx) != nil {
		return empty, domain.NewError(domain.ErrPermissionDenied, "Use the local owner's board.", "")
	}
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return empty, err
	}
	if err = checkWorkChannel(room); err != nil {
		return empty, err
	}
	stale := planProblem("The project changed. Reopen the goal before saving.")
	if room.Archived || revision < 1 || goal < 1 {
		return empty, stale
	}
	view, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	if view.Revision != revision {
		return empty, stale
	}
	var board taskBoard
	if err = json.Unmarshal(view.Board, &board); err != nil {
		return empty, err
	}
	if max(1, len(board.Goals)) != goal {
		return empty, stale
	}
	plans, err := s.store.VisibleWorkPlans(ctx, room.Slug, revision)
	if err != nil {
		return empty, err
	}
	report := domain.GoalImpact{Room: room.Slug, Revision: revision, Goal: goal, Plans: []domain.GoalPlan{}}
	for _, row := range plans {
		p := row.Plan
		if p.Room != room.Slug || p.GoalVersion > goal || p.GoalVersion < 1 {
			return empty, stale
		}
		report.Plans = append(report.Plans, domain.GoalPlan{Title: p.Title, Department: p.Department, Goal: p.GoalVersion, OwnerHeld: p.OwnerHeld, LeadHeld: p.Held})
	}
	current, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	if current.Revision != revision {
		return empty, stale
	}
	return report, nil
}

// PlanImpact returns only the same department's visible briefs, once per plan.
func (s *Service) PlanImpact(ctx context.Context, slug, task string, version int, revision int64) (domain.PlanImpact, error) {
	var empty domain.PlanImpact
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return empty, err
	}
	a := domain.Scope(ctx)
	denied := domain.NewError(domain.ErrPermissionDenied, "Use a project and department you manage.", "")
	if checkWorkChannel(room) != nil || !canPreviewWork(a, room) {
		return empty, denied
	}
	view, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	stale := planProblem("The task or board changed. Reopen the task.")
	if revision < 1 || revision != view.Revision || task == "" || version < 1 {
		return empty, stale
	}
	var board taskBoard
	if err := json.Unmarshal(view.Board, &board); err != nil {
		return empty, err
	}
	var team string
	for _, job := range board.Jobs {
		if job.ID != task {
			continue
		}
		if team != "" || job.Version != version || job.Dispute != "" || closedTask(job.State) || job.State == "stopping" {
			return empty, stale
		}
		team = job.Department
	}
	lead, _, found := board.department(team)
	if team == "" || !found || lead == "" {
		return empty, stale
	}
	if a != nil && a.Seats[room.Slug] != lead {
		return empty, denied
	}
	plans, err := s.store.VisibleWorkPlans(ctx, room.Slug, revision)
	if err != nil {
		return empty, err
	}
	depth := planDependencies(&board, team, task)
	report := domain.PlanImpact{Room: room.Slug, Department: team, Task: task, Version: version, Revision: revision, Plans: []domain.AffectedPlan{}}
	for _, row := range plans {
		p := row.Plan
		if p.Department != team || p.MemberID != lead || p.Room != room.Slug {
			continue
		}
		item := domain.AffectedPlan{Title: p.Title, Worker: p.Worker, OwnerHeld: p.OwnerHeld, LeadHeld: p.Held}
		for _, id := range p.DependsOn {
			if d := depth[id]; d > 0 && (item.Depth == 0 || d < item.Depth) {
				item.Via, item.Depth = id, d
			}
		}
		if item.Depth > 0 {
			report.Plans = append(report.Plans, item)
		}
	}
	current, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	if current.Revision != revision {
		return empty, stale
	}
	if err = s.recheckPlanViewer(ctx); err != nil {
		return empty, err
	}
	return report, nil
}

// Count edges from the selected task to a brief. A direct prerequisite has depth one.
func planDependencies(board *taskBoard, team, task string) map[string]int {
	children := map[string][]string{}
	for _, j := range board.Jobs {
		if j.Department != team || j.Dispute != "" || j.State != "queued" {
			continue
		}
		for _, input := range j.DependsOn {
			children[input] = append(children[input], j.ID)
		}
	}
	depth := map[string]int{task: 1}
	queue := []string{task}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, id := range children[parent] {
			if depth[id] == 0 {
				depth[id] = depth[parent] + 1
				queue = append(queue, id)
			}
		}
	}
	return depth
}

type plannerSnapshot struct {
	plan     domain.PreparedWork
	board    taskBoard
	revision int64
}

func (s *Service) plannerSnapshot(ctx context.Context, slug, id, session, planID string) (plannerSnapshot, error) {
	var empty plannerSnapshot
	if _, err := s.plannerAccess(ctx, slug, id, session); err != nil {
		return empty, err
	}
	view, err := s.store.Company(ctx, slug)
	if err != nil {
		return empty, err
	}
	var board taskBoard
	if err = json.Unmarshal(view.Board, &board); err != nil {
		return empty, err
	}
	// VisibleWorkPlans requires this exact board revision and all three current channel grants.
	plans, err := s.store.VisibleWorkPlans(ctx, slug, view.Revision)
	if err != nil {
		return empty, err
	}
	for _, row := range plans {
		p := row.Plan
		if planID == "" || p.PlanID != planID || p.MemberID != id || p.Room != slug {
			continue
		}
		if lead, _, ok := board.department(p.Department); !ok || lead != id {
			break
		}
		if _, err = s.plannerAccess(ctx, slug, id, session); err != nil {
			return empty, err
		}
		return plannerSnapshot{plan: p, board: board, revision: view.Revision}, nil
	}
	return empty, planProblem("Choose a current plan you manage in this channel.")
}

func (s *Service) PreparedBrief(ctx context.Context, slug, id, session, planID string) (domain.SavedBrief, error) {
	snapshot, err := s.plannerSnapshot(ctx, slug, id, session, planID)
	if err != nil {
		return domain.SavedBrief{}, err
	}
	return snapshot.plan.Snapshot(snapshot.revision, max(1, len(snapshot.board.Goals))), nil
}

// PreparedInputs keeps planning details out of the shared queue and ordinary inbox.
func (s *Service) PreparedInputs(ctx context.Context, slug, id, session, planID string) (domain.PlanInputs, error) {
	snapshot, err := s.plannerSnapshot(ctx, slug, id, session, planID)
	if err != nil {
		return domain.PlanInputs{}, err
	}
	p := snapshot.plan
	return domain.PlanInputs{Room: slug, PlanID: p.PlanID, Department: p.Department, Revision: snapshot.revision, Inputs: planInputRows(&snapshot.board, p.WorkBrief)}, nil
}

func (s *Service) ReplacePlanInput(ctx context.Context, slug, id, session, planID, retired, replacement string, revision int64) (domain.Continuation, error) {
	var out domain.Continuation
	if _, err := s.plannerAccess(ctx, slug, id, session); err != nil {
		return out, err
	}
	next, err := s.store.ReplacePlanInput(ctx, slug, session, planID, retired, replacement, revision, checkInputReplacement)
	if err != nil {
		return out, err
	}
	s.emitPlanChange(ctx, slug)
	return domain.Continuation{Room: slug, PlanID: next, Action: "input_replaced"}, nil
}

// Work on a copy so a rejected set of replacements cannot partly update the plan.
func confirmInputChanges(board *taskBoard, brief domain.WorkBrief, changes []domain.PlanInputChange) ([]string, error) {
	if len(changes) > len(brief.DependsOn) || len(changes) > 12 {
		return nil, planProblem("Check the saved input list.")
	}
	rows := planInputRows(board, brief)
	updated := slices.Clone(brief.DependsOn)
	byID := make(map[string]string, len(changes))
	for _, change := range changes {
		if change.Retired == "" || change.Replacement == "" || byID[change.Retired] != "" {
			return nil, planProblem("Choose each retired input exactly once.")
		}
		byID[change.Retired] = change.Replacement
	}
	for i, row := range rows {
		id, ok := byID[row.ID]
		if !ok {
			continue
		}
		if row.Replacement == nil || row.Replacement.ID != id || slices.Contains(updated, id) {
			return nil, planProblem("Check the verified successors and keep each prerequisite distinct.")
		}
		updated[i] = id
		delete(byID, row.ID)
	}
	if len(byID) != 0 {
		return nil, planProblem("Only replace a saved prerequisite.")
	}
	slices.Sort(updated)
	return updated, nil
}

func checkInputReplacement(plan domain.PreparedWork, raw json.RawMessage, retired, replacement string) error {
	var board taskBoard
	if err := json.Unmarshal(raw, &board); err != nil {
		return err
	}
	if !leadCanAssign(&board, plan.WorkBrief) || plan.GoalVersion != max(1, len(board.Goals)) {
		return planProblem("Check the current department, employee and project goal.")
	}
	for _, input := range planInputRows(&board, plan.WorkBrief) {
		if input.ID == retired && input.Replacement != nil && input.Replacement.ID == replacement {
			return nil
		}
	}
	return planProblem("Check the current inputs and choose the verified successor of a cancelled task.")
}

func planInputStatus(board *taskBoard, index int) string {
	input := &board.Jobs[index]
	switch input.State {
	case "accepted":
		if input.Result != "" {
			return "accepted"
		}
	case "queued", "assigned", "working", "review":
		return "pending"
	}
	return "retired"
}

func planInputRows(board *taskBoard, brief domain.WorkBrief) []domain.PlanInput {
	out := make([]domain.PlanInput, 0, len(brief.DependsOn))
	if len(brief.DependsOn) == 0 {
		return out
	}
	byID := make(map[string]int, len(board.Jobs))
	for i, job := range board.Jobs {
		byID[job.ID] = i
	}
	ref := func(id string) domain.PlanInputTask {
		j := board.Jobs[byID[id]]
		return domain.PlanInputTask{ID: id, Version: j.Version, State: j.State}
	}
	for _, id := range brief.DependsOn {
		row := domain.PlanInput{PlanInputTask: domain.PlanInputTask{ID: id}, Status: "missing"}
		i, ok := byID[id]
		if !ok || board.Jobs[i].Department != brief.Department || board.Jobs[i].Dispute != "" {
			out = append(out, row)
			continue
		}
		row.PlanInputTask = ref(id)
		row.Status = planInputStatus(board, i)
		if row.State == "cancelled" {
			retired, _ := retiredInput(board, byID, brief.Department, id)
			if next := retired.Replacement; next != "" && planInputStatus(board, byID[next]) != "retired" {
				replacement := ref(next)
				row.Replacement = &replacement
			}
			if stop := retired.StoppingTask; stop != "" && stop != id {
				stopping := ref(stop)
				row.Stopping = &stopping
			}
		}
		out = append(out, row)
	}
	return out
}
