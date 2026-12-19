package domain

import "encoding/json"

// MessageSource is a same-channel reference. It never carries chat content.
type MessageSource struct {
	Room      string `json:"room"`
	ID        int64  `json:"id"`
	Seq       int64  `json:"seq"`
	CreatedAt string `json:"created_at"`
	EditedAt  string `json:"edited_at,omitempty"`
}

// CompanyCommit is built by the Hub after the policy engine validates a room action.
type CompanyCommit struct {
	MessageSource     *MessageSource
	ChangedDeliveries []string
	ChangedVerdicts   []string
	Delivery          *DeliveryWrite
	Source            *ChecklistSource
	ChangedRoadmaps   []string
	// UnreportedUsage is set when a committed submission stated no token counts.
	UnreportedUsage bool
	ID              string
	Revision        int64
	Board           json.RawMessage
	Targets         []string
	Roster          []Member
	Session         string
	MemberBoard     bool
	Runner          bool
	LeadSeats       []string
	InvitedSeats    []string
	WorkRoles       map[string][]string
	Action          json.RawMessage
}

type ClaimHint struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

type CompanyReceipt struct {
	// The current task snapshot can be newer than a replayed event.
	Version     int        `json:"version,omitempty"`
	GoalVersion int        `json:"goal_version,omitempty"`
	State       string     `json:"state,omitempty"`
	NextClaim   *ClaimHint `json:"next_claim,omitempty"`
	ID          string     `json:"id,omitempty"`
	Seq         int64      `json:"seq"`
	Revision    int64      `json:"revision"`
	Reused      bool       `json:"reused"`
}

// ChecklistSource is set by a validated conversion, never by a client action field.
type ChecklistSource struct {
	Room  string
	Item  string
	Round int
}

// TaskEntry is one Work task as the task list shows it across a server's channels.
type TaskEntry struct {
	Requirements   json.RawMessage       `json:"requirements,omitempty"`
	GoalVersion    int                   `json:"goal_version"`
	MessageSeq     int64                 `json:"message_seq,omitempty"`
	LinkCandidate  *RoadmapLinkCandidate `json:"link_candidate,omitempty"`
	Room           string                `json:"room"`
	RoomTitle      string                `json:"room_title"`
	ID             string                `json:"id"`
	Version        int                   `json:"version"`
	Title          string                `json:"title"`
	Acceptance     string                `json:"acceptance"`
	Department     string                `json:"department"`
	DepartmentName string                `json:"department_name"`
	State          string                `json:"state"`
	Worker         string                `json:"worker,omitempty"`
	WorkerName     string                `json:"worker_name,omitempty"`
	Reviewer       string                `json:"reviewer,omitempty"`
	ReviewerName   string                `json:"reviewer_name,omitempty"`
	// CanClaim tells the caller it may claim the task now; the claim itself decides.
	CanClaim     bool     `json:"can_claim"`
	WaitingFor   []string `json:"waiting_for,omitempty"`
	BlockedBy    string   `json:"blocked_by,omitempty"`
	DuplicateOf  string   `json:"duplicate_of,omitempty"`
	AwaitingLead bool     `json:"awaiting_lead,omitempty"`
	// Roadmap is the checklist item the task came from, when the caller may see that channel.
	Roadmap *TaskSource `json:"roadmap,omitempty"`
}

type TaskSource struct {
	Room  string `json:"room"`
	Item  string `json:"item"`
	Title string `json:"title"`
}

// RoadmapTask is a Work task made from a roadmap item, as the item shows it.
type RoadmapTask struct {
	Round int    `json:"round"`
	Room  string `json:"room"`
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// The opening event distinguishes a recreated project with the same room and task IDs.
type RoadmapLinkCandidate struct {
	ID             string `json:"id"`
	Version        int    `json:"version"`
	ProjectOpening int64  `json:"project_opening"`
}

type RoadmapLinkInput struct {
	RoadmapLinkCandidate
	ExpectedUpdatedAt string `json:"expected_updated_at"`
}

type RoadmapSyncHint struct {
	Task   RoadmapLinkCandidate `json:"task"`
	State  string               `json:"state"`
	Action string               `json:"action"`
}

// RoadmapTaskInput turns a roadmap item into a task in a Work channel's department.
type RoadmapTaskInput struct {
	Requirements json.RawMessage   `json:"requirements,omitempty"`
	GoalVersion  *int              `json:"goal_version,omitempty"`
	Existing     *RoadmapLinkInput `json:"existing,omitempty"`
	ReviewPolicy *ReviewPolicy     `json:"review_policy,omitempty"`
	AfterCancel  string            `json:"after_cancel,omitempty"`
	Member       string            `json:"member,omitempty"`
	Room         string            `json:"room"`
	Department   string            `json:"department"`
	Title        string            `json:"title,omitempty"`
	Acceptance   string            `json:"acceptance"`
	Constraints  []string          `json:"constraints,omitempty"`
	Writes       []string          `json:"writes,omitempty"`
}

type RoadmapTaskResult struct {
	Room    string      `json:"room"`
	ID      string      `json:"id"`
	Item    RoadmapItem `json:"item"`
	Company CompanyView `json:"company"`
}

type SeatEvidence struct {
	Member       string        `json:"member"`
	Availability string        `json:"availability"`
	Submissions  int           `json:"submissions"`
	Rework       int           `json:"rework"`
	Accepted     AcceptedUsage `json:"accepted"`
}

type AssignmentEvidence struct {
	Room         string          `json:"room"`
	Task         string          `json:"task"`
	Version      int             `json:"version"`
	Revision     int64           `json:"revision"`
	Requirements json.RawMessage `json:"requirements"`
	Members      []SeatEvidence  `json:"members"`
}

type CompanyView struct {
	RoadmapSyncHint []RoadmapSyncHint       `json:"roadmap_sync_hint,omitempty"`
	Approvals       map[string]DeliveryCard `json:"approvals,omitempty"`
	Dispatch        json.RawMessage         `json:"dispatch,omitempty"`
	LeadSeats       []string                `json:"lead_seats"`
	InvitedSeats    []string                `json:"invited_seats"`
	// WorkRoles maps every invitation seat to its resolved work roles (D50).
	WorkRoles map[string][]string `json:"work_roles"`
	// ReviewSeats lists the room's members who may review: the owner, seats outside an
	// invitation and invitation seats holding the review role.
	ReviewSeats []string        `json:"review_seats"`
	Receipt     *CompanyReceipt `json:"receipt,omitempty"`
	Revision    int64           `json:"revision"`
	Board       json.RawMessage `json:"board"`
}
