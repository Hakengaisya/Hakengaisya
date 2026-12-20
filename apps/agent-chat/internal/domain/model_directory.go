package domain

import "time"

type ModelDirectory struct {
	ObservedAt time.Time    `json:"observed_at"`
	Entries    []ModelEntry `json:"entries"`
}

// Each entry is one invitation or one local agent. It makes no cross-server identity claim.
type ModelEntry struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Server   string      `json:"server"`
	ServerID string      `json:"server_id"`
	Kind     string      `json:"kind"`
	Role     string      `json:"role"`
	Work     []string    `json:"work"`
	Speech   string      `json:"speech"`
	Wake     string      `json:"wake"`
	Groups   []string    `json:"groups"`
	Seats    []ModelSeat `json:"seats"`
}

type ModelWork struct {
	Assigned  int `json:"assigned"`
	Working   int `json:"working"`
	Stopping  int `json:"stopping"`
	Reserved  int `json:"reserved"`
	Submitted int `json:"submitted"`
	Reviews   int `json:"reviews"`
}

type ModelSeat struct {
	AccessKind      string   `json:"access_kind,omitempty"`
	SourceRoom      string   `json:"source_room,omitempty"`
	Positions       []string `json:"positions,omitempty"`
	CommentsEnabled bool     `json:"comments_enabled,omitempty"`

	Tasks           *ModelWork   `json:"tasks,omitempty"`
	TurnsUsed       int          `json:"turns_used"`
	TurnLimit       int          `json:"turn_limit"`
	Channel         string       `json:"channel"`
	Room            string       `json:"room"`
	ChannelType     string       `json:"channel_type"`
	Client          string       `json:"client"`
	Model           string       `json:"model,omitempty"`
	Effort          string       `json:"effort,omitempty"`
	Status          MemberStatus `json:"status"`
	Listener        bool         `json:"listener"`
	Muted           bool         `json:"muted"`
	Held            bool         `json:"held"`
	Bound           bool         `json:"bound"`
	AutoWake        bool         `json:"auto_wake"`
	ResumeSupported bool         `json:"resume_supported"`
	WorkChannel     bool         `json:"work_channel"`
	Writable        bool         `json:"writable"`
	ReplyMode       string       `json:"reply_mode"`
}
