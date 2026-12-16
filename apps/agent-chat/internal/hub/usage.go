package hub

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/sessionlog"
)

// Usage sums the task submissions the caller may read: the owner reads a whole server, a Lead the
// channels where the invitation holds a seat, and any other invitation only its own submissions.
func (s *Service) Usage(ctx context.Context, q domain.UsageQuery) (domain.UsageSummary, error) {
	switch q.GroupBy {
	case "", "room", "department", "member", "task", "client":
	default:
		return domain.UsageSummary{}, domain.NewError(domain.ErrInvalidArgument, "Group by room, department, member, task or client.", "")
	}
	if (q.Department != "" || q.Member != "" || q.Task != "") && q.Room == "" {
		return domain.UsageSummary{}, domain.NewError(domain.ErrInvalidArgument, "Name the channel of that department, member or task.", "")
	}
	out := domain.UsageSummary{ServerID: q.ServerID, Scope: "owner", GroupBy: q.GroupBy}
	a := domain.Scope(ctx)
	if a != nil {
		out.ServerID, out.Scope = a.ServerID, "self"
		if a.Role == "lead" {
			out.Scope = "lead"
		}
		if q.Room != "" && a.Seats[q.Room] == "" {
			return domain.UsageSummary{}, domain.NewError(domain.ErrPermissionDenied, "You have no seat in that channel.", "")
		}
	} else if out.ServerID == "" {
		out.ServerID = "home"
	}
	if !q.From.IsZero() {
		out.From = &q.From
	}
	if !q.To.IsZero() {
		out.To = &q.To
	}
	events, err := s.store.UsageEvents(ctx, out.ServerID, q.From, q.To)
	if err != nil {
		return domain.UsageSummary{}, err
	}
	groups := map[string]*domain.UsageGroup{}
	for _, e := range events {
		if a != nil && (a.Seats[e.Room] == "" || out.Scope == "self" && a.Seats[e.Room] != e.MemberID) {
			continue
		}
		if q.Room != "" && e.Room != q.Room || q.Department != "" && e.Department != q.Department || q.Member != "" && e.MemberID != q.Member || q.Task != "" && e.Task != q.Task {
			continue
		}
		addUsage(&out.Total, e)
		if q.GroupBy == "" {
			continue
		}
		g := domain.UsageGroup{Room: e.Room}
		switch q.GroupBy {
		case "room":
			g.Key = e.Room
		case "department":
			g.Key = e.Room + "/" + e.Department
		case "member":
			g.Key = e.Room + "/" + e.MemberID
		case "task":
			g.Key = e.Room + "/" + e.Task
		case "client":
			g.Key, g.Room = domain.NormalizeClientType(e.ClientType), ""
		}
		if groups[g.Key] == nil {
			groups[g.Key] = &g
		}
		addUsage(&groups[g.Key].UsageTotals, e)
	}
	finishUsage(&out.Total)
	if len(groups) == 0 {
		return out, nil
	}
	if err := s.labelUsage(ctx, q.GroupBy, groups); err != nil {
		return domain.UsageSummary{}, err
	}
	for _, g := range groups {
		finishUsage(&g.UsageTotals)
		out.Groups = append(out.Groups, *g)
	}
	slices.SortFunc(out.Groups, func(x, y domain.UsageGroup) int { return strings.Compare(x.Key, y.Key) })
	return out, nil
}

func addUsage(t *domain.UsageTotals, e domain.UsageEvent) {
	t.Submissions++
	if e.Attempt > 1 {
		t.Rework++
	}
	if e.Source == domain.UsageSessionLog {
		t.FromSessionLog++
	}
	if e.InputTokens != nil {
		t.InputReported++
		t.InputTokens += *e.InputTokens
	}
	if e.OutputTokens != nil {
		t.OutputReported++
		t.OutputTokens += *e.OutputTokens
	}
	// Same basis as lib/cost-observations.ts: only submissions that state both figures count.
	if e.CachedInputTokens != nil && e.InputTokens != nil && *e.InputTokens > 0 {
		t.CacheReported++
		t.CachedInputTokens += *e.CachedInputTokens
		t.CacheInputTokens += *e.InputTokens
	}
	if e.CostUSD != nil {
		t.CostReported++
		t.CostUSD += *e.CostUSD
	}
	if e.WallSeconds != nil {
		t.WallReported++
		t.WallSeconds += *e.WallSeconds
	}
}

// WithSessionLogs lets the Hub read local CLI session logs below home for submissions that
// reported no tokens. Without it no log is read.
func WithSessionLogs(home string) Option {
	return func(s *Service) { s.sessionHome = home }
}

// fillUsage is best effort: any failure leaves the submission's usage unknown.
func (s *Service) fillUsage(ctx context.Context, room string, revision int64) {
	gap, ok, err := s.store.UsageGap(ctx, room, revision)
	if err != nil || !ok {
		return
	}
	client, _, _ := SupportsAutoResume(gap.Client)
	u, found, err := sessionlog.Read(s.sessionHome, client, gap.Session, gap.Start, gap.End)
	if err != nil || !found {
		return
	}
	_ = s.store.FillUsage(ctx, room, revision, gap, u.Input, u.Output, u.Cached, u.Cost)
}

func finishUsage(t *domain.UsageTotals) {
	if t.CacheInputTokens > 0 {
		rate := math.Round(float64(t.CachedInputTokens)/float64(t.CacheInputTokens)*10000) / 10000
		t.CacheHitRate = &rate
	}
}

// labelUsage names each group from the channel's current title, board and roster. A name that no
// longer exists leaves the label empty and the key stands for it.
func (s *Service) labelUsage(ctx context.Context, by string, groups map[string]*domain.UsageGroup) error {
	if by == "client" {
		return nil
	}
	rooms := map[string][]*domain.UsageGroup{}
	for _, g := range groups {
		rooms[g.Room] = append(rooms[g.Room], g)
	}
	b := boards{s: s}
	for slug, in := range rooms {
		switch by {
		case "room":
			room, err := s.store.GetRoom(ctx, slug)
			if err != nil {
				return err
			}
			in[0].Label = room.Title
		case "member":
			members, err := s.store.ListMembers(ctx, slug, true)
			if err != nil {
				return err
			}
			for _, g := range in {
				for _, m := range members {
					if g.Key == slug+"/"+m.MemberID {
						g.Label = m.DisplayName
						break
					}
				}
			}
		default:
			tb, err := b.get(ctx, slug)
			if err != nil {
				return err
			}
			for _, g := range in {
				if by == "department" {
					for _, d := range tb.Departments {
						if g.Key == slug+"/"+d.ID {
							g.Label = d.Name
							break
						}
					}
					continue
				}
				for _, j := range tb.Jobs {
					if g.Key == slug+"/"+j.ID {
						g.Label = j.Title
						break
					}
				}
			}
		}
	}
	return nil
}
