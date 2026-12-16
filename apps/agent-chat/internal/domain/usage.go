package domain

import "time"

const (
	// UsageSubmitted marks figures the worker stated when submitting a task, or none at all.
	UsageSubmitted = "submit"
	// UsageSessionLog marks figures the Hub read from the worker's local CLI session log.
	UsageSessionLog = "session_log"
)

// TaskUsageSource is visible only in the local owner's settings.
type TaskUsageSource struct {
	MemberID string `json:"member_id"`
	Name     string `json:"name"`
	Client   string `json:"client_type"`
	Session  string `json:"conversation_ref"`
	Enabled  bool   `json:"enabled"`
}

type TaskUsageSetting struct {
	MemberID string `json:"member_id"`
	Client   string `json:"client_type"`
	Session  string `json:"conversation_ref"`
	Enabled  *bool  `json:"enabled"`
}

// UsageEvent is one committed task submission. A nil figure was not reported.
type UsageEvent struct {
	At                time.Time
	InputTokens       *int64
	CachedInputTokens *int64
	OutputTokens      *int64
	CostUSD           *float64
	WallSeconds       *float64
	Room              string
	Source            string
	Task              string
	Department        string
	MemberID          string
	ClientType        string
	TaskVersion       int
	Attempt           int
}

// UsageQuery narrows a summary. An empty field does not filter.
type UsageQuery struct {
	From       time.Time
	To         time.Time
	ServerID   string
	Room       string
	Department string
	Member     string
	Task       string
	// GroupBy is "", room, department, member, task or client.
	GroupBy string
}

// UsageBound reads an optional RFC 3339 time for From or To.
func UsageBound(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, NewError(ErrInvalidArgument, "Use an RFC 3339 time such as 2026-12-01T00:00:00Z.", "")
	}
	return t, nil
}

// UsageTotals sums only reported figures; each count says how many submissions a sum covers.
type UsageTotals struct {
	// CacheHitRate is cached input over input, across submissions that reported both. Nil when none did.
	CacheHitRate *float64 `json:"cache_hit_rate"`
	Submissions  int      `json:"submissions"`
	// Rework counts submissions after the task's first one.
	Rework int `json:"rework"`
	// FromSessionLog counts submissions whose figures the Hub read from a local session log.
	FromSessionLog    int     `json:"from_session_log"`
	InputReported     int     `json:"input_reported"`
	InputTokens       int64   `json:"input_tokens"`
	OutputReported    int     `json:"output_reported"`
	OutputTokens      int64   `json:"output_tokens"`
	CacheReported     int     `json:"cache_reported"`
	CachedInputTokens int64   `json:"cached_input_tokens"`
	CacheInputTokens  int64   `json:"cache_input_tokens"`
	CostReported      int     `json:"cost_reported"`
	CostUSD           float64 `json:"cost_usd"`
	WallReported      int     `json:"wall_reported"`
	WallSeconds       float64 `json:"wall_seconds"`
}

type UsageGroup struct {
	Key   string `json:"key"`
	Room  string `json:"room,omitempty"`
	Label string `json:"label,omitempty"`
	UsageTotals
}

type UsageSummary struct {
	From     *time.Time `json:"from,omitempty"`
	To       *time.Time `json:"to,omitempty"`
	ServerID string     `json:"server_id"`
	// Scope is owner, lead (channels where the invitation holds a seat) or self (own submissions only).
	Scope   string       `json:"scope"`
	GroupBy string       `json:"group_by,omitempty"`
	Groups  []UsageGroup `json:"groups,omitempty"`
	Total   UsageTotals  `json:"total"`
}
