package domain

import "slices"

type WorkRequirements struct {
	TaskType   string `json:"task_type"`
	Difficulty string `json:"difficulty"`
}

func WorkTaskTypes() []string {
	return []string{"implementation", "debugging", "testing", "code-review", "research", "technical-product-design"}
}

func WorkDifficulties() []string {
	return []string{"routine", "standard", "complex"}
}

func (r WorkRequirements) Valid() bool {
	return slices.Contains(WorkTaskTypes(), r.TaskType) && slices.Contains(WorkDifficulties(), r.Difficulty)
}

// WorkBrief authorizes one delivery from a particular revision of one roadmap item.
type WorkBrief struct {
	Room              string            `json:"room"`
	MemberID          string            `json:"member_id"`
	SourceRoom        string            `json:"source_room"`
	Item              string            `json:"item"`
	ExpectedUpdatedAt string            `json:"expected_updated_at"`
	TodoRoom          string            `json:"todo_room"`
	Department        string            `json:"department"`
	Worker            string            `json:"worker"`
	Title             string            `json:"title"`
	Details           string            `json:"details"`
	Acceptance        string            `json:"acceptance"`
	Writes            []string          `json:"writes"`
	Requirements      *WorkRequirements `json:"requirements,omitempty"`
	Constraints       []string          `json:"constraints,omitempty"`
	DependsOn         []string          `json:"depends_on,omitempty"`
}

type PreparedWork struct {
	WorkBrief
	Round       int    `json:"round"`
	GoalVersion int    `json:"goal_version"`
	PlanID      string `json:"plan_id"`
	Held        bool   `json:"held,omitempty"`
	OwnerHeld   bool   `json:"owner_held,omitempty"`
}

type PlanCandidate struct {
	Steps      []DeliveryStep `json:"steps,omitempty"`
	Remaining  int            `json:"remaining_steps,omitempty"`
	NeedsScope bool           `json:"needs_scope"`
	Room       string         `json:"room"`
	Item       string         `json:"item"`
	Title      string         `json:"title"`
	UpdatedAt  string         `json:"updated_at"`
}

// UpcomingWork omits brief details, file scope, checklist references and session bindings.
type UpcomingWork struct {
	RetiredInputIDs []string `json:"retired_input_ids,omitempty"`
	GoalVersion     int      `json:"goal_version,omitempty"`
	CurrentGoal     int      `json:"current_goal,omitempty"`
	Title           string   `json:"title"`
	Department      string   `json:"department"`
	Worker          string   `json:"worker"`
	Reason          string   `json:"reason"`
	Task            string   `json:"task,omitempty"`
	Listening       bool     `json:"listening"`
}

// PlanSummary is private to the planner's current MCP seat.
type PlanSummary struct {
	UpcomingWork
	PlanID        string `json:"plan_id"`
	SourceRoom    string `json:"source_room"`
	Item          string `json:"item"`
	TodoRoom      string `json:"todo_room"`
	Held          bool   `json:"held,omitempty"`
	OwnerHeld     bool   `json:"owner_held,omitempty"`
	SourceTitle   string `json:"-"`
	TodoTitle     string `json:"-"`
	PendingTodo   string `json:"-"`
	BoardRevision int64  `json:"-"`
}

type OwnerUpcoming struct {
	UpcomingWork
	Reference   string `json:"reference"`
	OwnerHeld   bool   `json:"owner_held"`
	LeadHeld    bool   `json:"lead_held"`
	SourceTitle string `json:"source_title"`
	TodoTitle   string `json:"todo_title"`
}

type GoalPlan struct {
	Title      string `json:"title"`
	Department string `json:"department"`
	Goal       int    `json:"goal"`
	OwnerHeld  bool   `json:"owner_held,omitempty"`
	LeadHeld   bool   `json:"lead_held,omitempty"`
}

type GoalImpact struct {
	Room     string     `json:"room"`
	Goal     int        `json:"goal"`
	Revision int64      `json:"revision"`
	Plans    []GoalPlan `json:"plans"`
}

type AffectedPlan struct {
	Title     string `json:"title"`
	Worker    string `json:"worker"`
	Via       string `json:"via"`
	Depth     int    `json:"depth"`
	OwnerHeld bool   `json:"owner_held,omitempty"`
	LeadHeld  bool   `json:"lead_held,omitempty"`
}

type PlanImpact struct {
	Room       string         `json:"room"`
	Task       string         `json:"task"`
	Version    int            `json:"version"`
	Revision   int64          `json:"revision"`
	Department string         `json:"department"`
	Plans      []AffectedPlan `json:"plans"`
}

type OwnerTodo struct {
	Project   string `json:"project"`
	Reference string `json:"reference"`
	Revision  int64  `json:"revision"`
	Room      string `json:"room"`
	Item      string `json:"item"`
}

type PlanEvidence struct {
	Room         string           `json:"room"`
	PlanID       string           `json:"plan_id,omitempty"`
	Reference    string           `json:"reference,omitempty"`
	Department   string           `json:"department"`
	Worker       string           `json:"worker"`
	Revision     int64            `json:"revision"`
	Reason       string           `json:"reason"`
	Requirements WorkRequirements `json:"requirements"`
	Members      []SeatEvidence   `json:"members"`
}

type PlanInputChange struct {
	Retired     string `json:"retired"`
	Replacement string `json:"replacement"`
}

type PlanInputTask struct {
	ID      string `json:"id"`
	Version int    `json:"version,omitempty"`
	State   string `json:"state,omitempty"`
}

type PlanInput struct {
	PlanInputTask
	Status      string         `json:"status"`
	Replacement *PlanInputTask `json:"replacement,omitempty"`
	Stopping    *PlanInputTask `json:"stopping,omitempty"`
}

// SavedBrief is available only to the original planner on an explicit MCP read.
type SavedBrief struct {
	PlanID      string    `json:"plan_id"`
	Revision    int64     `json:"revision"`
	GoalVersion int       `json:"goal_version"`
	CurrentGoal int       `json:"current_goal"`
	Round       int       `json:"round"`
	Held        bool      `json:"held"`
	OwnerHeld   bool      `json:"owner_held"`
	Brief       WorkBrief `json:"brief"`
}

func (p PreparedWork) Snapshot(revision int64, currentGoal int) SavedBrief {
	return SavedBrief{PlanID: p.PlanID, Revision: revision, GoalVersion: p.GoalVersion, CurrentGoal: currentGoal,
		Round: p.Round, Held: p.Held, OwnerHeld: p.OwnerHeld, Brief: p.WorkBrief}
}

type PlanInputs struct {
	Room       string      `json:"room"`
	PlanID     string      `json:"plan_id"`
	Department string      `json:"department"`
	Revision   int64       `json:"revision"`
	Inputs     []PlanInput `json:"inputs"`
}

type PlanPage struct {
	Room      string        `json:"room"`
	Plans     []PlanSummary `json:"plans"`
	NextAfter string        `json:"next_after,omitempty"`
}

type Continuation struct {
	// Only used to order simultaneous foreground results across joined projects.
	NeedsStaff bool            `json:"-"`
	Room       string          `json:"room"`
	Action     string          `json:"action"`
	Reason     string          `json:"reason,omitempty"`
	PlanID     string          `json:"plan_id,omitempty"`
	Task       string          `json:"task,omitempty"`
	Todo       string          `json:"todo,omitempty"`
	Version    int             `json:"version,omitempty"`
	Candidates []PlanCandidate `json:"candidates,omitempty"`
}
