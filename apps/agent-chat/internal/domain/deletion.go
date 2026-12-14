package domain

type DeletionPreview struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Server      string `json:"server"`
	CreatedAt   string `json:"created_at"`
	Latest      int64  `json:"latest_seq"`
	Messages    int    `json:"messages"`
	Attachments int    `json:"attachments"`
	Questions   int    `json:"questions"`
	Tasks       int    `json:"tasks"`
	ActiveTasks int    `json:"active_tasks"`
	Checklist   int    `json:"checklist"`
	Feeds       int    `json:"feeds"`
	LinkedCards int    `json:"linked_cards"`
	Fingerprint string `json:"fingerprint"`
	Blocked     string `json:"blocked,omitempty"`
}
