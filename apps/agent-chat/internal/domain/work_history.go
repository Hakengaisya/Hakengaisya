package domain

// WorkRecord describes the milestone at the time it happened. Later corrections
// and interpretations belong to separate, attributed notes.
type WorkRecord struct {
	ID          int64           `json:"id"`
	Room        string          `json:"room"`
	Channel     string          `json:"channel"`
	Revision    int64           `json:"revision"`
	Seq         int64           `json:"seq"`
	At          string          `json:"at"`
	Action      string          `json:"action"`
	Author      string          `json:"author"`
	Actor       string          `json:"actor"`
	Task        string          `json:"task,omitempty"`
	Title       string          `json:"title"`
	Version     int             `json:"version,omitempty"`
	Goal        int             `json:"goal_version,omitempty"`
	Department  string          `json:"department,omitempty"`
	Team        string          `json:"team,omitempty"`
	Worker      string          `json:"worker,omitempty"`
	Employee    string          `json:"employee,omitempty"`
	TaskType    string          `json:"task_type,omitempty"`
	Difficulty  string          `json:"difficulty,omitempty"`
	Previous    string          `json:"previous,omitempty"`
	Historical  bool            `json:"historical,omitempty"`
	Attempt     int             `json:"attempt,omitempty"`
	Notes       []WorkNote      `json:"notes,omitempty"`
	CanWrite    []string        `json:"can_write,omitempty"`
	Pending     string          `json:"missing_note,omitempty"`
	Comparison  *WorkComparison `json:"comparison,omitempty"`
	Suggestions []LessonSource  `json:"suggestions,omitempty"`
}

type LessonSource struct {
	ID       int64  `json:"note_id"`
	Task     string `json:"task"`
	Seq      int64  `json:"seq"`
	Version  int    `json:"version"`
	Next     string `json:"next"`
	Evidence string `json:"evidence"`
	Replaced bool   `json:"replaced,omitempty"`
}

type LessonOutcome struct {
	Source  LessonSource `json:"source"`
	Outcome string       `json:"outcome"`
}

type NoteInput struct {
	Lesson     int64  `json:"lesson_id,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
	Record     int64  `json:"record_id"`
	Scope      string `json:"scope"`
	Finding    string `json:"finding"`
	Evidence   string `json:"evidence"`
	Next       string `json:"next"`
	Supersedes int64  `json:"supersedes,omitempty"`
	RequestID  string `json:"request_id"`
}

type WorkNote struct {
	ID         int64          `json:"id"`
	Record     int64          `json:"record_id"`
	Scope      string         `json:"scope"`
	Actor      string         `json:"actor"`
	Author     string         `json:"author"`
	At         string         `json:"at"`
	Finding    string         `json:"finding"`
	Evidence   string         `json:"evidence"`
	Next       string         `json:"next"`
	Supersedes int64          `json:"supersedes,omitempty"`
	Replaced   bool           `json:"replaced,omitempty"`
	Reused     bool           `json:"reused,omitempty"`
	Trial      *LessonOutcome `json:"trial,omitempty"`
}

type HistoryQuery struct {
	Project         string `json:"project,omitempty"`
	IncludeProjects bool   `json:"include_projects,omitempty"`
	Server          string `json:"server_id,omitempty"`
	Room            string `json:"room,omitempty"`
	Task            string `json:"task,omitempty"`
	Department      string `json:"department,omitempty"`
	Member          string `json:"member_id,omitempty"`
	Before          int64  `json:"before,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	NotesOnly       bool   `json:"notes_only,omitempty"`
	View            string `json:"view,omitempty"`
}

type WorkHistory struct {
	Projects     []ProjectView `json:"projects,omitempty"`
	ProjectScope string        `json:"project_scope,omitempty"`
	Records      []WorkRecord  `json:"records"`
	Next         int64         `json:"next_before,omitempty"`
}

type WorkComparison struct {
	Task   string `json:"task"`
	Seq    int64  `json:"seq"`
	Note   int64  `json:"lesson_id,omitempty"`
	Before int    `json:"earlier_returns"`
	After  int    `json:"current_returns"`
}

type NoteReminder struct {
	Record  int64  `json:"record_id"`
	Scope   string `json:"scope"`
	Task    string `json:"task"`
	Version int    `json:"version"`
	Seq     int64  `json:"source_seq"`
}

type WorkLesson struct {
	Note     int64  `json:"note_id"`
	Source   string `json:"source_task"`
	Version  int    `json:"source_version"`
	Seq      int64  `json:"source_seq"`
	For      string `json:"for_task"`
	Next     string `json:"next"`
	Evidence string `json:"evidence"`
}
