package domain

type DismissalCandidate struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Staff bool   `json:"staff,omitempty"`
}
type DismissalRole struct {
	TopLevel   bool                 `json:"top_level,omitempty"`
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	Candidates []DismissalCandidate `json:"candidates,omitempty"`
}
type DismissalSeat struct {
	Former    bool            `json:"former,omitempty"`
	Room      string          `json:"room"`
	Title     string          `json:"title"`
	Member    string          `json:"member"`
	Name      string          `json:"name"`
	Positions []DismissalRole `json:"positions,omitempty"`
	Staff     []string        `json:"staff,omitempty"`
	Stopping  []string        `json:"stopping,omitempty"`
	Requeue   []string        `json:"requeue,omitempty"`
	Review    []string        `json:"review,omitempty"`
	Plans     int             `json:"plans,omitempty"`
	Stamp     string          `json:"stamp"`
}
type DismissalPreview struct {
	Server     string          `json:"server"`
	Invitation string          `json:"invitation,omitempty"`
	Name       string          `json:"name,omitempty"`
	Seats      []DismissalSeat `json:"seats"`
}
type DismissalSelection struct {
	Member     string            `json:"member"`
	Stamp      string            `json:"stamp"`
	Successors map[string]string `json:"successors,omitempty"`
}
type DismissalRequest struct {
	Server     string               `json:"server"`
	Invitation string               `json:"invitation,omitempty"`
	Selected   []DismissalSelection `json:"selected"`
}
