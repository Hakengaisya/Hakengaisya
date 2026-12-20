package domain

// WorkTopology is a live projection. All task, department and seat references are room-local.
type WorkTopology struct {
	Projects []ProjectView    `json:"projects"`
	ServerID string           `json:"server_id"`
	People   []TopologyPerson `json:"people"`
	Rooms    []TopologyRoom   `json:"rooms"`
}

type TopologyPerson struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Seats []TopologySeat `json:"seats"`
}

type TopologyWake struct {
	VisibleSeq int64  `json:"visible_seq,omitempty"`
	Seq        int64  `json:"seq"`
	State      string `json:"state"`
	RecordedAt string `json:"recorded_at,omitempty"`
}

type TopologyDelivery struct {
	Wake            *TopologyWake `json:"wake,omitempty"`
	Read            int64         `json:"read"`
	Delivered       int64         `json:"delivered"`
	ListenerStarted bool          `json:"listener_started"`
	AutoWake        bool          `json:"auto_wake"`
}

type TopologySeat struct {
	WorkRoles      *[]string         `json:"work_roles,omitempty"`
	Delivery       *TopologyDelivery `json:"delivery,omitempty"`
	Room           string            `json:"room"`
	MemberID       string            `json:"member_id"`
	Status         MemberStatus      `json:"status"`
	ListenerActive bool              `json:"listener_active"`
	CanExecute     bool              `json:"can_execute"`
	Muted          bool              `json:"muted"`
	ChatOnly       bool              `json:"chat_only"`
}

type TopologyRoom struct {
	Upcoming    []UpcomingWork       `json:"upcoming,omitempty"`
	GoalVersion int                  `json:"goal_version,omitempty"`
	Room        string               `json:"room"`
	Title       string               `json:"title"`
	Held        bool                 `json:"held"`
	Director    string               `json:"director"`
	Departments []TopologyDepartment `json:"departments"`
	Tasks       []TopologyTask       `json:"tasks"`
}

type TopologySeatAction struct {
	Operation  string `json:"operation"`
	Revision   int    `json:"revision"`
	Supervisor string `json:"supervisor"`
}

type TopologyRelease struct {
	Revision int64    `json:"revision"`
	Members  []string `json:"members"`
}

type TopologyDepartment struct {
	Release       *TopologyRelease    `json:"release,omitempty"`
	SeatAction    *TopologySeatAction `json:"seat_action,omitempty"`
	StaffRevision *int                `json:"staff_revision,omitempty"`

	Capacity  *int     `json:"capacity,omitempty"`
	Requested int      `json:"requested_capacity,omitempty"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Lead      string   `json:"lead"`
	Parent    string   `json:"parent"`
	Staff     []string `json:"staff"`
}

type RetiredInput struct {
	StoppingTask string `json:"stopping_task,omitempty"`
	ID           string `json:"id"`
	Reason       string `json:"reason"`
	Replacement  string `json:"replacement,omitempty"`
}

type TopologyRevision struct {
	ID               string `json:"id"`
	Version          int    `json:"version"`
	Revision         int    `json:"revision"`
	Worker           string `json:"worker,omitempty"`
	StopRevision     int    `json:"stop_revision,omitempty"`
	SameConversation bool   `json:"same_conversation,omitempty"`
}

type TopologyChecklist struct {
	Room string `json:"room"`
	Item string `json:"item"`
}

type TopologyFollowUp struct {
	CanSend bool  `json:"can_send"`
	Count   int   `json:"count"`
	Oldest  int64 `json:"oldest_seq,omitempty"`
}

type TopologyTask struct {
	CanAssign      bool               `json:"can_assign,omitempty"`
	FollowUp       *TopologyFollowUp  `json:"follow_up,omitempty"`
	MessageSeq     int64              `json:"message_seq,omitempty"`
	MessageChanged bool               `json:"message_changed,omitempty"`
	Checklist      *TopologyChecklist `json:"checklist,omitempty"`

	GoalVersion   int               `json:"goal_version"`
	NextGoal      int               `json:"next_goal_version,omitempty"`
	Prior         *TopologyRevision `json:"prior,omitempty"`
	CanRevise     bool              `json:"can_revise,omitempty"`
	ChangePending bool              `json:"change_pending,omitempty"`
	Retired       []RetiredInput    `json:"retired_inputs,omitempty"`
	ID            string            `json:"id"`
	Version       int               `json:"version"`
	Title         string            `json:"title"`
	State         string            `json:"state"`
	Worker        string            `json:"worker"`
	Replacement   string            `json:"replacement,omitempty"`
	Reviewer      string            `json:"reviewer"`
	PeerReview    bool              `json:"peer_review,omitempty"`
	Department    string            `json:"department"`
	DependsOn     []string          `json:"depends_on"`
	From          string            `json:"from"`
	WaitingFor    []string          `json:"waiting_for,omitempty"`
	BlockedBy     string            `json:"blocked_by,omitempty"`
	DuplicateOf   string            `json:"duplicate_of,omitempty"`
	Wait          *TaskWait         `json:"wait,omitempty"`
}
