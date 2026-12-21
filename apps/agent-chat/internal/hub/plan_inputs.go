package hub

import (
	"context"
	"encoding/json"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// PreparedInputs keeps planning details out of the shared queue and ordinary inbox.
func (s *Service) PreparedInputs(ctx context.Context, slug, id, session, planID string) (domain.PlanInputs, error) {
	var empty domain.PlanInputs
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
		inputs := planInputRows(&board, p.WorkBrief)
		if _, err = s.plannerAccess(ctx, slug, id, session); err != nil {
			return empty, err
		}
		return domain.PlanInputs{Room: slug, PlanID: planID, Department: p.Department, Revision: view.Revision, Inputs: inputs}, nil
	}
	return empty, planProblem("Choose a current plan you manage in this channel.")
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
