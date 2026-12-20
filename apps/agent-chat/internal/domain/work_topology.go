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

type TopologySeat struct {
	Room           string       `json:"room"`
	MemberID       string       `json:"member_id"`
	Status         MemberStatus `json:"status"`
	ListenerActive bool         `json:"listener_active"`
	CanExecute     bool         `json:"can_execute"`
	Muted          bool         `json:"muted"`
	ChatOnly       bool         `json:"chat_only"`
}

type TopologyRoom struct {
	Room        string               `json:"room"`
	Title       string               `json:"title"`
	Held        bool                 `json:"held"`
	Director    string               `json:"director"`
	Departments []TopologyDepartment `json:"departments"`
	Tasks       []TopologyTask       `json:"tasks"`
}

type TopologyDepartment struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Lead   string   `json:"lead"`
	Parent string   `json:"parent"`
	Staff  []string `json:"staff"`
}

type TopologyTask struct {
	ID          string    `json:"id"`
	Version     int       `json:"version"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	Worker      string    `json:"worker"`
	Replacement string    `json:"replacement,omitempty"`
	Reviewer    string    `json:"reviewer"`
	PeerReview  bool      `json:"peer_review,omitempty"`
	Department  string    `json:"department"`
	DependsOn   []string  `json:"depends_on"`
	From        string    `json:"from"`
	WaitingFor  []string  `json:"waiting_for,omitempty"`
	BlockedBy   string    `json:"blocked_by,omitempty"`
	DuplicateOf string    `json:"duplicate_of,omitempty"`
	Wait        *TaskWait `json:"wait,omitempty"`
}
