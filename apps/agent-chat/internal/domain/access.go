package domain

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

type ServerSettings struct {
	Name         *string `json:"name,omitempty"`
	MaxAutoTurns *int    `json:"max_auto_turns,omitempty"`
	ApplyTo      string  `json:"apply_to,omitempty"`
}

type Server struct {
	MaxAutoTurns int    `json:"max_auto_turns"`
	ID           string `json:"id"`
	Name         string `json:"name"`
}

type Channel struct {
	Category    string `json:"category"`
	ChannelType string `json:"channel_type"`
	MinRole     string `json:"min_role"`
}

func (c *Channel) Validate() error {
	c.Category = strings.TrimSpace(c.Category)
	if c.Category == "" {
		c.Category = "Team"
	}
	if _, err := ValidateShortMeta("category", c.Category, 48); err != nil {
		return err
	}
	if c.ChannelType == "" {
		c.ChannelType = "discussion"
	}
	switch c.ChannelType {
	case "discussion", "work", "review", "announcement", "management", "roadmap":
	default:
		return NewError(ErrInvalidArgument, "Unknown channel type.", "")
	}
	if c.MinRole == "" {
		c.MinRole = "worker"
		if c.ChannelType == "management" {
			c.MinRole = "lead"
		}
	}
	if Rank(c.MinRole) < 1 || c.ChannelType == "management" && Rank(c.MinRole) < 2 {
		return NewError(ErrInvalidArgument, "Invalid access level for this channel.", "")
	}
	return nil
}

func Rank(role string) int {
	switch role {
	case "worker":
		return 1
	case "lead":
		return 2
	case "owner":
		return 3
	}
	return 0
}

type Access struct {
	GroupChanges []GroupChange     `json:"group_changes,omitempty"`
	Digest       string            `json:"-"`
	ID           string            `json:"id"`
	ServerID     string            `json:"server_id"`
	Name         string            `json:"name"`
	Role         string            `json:"role"`
	Channels     []string          `json:"channels"`
	Seats        map[string]string `json:"seats"`
	Writable     map[string]bool   `json:"writable"`
	// Work is the invitation's resolved work roles (D50); nil before resolution.
	Work []string `json:"work"`
}

// May reports whether the invitation holds a work role. An invitation not resolved from the
// store keeps the defaults of its role.
func (a *Access) May(role string) bool {
	work := a.Work
	if work == nil {
		work = ResolveWork(a.Role, nil)
	}
	return slices.Contains(work, role)
}

type Directory struct {
	Servers []Server      `json:"servers"`
	Self    *Access       `json:"self,omitempty"`
	People  []Access      `json:"people,omitempty"`
	Groups  []AccessGroup `json:"groups,omitempty"`
}

func NewKey(prefix string) string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func KeyHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

type scopeKey struct{}

func WithAccess(ctx context.Context, a *Access) context.Context {
	return context.WithValue(ctx, scopeKey{}, a)
}

func Scope(ctx context.Context) *Access { a, _ := ctx.Value(scopeKey{}).(*Access); return a }

func (a *Access) Allows(r Room) bool {
	return a.ServerID == r.ServerID && a.Seats[r.Slug] != "" && !r.Archived && Rank(a.Role) >= Rank(r.MinRole) && Rank(r.MinRole) > 0
}

// CanWrite reports whether the invitation may publish in the channel: post in a chat channel,
// publish an announcement (Leads) or edit a roadmap (the plan work role).
func (a *Access) CanWrite(r Room) bool {
	if r.Feed != nil || !a.Allows(r) {
		return false
	}
	switch r.ChannelType {
	case "announcement":
		return Rank(a.Role) >= 2
	case "roadmap":
		return a.May(WorkPlan)
	}
	return true
}
