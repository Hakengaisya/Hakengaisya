package hub

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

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
	if s.sessionHome != "" && q.Room == "" {
		if out.Sessions, err = s.sessionUsage(ctx, a, out.ServerID, q.From, q.To); err != nil {
			return domain.UsageSummary{}, err
		}
	}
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

// SetUsageSession lets the owner choose whether everything a seat's connected CLI session logs
// from now on is counted.
func (s *Service) SetUsageSession(ctx context.Context, room string, in domain.UsageSessionSetting) error {
	if in.MemberID == "" || in.Enabled == nil {
		return domain.NewError(domain.ErrInvalidArgument, "Send member_id, client_type, conversation_ref and enabled.", "")
	}
	return s.store.SetUsageSession(ctx, room, in.MemberID, in.Client, in.Session, *in.Enabled, in.Forget)
}

// UsageSessionSources lists, for the owner, a channel's seats that can be counted in full.
func (s *Service) UsageSessionSources(ctx context.Context, room string) ([]domain.UsageSessionSource, error) {
	if domain.Scope(ctx) != nil {
		return nil, domain.NewError(domain.ErrPermissionDenied, "Only the owner can see which sessions are counted.", "")
	}
	return s.store.UsageSessionSources(ctx, room)
}

// usageOverlap is re-read on every collection so a record flushed late is not missed. A call
// read twice replaces itself.
const usageOverlap = time.Minute

// eachSession groups seats, which arrive ordered by session, and yields each session once with
// the earliest consent among its seats, zero when none of them allows counting.
func eachSession(seats []domain.UsageSessionSeat, yield func(first domain.UsageSessionSeat, since time.Time, of []domain.UsageSessionSeat)) {
	for i := 0; i < len(seats); {
		j, since := i, time.Time{}
		for ; j < len(seats) && seats[j].Session == seats[i].Session; j++ {
			if t := seats[j].Since; !t.IsZero() && (since.IsZero() || t.Before(since)) {
				since = t
			}
		}
		yield(seats[i], since, seats[i:j])
		i = j
	}
}

// CollectUsage reads what each counted session's log gained since the last round and stores the
// calls' numbers. A log that cannot be read keeps its position and is tried again next round.
func (s *Service) CollectUsage(ctx context.Context) error {
	if s.sessionHome == "" {
		return nil
	}
	if err := s.store.PruneUsage(ctx); err != nil {
		return err
	}
	seats, err := s.store.UsageSessions(ctx, "")
	if err != nil {
		return err
	}
	eachSession(seats, func(first domain.UsageSessionSeat, since time.Time, _ []domain.UsageSessionSeat) {
		if err != nil || since.IsZero() {
			return
		}
		from, _, _, stateErr := s.store.UsageCollected(ctx, first.Session)
		if err = stateErr; err != nil {
			return
		}
		// Never before the owner's consent, whatever position an earlier consent left.
		if from.Before(since) {
			from = since
		}
		now := time.Now()
		client, _, _ := SupportsAutoResume(first.Client)
		logged, found, readErr := sessionlog.Calls(s.sessionHome, client, first.Session, from, now)
		if !found || readErr != nil {
			err = s.store.SaveUsageCalls(ctx, first.Session, since, nil, from, false)
			return
		}
		calls := make([]domain.UsageCall, len(logged))
		for i, c := range logged {
			calls[i] = domain.UsageCall{ID: c.ID, At: c.At, InputTokens: c.Input, OutputTokens: c.Output, CachedInputTokens: c.Cached, CostUSD: c.Cost}
		}
		if until := now.Add(-usageOverlap); until.After(from) {
			from = until
		}
		err = s.store.SaveUsageCalls(ctx, first.Session, since, calls, from, true)
	})
	return err
}

// StartUsageCollector runs CollectUsage now and then every interval until ctx ends.
func (s *Service) StartUsageCollector(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			_ = s.CollectUsage(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// sessionUsage sums, for each counted session the caller may see, the collected calls of the
// period, split by whether a seat of the session was working on a task at the time.
func (s *Service) sessionUsage(ctx context.Context, a *domain.Access, serverID string, from, to time.Time) ([]domain.UsageSession, error) {
	seats, err := s.store.UsageSessions(ctx, serverID)
	if err != nil {
		return nil, err
	}
	var out []domain.UsageSession
	eachSession(seats, func(first domain.UsageSessionSeat, since time.Time, of []domain.UsageSessionSeat) {
		u, own := domain.UsageSession{Name: first.Name, Counting: !since.IsZero()}, a == nil
		if u.Counting {
			u.Since = &since
		}
		u.Client, _, _ = SupportsAutoResume(first.Client)
		for _, seat := range of {
			u.Rooms = append(u.Rooms, seat.Room)
			own = own || a.Seats[seat.Room] == seat.MemberID
		}
		if err != nil || !own {
			return
		}
		until, readable, collected, stateErr := s.store.UsageCollected(ctx, first.Session)
		if err = stateErr; err != nil {
			return
		}
		if u.Readable = readable; collected {
			u.CollectedUntil = &until
		}
		var windows []domain.UsageWindow
		if windows, err = s.store.UsageTaskWindows(ctx, first.Session); err != nil {
			return
		}
		var calls []domain.UsageCall
		if calls, err = s.store.UsageCalls(ctx, first.Session, from, to); err != nil {
			return
		}
		for _, c := range calls {
			f := &u.OutsideTasks
			for _, w := range windows {
				if c.At.After(w.Start) && (w.End.IsZero() || !c.At.After(w.End)) {
					f = &u.InTasks
					break
				}
			}
			// Cached input and cost stay known only while every call so far stated them.
			if f.Calls == 0 || f.CachedInputTokens != nil {
				f.CachedInputTokens = plus(f.CachedInputTokens, c.CachedInputTokens)
			}
			if f.Calls == 0 || f.CostUSD != nil {
				f.CostUSD = plus(f.CostUSD, c.CostUSD)
			}
			f.Calls, f.InputTokens, f.OutputTokens = f.Calls+1, f.InputTokens+c.InputTokens, f.OutputTokens+c.OutputTokens
		}
		out = append(out, u)
	})
	return out, err
}

// plus returns a new total of two stated values, or nil when the second is unknown.
func plus[T int64 | float64](total, next *T) *T {
	if next == nil {
		return nil
	}
	v := *next
	if total != nil {
		v += *total
	}
	return &v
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
