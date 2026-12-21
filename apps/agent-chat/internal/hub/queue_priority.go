package hub

import (
	"context"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type plannerQueue struct {
	priority domain.Continuation
	waiting  []int
}

// A lead can be responsible for multiple departments without being allowed to execute.
func inspectQueue(board *taskBoard, id string, roster map[string]domain.Member, roles map[string][]string) plannerQueue {
	var q plannerQueue
	for _, j := range board.Jobs {
		if j.Worker == id && (j.State == "working" || j.State == "assigned" || j.State == "stopping") {
			q.priority = domain.Continuation{Action: "current", Reason: j.State, Task: j.ID, Version: j.Version}
			return q
		}
	}
	holds := board.queueStatus()
	occupied := board.occupiedSeats()
	for i, j := range board.Jobs {
		if j.State != "queued" {
			continue
		}
		lead, staff, _ := board.department(j.Department)
		hold := holds[j.ID]
		if lead != id || hold.DuplicateOf != "" || len(hold.WaitingFor) > 0 {
			continue
		}
		// Offering a handoff requires accepted inputs but does not reserve any writes.
		if j.From != "" && j.HandoffOffer == nil {
			q.priority = queuedStep(board, i)
			return q
		}
		if hold.BlockedBy != "" {
			continue
		}
		actionable := j.Dispute != ""
		for _, candidate := range append([]string{lead}, staff...) {
			m := roster[candidate]
			if occupied[candidate] || executionHold(candidate, m, roles) != "" || reviewerSeat(m, j.ReviewPolicy, roster) {
				continue
			}
			actionable = true
			break
		}
		if actionable {
			q.priority = queuedStep(board, i)
			return q
		}
		q.waiting = append(q.waiting, i)
	}
	return q
}

func reviewerSeat(m domain.Member, policy *domain.ReviewPolicy, roster map[string]domain.Member) bool {
	if policy == nil {
		return false
	}
	// Match peerContext in the Work controller, including seats without a conversation.
	identity := func(seat domain.Member) [2]string {
		client := policyLowerPath(strings.TrimFunc(seat.ClientType, workPolicySpace))
		ref := policyLowerPath(strings.TrimFunc(seat.ConversationRef, workPolicySpace))
		if ref == "" {
			ref = seat.MemberID
		}
		return [2]string{client, ref}
	}
	key := identity(m)
	for _, id := range policy.Reviewers {
		if peer, ok := roster[id]; id == m.MemberID || ok && key == identity(peer) {
			return true
		}
	}
	return false
}

func queuedStep(board *taskBoard, i int) domain.Continuation {
	job := &board.Jobs[i]
	return domain.Continuation{Action: "dispatch_existing", Reason: "queued", Task: job.ID, Version: job.Version}
}

// An unstaffed queue still owns its department and overlapping scope.
func (q plannerQueue) before(board *taskBoard, p domain.PreparedWork) (domain.Continuation, bool) {
	if q.priority.Action != "" {
		return q.priority, true
	}
	for _, i := range q.waiting {
		job := &board.Jobs[i]
		if job.Department == p.Department || writePathsOverlap(job.Writes, p.Writes) || slices.Contains(p.DependsOn, job.ID) {
			return queuedStep(board, i), true
		}
	}
	return domain.Continuation{}, false
}

func (q plannerQueue) first(board *taskBoard) domain.Continuation {
	if q.priority.Action == "" && len(q.waiting) > 0 {
		return queuedStep(board, q.waiting[0])
	}
	return q.priority
}

func (q plannerQueue) stillWaiting(board *taskBoard, step domain.Continuation) bool {
	return slices.ContainsFunc(q.waiting, func(i int) bool {
		j := &board.Jobs[i]
		return j.ID == step.Task && j.Version == step.Version
	})
}

func queueRoster(members []domain.Member) map[string]domain.Member {
	out := make(map[string]domain.Member, len(members))
	for _, m := range members {
		out[m.MemberID] = m
	}
	return out
}

func (s *Service) plannerWork(ctx context.Context, slug, id, session string) (domain.Room, *taskBoard, plannerQueue, error) {
	var empty plannerQueue
	room, board, roles, err := s.planningView(ctx, slug, id, session)
	if err != nil {
		return room, nil, empty, err
	}
	var roster map[string]domain.Member
	for _, job := range board.Jobs {
		if job.State != "queued" {
			continue
		}
		members, err := s.store.ListMembers(ctx, slug, false)
		if err != nil {
			return room, nil, empty, err
		}
		roster = queueRoster(members)
		break
	}
	return room, board, inspectQueue(board, id, roster, roles), nil
}
