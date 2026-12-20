package hub

import (
	"encoding/json"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Recheck the projection on every retry. The write transaction verifies the board revision and channel hold.
func checkTopologyAction(room domain.Room, view domain.CompanyView, viewer *domain.Access, change json.RawMessage) error {
	var action struct {
		Op         string `json:"op"`
		ID         string `json:"id"`
		Member     string `json:"member"`
		Department string `json:"department"`
		Version    *int   `json:"version"`
		Topology   struct {
			Server      string `json:"server"`
			Room        string `json:"room"`
			TaskGoal    int    `json:"task_goal"`
			ChannelGoal int    `json:"channel_goal"`
			Lead        string `json:"lead"`
			Supervisor  string `json:"supervisor"`
			Capacity    int    `json:"capacity"`
		} `json:"topology"`
	}
	stale := func(message string) error {
		return domain.NewError(domain.ErrInvalidArgument, message, "Refresh Work topology and reopen the current selection.")
	}
	if err := json.Unmarshal(change, &action); err != nil {
		return stale("Invalid topology selection.")
	}
	ref := action.Topology
	if action.Version == nil || ref.Server != room.ServerID || ref.Room != room.Slug || action.Department == "" {
		return stale("The topology selection is invalid or belongs to another channel.")
	}
	if roomHeld(room) {
		return stale("The channel is on hold.")
	}
	var board taskBoard
	if len(view.Board) == 0 || json.Unmarshal(view.Board, &board) != nil {
		return stale("The Work board is unavailable.")
	}
	graph := projectTopology(room, &board, nil, viewer)
	switch action.Op {
	case "assign":
		if ref.ChannelGoal != graph.GoalVersion {
			return stale("The channel goal changed before assignment.")
		}
		for _, job := range graph.Tasks {
			if job.ID == action.ID && job.Department == action.Department && job.Version == *action.Version &&
				job.GoalVersion == ref.TaskGoal && job.CanAssign {
				return nil
			}
		}
		return stale("The task changed or is no longer ready for assignment.")
	case "staff":
		if roles, invited := view.WorkRoles[action.Member]; action.Member == "" || invited && !slices.Contains(roles, domain.WorkExecute) {
			return stale("Choose an employee with execution access.")
		}
		supervisor := map[string]string{"": graph.Director}
		for _, team := range graph.Departments {
			supervisor[team.ID] = team.Lead
		}
		for _, team := range graph.Departments {
			if team.ID == action.Department && team.Lead == ref.Lead && team.StaffRevision != nil &&
				*team.StaffRevision == *action.Version && supervisor[team.Parent] == ref.Supervisor &&
				team.Capacity != nil && *team.Capacity == ref.Capacity {
				return nil
			}
		}
		return stale("The team changed or has no vacant staff seat.")
	case "capacity", "request_capacity", "withdraw_capacity", "approve_capacity", "decline_capacity":
		op := action.Op
		if op == "approve_capacity" || op == "decline_capacity" {
			op = "review_capacity"
		}
		for _, team := range graph.Departments {
			step := team.SeatAction
			if team.ID == action.Department && team.Lead == ref.Lead && step != nil &&
				step.Supervisor == ref.Supervisor && step.Revision == *action.Version && step.Operation == op {
				return nil
			}
		}
		return stale("The department or seat request changed before confirmation.")
	default:
		return stale("This action does not support a topology selection.")
	}
}
