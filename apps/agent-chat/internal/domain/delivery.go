package domain

// DeliveryRef identifies one submitted version, independent of unrelated board changes.
type DeliveryRef struct {
	Server      string `json:"server"`
	Project     string `json:"project"`
	Task        string `json:"task"`
	Version     int    `json:"version"`
	Fingerprint string `json:"fingerprint"`
}

type DeliveryDecision struct {
	DeliveryRef
	RequestID string `json:"request_id"`
	Review    string `json:"review,omitempty"`
	Merge     string `json:"merge,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
	Note      string `json:"note,omitempty"`
}

type DecisionReceipt struct {
	ExpiredAt string `json:"expired_at,omitempty"`
	Decision  string `json:"decision"`
	Actor     string `json:"actor"`
	At        string `json:"at"`
	RequestID string `json:"request_id"`
	Version   int    `json:"version"`
	Revision  int64  `json:"revision,omitempty"`
	Seq       int64  `json:"seq,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
	Note      string `json:"note,omitempty"`
}

type DeliveryCard struct {
	DeliveryRef
	ProjectOpening int64            `json:"project_opening"`
	MessageSeq     int64            `json:"message_seq,omitempty"`
	QuestionID     string           `json:"question_id"`
	Chat           string           `json:"chat"`
	Title          string           `json:"title"`
	ProjectTitle   string           `json:"project_title"`
	Worker         string           `json:"worker"`
	WorkerName     string           `json:"worker_name"`
	Reviewer       string           `json:"reviewer"`
	ReviewerName   string           `json:"reviewer_name"`
	Acceptance     string           `json:"acceptance"`
	Result         string           `json:"result"`
	Evidence       string           `json:"evidence"`
	CurrentVersion int              `json:"current_version"`
	State          string           `json:"state"`
	Review         *DecisionReceipt `json:"review,omitempty"`
	Merge          *DecisionReceipt `json:"merge,omitempty"`
	CanReview      bool             `json:"can_review"`
	CanMerge       bool             `json:"can_merge"`
	Closed         bool             `json:"closed"`
	Stale          bool             `json:"stale"`
	Reused         bool             `json:"reused,omitempty"`
}

type DeliveryWrite struct {
	Chat, QuestionID string
	Decision         DeliveryDecision
}

const ErrDeliveryChanged ErrorCode = "DELIVERY_CHANGED"
