package hub

import "github.com/agent-chat/agent-chat/internal/domain"

type taskKey struct{ room, task string }

type taskReport struct {
	tracked map[taskKey]*taskUsage
	ordered []*taskUsage
}

func (r *taskReport) record(e domain.UsageEvent) {
	key := taskKey{room: e.Room, task: e.Task}
	if r.tracked == nil {
		r.tracked = make(map[taskKey]*taskUsage)
	}
	if r.tracked[key] == nil {
		r.tracked[key] = &taskUsage{}
		r.ordered = append(r.ordered, r.tracked[key])
	}
	r.tracked[key].record(e)
}

type taskUsage struct {
	domain.UsageTotals
	acceptedAttempt int
	lastAttempt     int
	zeroInput       int
}

func (t *taskUsage) record(e domain.UsageEvent) {
	addUsage(&t.UsageTotals, e)
	t.lastAttempt = max(t.lastAttempt, e.Attempt)
	if e.Accepted {
		t.acceptedAttempt = e.Attempt
	}
	if e.InputTokens != nil && *e.InputTokens == 0 {
		t.zeroInput++
	}
}

func mean(total float64, n int) *float64 {
	if n == 0 {
		return nil
	}
	value := total / float64(n)
	return &value
}

func (r *taskReport) acceptedSummary() domain.AcceptedUsage {
	var out domain.AcceptedUsage
	var input, output int64
	var cost, wall float64
	for _, t := range r.ordered {
		if t.acceptedAttempt == 0 {
			continue
		}
		out.Tasks++
		// A time window or a change of worker can exclude an earlier submission.
		if t.Submissions != t.acceptedAttempt || t.lastAttempt != t.acceptedAttempt {
			continue
		}
		out.Complete++
		if t.InputReported == t.Submissions {
			out.InputTasks++
			input += t.InputTokens
		}
		if t.OutputReported == t.Submissions {
			out.OutputTasks++
			output += t.OutputTokens
		}
		if t.CostReported == t.Submissions {
			out.CostTasks++
			cost += t.CostUSD
		}
		if t.WallReported == t.Submissions {
			out.WallTasks++
			wall += t.WallSeconds
		}
		if t.CacheInputTokens > 0 && t.CacheReported+t.zeroInput == t.Submissions {
			out.CacheTasks++
			out.CacheInput += t.CacheInputTokens
			out.CachedInput += t.CachedInputTokens
		}
	}
	out.MeanInput = mean(float64(input), out.InputTasks)
	out.MeanOutput = mean(float64(output), out.OutputTasks)
	out.MeanCostUSD = mean(cost, out.CostTasks)
	out.MeanWallSeconds = mean(wall, out.WallTasks)
	cache := domain.UsageTotals{CacheInputTokens: out.CacheInput, CachedInputTokens: out.CachedInput}
	finishUsage(&cache)
	out.CacheHitRate = cache.CacheHitRate
	return out
}
