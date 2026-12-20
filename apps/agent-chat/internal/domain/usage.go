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
	Accepted          bool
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
	Project         string
	IncludeProjects bool
	From            time.Time
	To              time.Time
	ServerID        string
	Room            string
	Department      string
	Member          string
	Task            string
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

// UsageSessionSeat is a seat whose consent covers its connected CLI session. First is when the
// owner first allowed counting through it; Since is when the current reading began, zero once
// the owner stopped it.
type UsageSessionSeat struct {
	First    time.Time
	Since    time.Time
	Room     string
	MemberID string
	Name     string
	Client   string
	Session  string
}

// UsageCall is one model call read from a counted session's log. Only these numbers are kept.
type UsageCall struct {
	At                time.Time
	CachedInputTokens *int64
	CostUSD           *float64
	ID                string
	InputTokens       int64
	OutputTokens      int64
}

// UsageSessionSource is a seat the owner connected to a CLI session, and whether everything
// that session logs is counted.
type UsageSessionSource struct {
	// Since is when the owner allowed counting; nothing logged earlier is read.
	Since *time.Time `json:"since,omitempty"`
	// CollectedUntil is how far the stored calls reach. Absent before the first collection.
	CollectedUntil  *time.Time `json:"collected_until,omitempty"`
	MemberID        string     `json:"member_id"`
	Name            string     `json:"name"`
	ClientType      string     `json:"client_type"`
	ConversationRef string     `json:"conversation_ref"`
	Enabled         bool       `json:"enabled"`
	// Readable is false when the log could not be read at the last collection.
	Readable bool `json:"readable"`
	// Collected is true while figures of this session are stored, also after counting stopped.
	Collected bool `json:"collected"`
}

// UsageSessionSetting turns counting on or off for a seat's session. Forget, with Enabled
// false, also deletes the figures collected so far.
type UsageSessionSetting struct {
	Enabled  *bool  `json:"enabled"`
	MemberID string `json:"member_id"`
	Client   string `json:"client_type"`
	Session  string `json:"conversation_ref"`
	Forget   bool   `json:"forget"`
}

// UsageWindow is a span in which a session worked on a task. A zero End is still open.
type UsageWindow struct {
	Start time.Time
	End   time.Time
}

// UsageFigures sums logged model calls. Cached input and cost are null unless every call
// stated them. InputTokens includes the cached part.
type UsageFigures struct {
	CachedInputTokens *int64   `json:"cached_input_tokens"`
	CostUSD           *float64 `json:"cost_usd"`
	Calls             int      `json:"calls"`
	InputTokens       int64    `json:"input_tokens"`
	OutputTokens      int64    `json:"output_tokens"`
}

// UsageSession is everything one connected CLI session logged in the period, as collected from
// its own log. It overlaps the task submissions of its seats and must not be added to them.
type UsageSession struct {
	// Since is when the owner last allowed counting. Absent while counting is off; the figures
	// are then what earlier consents collected.
	Since *time.Time `json:"since,omitempty"`
	// CollectedUntil is how far the figures reach while counting is on.
	CollectedUntil *time.Time `json:"collected_until,omitempty"`
	// Counting is true while the session's log is being read.
	Counting bool   `json:"counting"`
	Name     string `json:"name"`
	// Client is the CLI whose log is read.
	Client string `json:"client"`
	// Rooms are the channels where a seat of this session is counted.
	Rooms []string `json:"rooms"`
	// Readable is false when the log could not be read at the last collection; the figures then
	// stop at CollectedUntil.
	Readable     bool         `json:"readable"`
	InTasks      UsageFigures `json:"in_tasks"`
	OutsideTasks UsageFigures `json:"outside_tasks"`
}

// Only tasks with all their attempts in scope contribute to an observed average.
type AcceptedUsage struct {
	Tasks           int      `json:"tasks"`
	Complete        int      `json:"complete"`
	InputTasks      int      `json:"input_tasks"`
	OutputTasks     int      `json:"output_tasks"`
	CostTasks       int      `json:"cost_tasks"`
	WallTasks       int      `json:"wall_tasks"`
	CacheTasks      int      `json:"cache_tasks"`
	MeanInput       *float64 `json:"mean_input"`
	MeanOutput      *float64 `json:"mean_output"`
	MeanCostUSD     *float64 `json:"mean_cost_usd"`
	MeanWallSeconds *float64 `json:"mean_wall_seconds"`
	CacheInput      int64    `json:"cache_input"`
	CachedInput     int64    `json:"cached_input"`
	CacheHitRate    *float64 `json:"cache_hit_rate"`
}

type UsageSummary struct {
	Project  string        `json:"project,omitempty"`
	Projects []ProjectView `json:"projects,omitempty"`
	Accepted AcceptedUsage `json:"accepted"`
	From     *time.Time    `json:"from,omitempty"`
	To       *time.Time    `json:"to,omitempty"`
	ServerID string        `json:"server_id"`
	// Scope is owner, lead (channels where the invitation holds a seat) or self (own submissions only).
	Scope   string       `json:"scope"`
	GroupBy string       `json:"group_by,omitempty"`
	Groups  []UsageGroup `json:"groups,omitempty"`
	// Sessions lists connected CLI sessions the owner chose to count in full. The owner reads all
	// of them; an invitation reads only a session of its own seat. Absent when a channel is named.
	Sessions []UsageSession `json:"sessions,omitempty"`
	Total    UsageTotals    `json:"total"`
}
