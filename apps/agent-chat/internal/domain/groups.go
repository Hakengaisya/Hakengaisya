package domain

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const ErrGroupConflict ErrorCode = "GROUP_CONFLICT"

type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type PushTarget struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
}

type GroupChange struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Assign   bool   `json:"assign"`
}

type AccessGroup struct {
	Tag
	ServerID  string       `json:"server_id"`
	Revision  int64        `json:"revision"`
	GitHub    []GitHubRule `json:"github,omitempty"`
	GitPush   *PushTarget  `json:"git_push,omitempty"`
	AccessIDs []string     `json:"access_ids,omitempty"`
	// ArchiveChannels lets the group's Leads archive and restore channels they sit in.
	ArchiveChannels bool `json:"archive_channels,omitempty"`
	// Wake is how an unaddressed human message reaches the group's members; empty leaves it unset.
	Wake string `json:"wake,omitempty"`
	// Speech is when the group's members may post chat; empty leaves it unset.
	Speech string `json:"speech,omitempty"`
	// Work is the work roles the group's members hold; nil leaves them unset.
	Work *[]string `json:"work,omitempty"`
}

// Work roles of an access group (D50).
const (
	WorkPlan     = "plan"     // open projects, organize departments, create and revise tasks, edit roadmaps
	WorkExecute  = "execute"  // claim and start tasks
	WorkReview   = "review"   // cross-review votes; signoff follows the task's review policy
	WorkDispatch = "dispatch" // hold a management position, assign, hand off, manage capacity
)

// WorkRoles lists every work role in display order.
var WorkRoles = []string{WorkPlan, WorkExecute, WorkReview, WorkDispatch}

// ResolveWork returns an invitation's work roles: the union of the roles its groups set, or the
// defaults of its invitation role when none of its groups sets any (a Lead holds every role, a
// worker executes and reviews).
func ResolveWork(role string, sets [][]string) []string {
	if len(sets) == 0 {
		if role == "lead" {
			return slices.Clone(WorkRoles)
		}
		return []string{WorkExecute, WorkReview}
	}
	out := []string{}
	for _, r := range WorkRoles {
		if slices.ContainsFunc(sets, func(set []string) bool { return slices.Contains(set, r) }) {
			out = append(out, r)
		}
	}
	return out
}

// Wake levels of an access group (D50). A member takes the most permissive level among its groups
// that set one, and keeps the channel's own rule when none does.
const (
	WakeNormal   = "normal"   // follow the channel's reply mode
	WakeMentions = "mentions" // only a mention, @all or the owner's reply to its message
	WakePriority = "priority" // on duty in every channel the group sits in
)

var wakeRank = map[string]int{WakeMentions: 1, WakeNormal: 2, WakePriority: 3}

// StrongerWake returns the more permissive of two wake levels; an empty level is unset.
func StrongerWake(a, b string) string {
	if wakeRank[b] > wakeRank[a] {
		return b
	}
	return a
}

// Speech levels of an access group (D50), from the most to the least permissive. A member takes
// the most permissive level among its groups that set one and speaks freely when none does.
const (
	SpeechFree      = "free"      // post at any time
	SpeechQueue     = "queue"     // one queue member holds the channel floor at a time
	SpeechAddressed = "addressed" // only reply to a message addressed to the member
	SpeechSilent    = "silent"    // no chat; Work actions, questions and passes only
)

var speechRank = map[string]int{SpeechSilent: 1, SpeechAddressed: 2, SpeechQueue: 3, SpeechFree: 4}

// StrongerSpeech returns the more permissive of two speech levels; an empty level is unset.
func StrongerSpeech(a, b string) string {
	if speechRank[b] > speechRank[a] {
		return b
	}
	return a
}

// FloorIdle is how long a queue member may hold the channel floor without posting (Dev #296).
const FloorIdle = 2 * time.Minute

// FloorHandoff names the queue member that has just been given a channel's floor; an empty
// Member means the floor was freed with nobody able to take it.
type FloorHandoff struct {
	Room   string
	Member string
}

type PushPolicy struct {
	PushTarget
	Allowed         bool  `json:"allowed"`
	FastForwardOnly bool  `json:"fast_forward_only"`
	Groups          []Tag `json:"groups"`
}

var githubRepo = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?/[A-Za-z0-9_.-]{1,100}$`)
var gitBranch = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._/-]{0,199}$`)

func (p PushTarget) Validate() error {
	if err := validRepo(p.Repository); err != nil {
		return err
	}
	invalid := NewError(ErrInvalidArgument, "Enter one short branch name, such as main.", "")
	if !gitBranch.MatchString(p.Branch) || strings.HasPrefix(p.Branch, "refs/") || p.Branch == "HEAD" || strings.Contains(p.Branch, "..") || strings.HasSuffix(p.Branch, ".") {
		return invalid
	}
	for _, part := range strings.Split(p.Branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return invalid
		}
	}
	return nil
}

func (g *AccessGroup) Validate() error {
	g.Name = strings.TrimSpace(g.Name)
	if g.ServerID == "" || g.Name == "" || utf8.RuneCountInString(g.Name) > 32 || strings.IndexFunc(g.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return NewError(ErrInvalidArgument, "Choose a server and a group name of 1 to 32 characters.", "")
	}
	switch g.Color {
	case "":
		g.Color = "violet"
	case "violet", "blue", "green", "amber", "rose":
	default:
		return NewError(ErrInvalidArgument, "Choose a group color from the palette.", "")
	}
	if _, ok := wakeRank[g.Wake]; g.Wake != "" && !ok {
		return NewError(ErrInvalidArgument, "Choose a wake level: normal, mentions or priority.", "")
	}
	if _, ok := speechRank[g.Speech]; g.Speech != "" && !ok {
		return NewError(ErrInvalidArgument, "Choose a speech level: free, queue, addressed or silent.", "")
	}
	if g.Work != nil {
		set := *g.Work
		for i, r := range set {
			if !slices.Contains(WorkRoles, r) || slices.Contains(set[:i], r) {
				return NewError(ErrInvalidArgument, "Choose each work role once: plan, execute, review or dispatch.", "")
			}
		}
		// Store the roles in display order so equal sets compare equal.
		ordered := ResolveWork("", [][]string{set})
		g.Work = &ordered
	}
	if g.GitPush != nil && len(g.GitHub) > 0 {
		return NewError(ErrInvalidArgument, "Use either legacy branch access or a list of GitHub rules.", "")
	}
	if g.GitPush != nil {
		return g.GitPush.Validate()
	}
	if len(g.GitHub) > 64 {
		return NewError(ErrInvalidArgument, "Use up to 64 rules in one access group.", "")
	}
	for i, r := range g.GitHub {
		if err := r.Validate(); err != nil {
			return err
		}
		for _, prior := range g.GitHub[:i] {
			if prior.Scope == r.Scope && strings.EqualFold(prior.Repository, r.Repository) && prior.Branch == r.Branch && prior.PullRequest == r.PullRequest {
				return NewError(ErrInvalidArgument, "Combine operations for the same target in one rule.", "")
			}
		}
	}
	return nil
}
