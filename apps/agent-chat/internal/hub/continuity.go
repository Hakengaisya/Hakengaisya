package hub

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func planProblem(msg string) error {
	return domain.NewError(domain.ErrInvalidArgument, msg, "Refresh company_inbox and the source checklists.")
}

func roomHeld(r domain.Room) bool {
	return r.Archived || r.Paused || r.MaxAutoTurns > 0 && r.AutoTurnsUsed >= r.MaxAutoTurns
}

func (s *Service) planningSeat(ctx context.Context, room, id, session string) (domain.Room, *taskBoard, error) {
	var empty domain.Room
	a := domain.Scope(ctx)
	if a == nil || session == "" || !a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) ||
		id == "" || a.Seats[room] != id || !a.Writable[room] {
		return empty, nil, planProblem("Join the project with planning and dispatch roles.")
	}
	fresh, err := s.ResolveAccess(ctx, a.Digest)
	if err != nil || fresh.ID != a.ID || fresh.ServerID != a.ServerID || fresh.Role != a.Role ||
		!maps.Equal(fresh.Seats, a.Seats) || !maps.Equal(fresh.Writable, a.Writable) || !slices.Equal(fresh.Work, a.Work) {
		return empty, nil, planProblem("Access changed.")
	}
	r, err := s.store.GetRoom(ctx, room)
	if err != nil || !a.Allows(r) || checkWorkChannel(r) != nil {
		return empty, nil, planProblem("Select an accessible project.")
	}
	actor, err := s.store.GetMember(ctx, room, id)
	if err != nil || actor.MCPSessionID != session || actor.Muted || actor.Removed || actor.IsHuman || actor.Status == domain.StatusOffline {
		return empty, nil, planProblem("Rejoin with your current project seat.")
	}
	board, err := (&boards{s: s}).get(ctx, room)
	if err != nil {
		return empty, nil, err
	}
	for _, d := range board.Departments {
		if d.Lead == id {
			return r, board, nil
		}
	}
	return empty, nil, planProblem("Only this department's lead can prepare its next assignment.")
}

func leadCanAssign(board *taskBoard, b domain.WorkBrief) bool {
	lead, staff, found := board.department(b.Department)
	return found && lead == b.MemberID && (lead == b.Worker || slices.Contains(staff, b.Worker))
}

func normalizeBriefPaths(values []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		path := strings.TrimRight(strings.ReplaceAll(value, "\\", "/"), "/")
		if path != strings.TrimSpace(path) || path == "" || len(path) >= 256 || strings.ContainsAny(path, "?:*\x00") || seen[strings.ToLower(path)] {
			return nil, planProblem("Use unique workspace-relative paths.")
		}
		for _, part := range strings.Split(path, "/") {
			if part == "" || part == "." || part == ".." {
				return nil, planProblem("Use exact workspace-relative paths.")
			}
		}
		seen[strings.ToLower(path)] = true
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
	b.Writes, err = normalizeBriefPaths(b.Writes)
	if err != nil {
		return result, err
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
	if err = s.store.PrepareWork(ctx, p, session); err != nil {
		return result, err
	}
	result.PlanID = p.PlanID
	return result, nil
}

func (s *Service) WithdrawWork(ctx context.Context, room, id, session, planID string) (domain.Continuation, error) {
	out := domain.Continuation{Room: room, Action: "withdrawn", PlanID: planID}
	if _, _, err := s.planningSeat(ctx, room, id, session); err != nil {
		return out, err
	}
	return out, s.store.WithdrawWorkPlan(ctx, room, planID)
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
	r, board, err := s.planningSeat(ctx, room, id, session)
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
	holds := board.queueStatus()
	for _, j := range board.Jobs {
		if j.Worker == id && (j.State == "working" || j.State == "assigned" || j.State == "stopping") {
			out.Action, out.Reason, out.Task, out.Version = "current", j.State, j.ID, j.Version
			return out, nil
		}
	}
	for _, j := range board.Jobs {
		lead, _, _ := board.department(j.Department)
		if j.State == "queued" && lead == id {
			if _, held := holds[j.ID]; !held {
				out.Action, out.Reason, out.Task, out.Version = "dispatch_existing", "queued", j.ID, j.Version
				return out, nil
			}
		}
	}
	if len(plans) == 0 {
		out.Action, out.Reason = "idle", "no_eligible_source"
		rooms, err := s.store.ListRooms(ctx, false)
		if err != nil {
			return out, err
		}
		for _, candidate := range rooms {
			if candidate.ChannelType != "roadmap" || roomHeld(candidate) || !domain.Scope(ctx).CanWrite(candidate) {
				continue
			}
			list, err := s.store.PlanCandidates(ctx, candidate.Slug)
			if err != nil {
				return out, err
			}
			if len(list) > 0 {
				out.Action, out.Reason = "plan", "inspect_pending_items"
				out.Candidates = append(out.Candidates, list...)
			}
			if len(out.Candidates) >= 8 {
				out.Candidates = out.Candidates[:8]
				break
			}
		}
		if _, _, err = s.planningSeat(ctx, room, id, session); err != nil {
			return domain.Continuation{}, err
		}
		return out, nil
	}
	var first domain.Continuation
	for _, p := range plans {
		next, err := s.tryPrepared(ctx, board, p, session, advance)
		if err != nil {
			return domain.Continuation{}, err
		}
		if next.Action != "held" {
			return next, nil
		}
		if first.Room == "" {
			first = next
		}
	}
	return first, nil
}

func (s *Service) tryPrepared(ctx context.Context, tb *taskBoard, p domain.PreparedWork, session string, advance bool) (domain.Continuation, error) {
	result := domain.Continuation{Room: p.Room, PlanID: p.PlanID, Action: "held", Reason: "scope_changed"}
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
	if err := s.store.CheckPrepared(ctx, p, session); err != nil {
		result.Reason = "source_changed"
		return result, nil
	}
	items, err := s.store.Roadmap(ctx, p.TodoRoom)
	if err != nil {
		return result, err
	}
	for _, item := range items {
		if item.Status != domain.RoadmapDone && item.ArchivedAt == nil {
			result.Action, result.Reason, result.Todo = "dispatch_existing", "todo_pending", item.ID
			return result, nil
		}
	}
	if tb.occupiedSeats()[p.Worker] {
		result.Reason = "worker_busy"
		return result, nil
	}
	worker, err := s.store.GetMember(ctx, p.Room, p.Worker)
	if err != nil || worker.Removed || worker.Muted || worker.Status == domain.StatusOffline || managedClient(worker.ClientType) {
		result.Reason = "worker_unavailable"
		return result, nil
	}
	view, err := s.store.Company(ctx, p.Room)
	if err != nil {
		return result, err
	}
	if roles, ok := view.WorkRoles[p.Worker]; ok && !slices.Contains(roles, domain.WorkExecute) {
		result.Reason = "worker_missing_execute"
		return result, nil
	}
	if conflict := reservedBy(tb, p.Writes); conflict != "" {
		result.Reason, result.Task = "write_conflict", conflict
		return result, nil
	}
	if !advance {
		result.Action, result.Reason = "advance", "ready"
		return result, nil
	}
	source := &domain.ChecklistSource{Room: p.TodoRoom, Prepared: &p}
	change, _ := json.Marshal(map[string]any{"op": "create", "request_id": p.PlanID, "department": p.Department,
		"goal_version": p.GoalVersion, "worker": p.Worker, "title": p.Title, "acceptance": p.Acceptance, "writes": p.Writes})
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
