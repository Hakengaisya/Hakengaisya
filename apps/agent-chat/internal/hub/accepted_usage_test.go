package hub

import (
	"github.com/agent-chat/agent-chat/internal/domain"
	"testing"
)

func TestAcceptedCostsUseCompleteAttemptsAndSeparateMetrics(t *testing.T) {
	var report taskReport
	add := func(room, task string, attempt int, accepted bool, input, cached, output *int64, cost, wall *float64) {
		report.record(domain.UsageEvent{Room: room, Task: task, Attempt: attempt, Accepted: accepted, InputTokens: input, CachedInputTokens: cached, OutputTokens: output, CostUSD: cost, WallSeconds: wall})
	}
	add("billing", "T1", 1, false, new(int64(100)), new(int64(50)), new(int64(15)), new(0.2), nil)
	add("billing", "T1", 2, true, new(int64(50)), new(int64(40)), new(int64(5)), new(0.3), new(12.0))
	add("design", "T1", 1, true, new(int64(30)), new(int64(0)), nil, new(0.0), new(10.0))
	add("design", "T2", 1, true, new(int64(0)), nil, nil, nil, new(2.0))
	add("design", "T3", 2, true, new(int64(8000)), nil, new(int64(9000)), new(100.0), new(200.0))
	add("billing", "T4", 1, false, new(int64(99999)), nil, nil, new(99.0), nil)
	out := report.acceptedSummary()
	if out.Tasks != 4 || out.Complete != 3 || out.InputTasks != 3 || out.OutputTasks != 1 || out.CostTasks != 2 || out.WallTasks != 2 || out.CacheTasks != 2 {
		t.Fatalf("wrong denominators: %+v", out)
	}
	if out.MeanInput == nil || *out.MeanInput != 60 || out.MeanOutput == nil || *out.MeanOutput != 20 || out.MeanCostUSD == nil || *out.MeanCostUSD != 0.25 || out.MeanWallSeconds == nil || *out.MeanWallSeconds != 6 {
		t.Fatalf("missing measurements counted as zero: %+v", out)
	}
	if out.CacheInput != 180 || out.CachedInput != 90 || out.CacheHitRate == nil || *out.CacheHitRate != 0.5 {
		t.Fatalf("unweighted cache rate: %+v", out)
	}
}

func TestAcceptedCostsKeepUnknownTotalsNull(t *testing.T) {
	var report taskReport
	report.record(domain.UsageEvent{Room: "test", Task: "T1", Attempt: 1, Accepted: false, InputTokens: new(int64(0))})
	out := report.acceptedSummary()
	if out.Tasks != 0 || out.MeanCostUSD != nil || out.MeanInput != nil || out.CacheHitRate != nil {
		t.Fatalf("invented acceptance: %+v", out)
	}
	report.record(domain.UsageEvent{Room: "test", Task: "T1", Attempt: 2, Accepted: true, CostUSD: new(1.0), InputTokens: new(int64(0))})
	out = report.acceptedSummary()
	if out.Tasks != 1 || out.Complete != 1 || out.MeanInput == nil || *out.MeanInput != 0 || out.MeanCostUSD != nil || out.CacheHitRate != nil {
		t.Fatalf("unknown figure treated as zero: %+v", out)
	}
}
