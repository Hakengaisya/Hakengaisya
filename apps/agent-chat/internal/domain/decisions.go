package domain

// PendingDecision links to a card, a direct Work review or a seat request. Opening it rechecks access
// and delivery evidence. The list never grants authority to decide.
type PendingDecision struct {
	Department string `json:"department,omitempty"`
	Current    int    `json:"current_capacity,omitempty"`
	Requested  int    `json:"requested_capacity,omitempty"`
	Room       string `json:"room"`
	ID         string `json:"question_id,omitempty"`
	Seq        int64  `json:"message_seq,omitempty"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	AuthorSeat string `json:"author_seat,omitempty"`
	Action     string `json:"action"`
	Blocking   bool   `json:"blocking,omitempty"`
	Project    string `json:"project,omitempty"`
	Task       string `json:"task,omitempty"`
	Version    int    `json:"version,omitempty"`
}
