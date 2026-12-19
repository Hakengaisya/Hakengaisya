package domain

// PendingDecision links to a card or a direct Work review. Opening it rechecks access
// and delivery evidence. The list never grants authority to decide.
type PendingDecision struct {
	Room     string `json:"room"`
	ID       string `json:"question_id,omitempty"`
	Seq      int64  `json:"message_seq,omitempty"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Action   string `json:"action"`
	Blocking bool   `json:"blocking,omitempty"`
	Project  string `json:"project,omitempty"`
	Task     string `json:"task,omitempty"`
	Version  int    `json:"version,omitempty"`
}
