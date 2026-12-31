package domain

import (
	"encoding/json"
	"fmt"
	"strings"
)

const WorkFeedKeyPrefix = "work-feed:"

// WorkFeed marks a channel that collects automatic Work updates. Shared is the pair a server
// keeps for every channel without feeds of its own; such a feed has no Source.
type WorkFeed struct {
	Source  string `json:"source"`
	Purpose string `json:"purpose"`
	Shared  bool   `json:"shared,omitempty"`
}

type FeedUpdate struct {
	Room    Room
	Message *Message
	Created bool
}

type WorkNotice struct {
	Purpose string
	Label   string
}

func (c *CompanyCommit) operation() string {
	var action struct {
		Op string `json:"op"`
	}
	if json.Unmarshal(c.Action, &action) != nil {
		return ""
	}
	return action.Op
}

func (c *CompanyCommit) IsFollowUp() bool { return c.operation() == "follow_up" }

func (c *CompanyCommit) Notice() WorkNotice {
	switch c.operation() {
	case "open":
		return WorkNotice{"progress", "Project opened"}
	case "revise_goal":
		return WorkNotice{"progress", "Project goal revised"}
	case "request_capacity":
		return WorkNotice{"progress", "More seats requested"}
	case "approve_capacity":
		return WorkNotice{"progress", "Seat request approved"}
	case "decline_capacity":
		return WorkNotice{"progress", "Seat request declined"}
	case "withdraw_capacity":
		return WorkNotice{"progress", "Seat request withdrawn"}
	case "intake", "create":
		return WorkNotice{"progress", "Task registered"}
	case "plan":
		return WorkNotice{"progress", "Plan committed"}
	case "assign":
		return WorkNotice{"progress", "Assigned"}
	case "claim":
		return WorkNotice{"progress", "Claimed"}
	case "start":
		return WorkNotice{"progress", "Started"}
	case "handoff":
		return WorkNotice{"progress", "Handed off"}
	case "offer_handoff":
		return WorkNotice{"progress", "Open for team claims"}
	case "revise":
		return WorkNotice{"progress", "Change requested"}
	case "cancel":
		return WorkNotice{"progress", "Cancellation requested"}
	case "stopped":
		return WorkNotice{"progress", "Stopped"}
	case "submit":
		return WorkNotice{"review", "Review requested"}
	case "accept":
		return WorkNotice{"review", "Accepted"}
	case "return":
		return WorkNotice{"review", "Returned for correction"}
	}
	return WorkNotice{}
}

func (c *CompanyCommit) FeedReviewStatus() ReviewStatus {
	switch c.operation() {
	case "submit":
		return ReviewPending
	case "accept":
		return ReviewApproved
	case "return":
		return ReviewChangesRequested
	}
	return ReviewNone
}

// Keep evidence, dispatch payloads and free-form instructions in the source room.
func (c *CompanyCommit) Summary(n WorkNotice, source string, seq int64) string {
	var board struct {
		Objective string `json:"objective"`
		Jobs      []struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
			Title   string `json:"title"`
		} `json:"jobs"`
	}
	_ = json.Unmarshal(c.Board, &board)
	detail := ""
	if c.ID == "project" {
		detail = board.Objective
	}
	for _, j := range board.Jobs {
		if j.ID == c.ID {
			detail = fmt.Sprintf("%s v%d / %s", j.ID, j.Version, j.Title)
			break
		}
	}
	detail = strings.Join(strings.Fields(detail), " ")
	if len([]rune(detail)) > 118 {
		detail = string([]rune(detail)[:117]) + "..."
	}
	if detail != "" {
		detail = " · " + detail
	}
	return fmt.Sprintf("%s%s · #%s / %d", n.Label, detail, source, seq)
}
