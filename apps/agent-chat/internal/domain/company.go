package domain

import "encoding/json"

// CompanyCommit is built by the Hub after the policy engine validates a room action.
type CompanyCommit struct {
	ID           string
	Revision     int64
	Board        json.RawMessage
	Targets      []string
	Roster       []Member
	Session      string
	MemberBoard  bool
	LeadSeats    []string
	InvitedSeats []string
	Action       json.RawMessage
}

type CompanyReceipt struct {
	ID       string `json:"id,omitempty"`
	Seq      int64  `json:"seq"`
	Revision int64  `json:"revision"`
	Reused   bool   `json:"reused"`
}

type CompanyView struct {
	Dispatch     json.RawMessage `json:"dispatch,omitempty"`
	LeadSeats    []string        `json:"lead_seats"`
	InvitedSeats []string        `json:"invited_seats"`
	Receipt      *CompanyReceipt `json:"receipt,omitempty"`
	Revision     int64           `json:"revision"`
	Board        json.RawMessage `json:"board"`
}
