package hub

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type taskRequirements struct {
	Kind       string `json:"task_type"`
	Difficulty string `json:"difficulty"`
}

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
	for _, team := range board.Departments {
		if team.ID == job.Department && (a == nil || team.Lead == a.Seats[room.Slug]) {
			ids = append([]string{team.Lead}, team.Staff...)
			break
		}
	}
	if len(ids) == 0 {
		return empty, denied
	}
	var requirements taskRequirements
	if json.Unmarshal(job.Requirements, &requirements) != nil || requirements.Kind == "" || requirements.Difficulty == "" {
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
	result := compareSeats(&board, job.Department, ids, requirements, members, events, job.ReviewPolicy, view.WorkRoles)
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
	return domain.AssignmentEvidence{Room: room.Slug, Task: job.ID, Version: job.Version, Revision: view.Revision, Requirements: job.Requirements, Members: result}, nil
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
