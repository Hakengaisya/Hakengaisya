package domain

// ProjectView links boards without sharing their memberships, goals or task IDs.
type ProjectView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	ServerID string   `json:"server_id"`
	Revision int64    `json:"revision,omitempty"`
	Rooms    []string `json:"rooms"`
}

type ProjectViewInput struct {
	Name     string   `json:"name"`
	ServerID string   `json:"server_id"`
	Revision int64    `json:"revision"`
	Rooms    []string `json:"rooms"`
}
