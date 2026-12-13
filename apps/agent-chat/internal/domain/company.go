package domain

import "encoding/json"

// CompanyCommit is built by the Hub after the policy engine validates a room action.
type CompanyCommit struct {
	Revision int64
	Board    json.RawMessage
	Targets  []string
	Roster   []Member
	Session  string
	Action   json.RawMessage
}

type CompanyView struct {
	Revision int64           `json:"revision"`
	Board    json.RawMessage `json:"board"`
}
