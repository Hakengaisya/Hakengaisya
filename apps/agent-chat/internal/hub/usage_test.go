package hub_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestUsageCountsSubmissionsWithinEachReadersScope(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	_, lead := h.grant("", "Lead", "lead", "general", "delivery")
	_, coder := h.grant("", "Coder", "worker", "delivery")
	_, tester := h.grant("", "Tester", "worker", "delivery")
	_, outsider := h.grant("", "Planner", "lead", "general")
	scoped := func(a *domain.Access) context.Context {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(owner, fresh)
	}
	leadCtx, coderCtx, testerCtx, outsiderCtx := scoped(lead), scoped(coder), scoped(tester), scoped(outsider)
	for _, j := range []struct {
		ctx           context.Context
		name, session string
	}{{leadCtx, "Lead", "s-lead"}, {coderCtx, "Coder", "s-coder"}, {testerCtx, "Tester", "s-tester"}} {
		if _, err := h.svc.JoinRoom(j.ctx, domain.JoinRoomInput{Room: "delivery", AgentName: j.name, MCPSessionID: j.session}); err != nil {
			t.Fatal(err)
		}
	}
	try := func(ctx context.Context, seat, session string, isOwner bool, change map[string]any) (domain.CompanyView, error) {
		body, _ := json.Marshal(change)
		return h.svc.CompanyAction(ctx, "delivery", seat, session, isOwner, body)
	}
	act := func(ctx context.Context, seat, session string, isOwner bool, change map[string]any) domain.CompanyView {
		t.Helper()
		view, err := try(ctx, seat, session, isOwner, change)
		if err != nil {
			t.Fatalf("%v: %v", change["op"], err)
		}
		return view
	}
	leadSeat, coderSeat, testerSeat := lead.Seats["delivery"], coder.Seats["delivery"], tester.Seats["delivery"]
	act(owner, "", "", true, map[string]any{"op": "open", "title": "Product", "member": leadSeat})
	act(owner, "", "", true, map[string]any{"op": "department", "title": "Build", "member": leadSeat, "capacity": 2})
	act(owner, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": coderSeat})
	act(owner, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": testerSeat})

	work := func(ctx context.Context, seat, session, id string, view domain.CompanyView, usage map[string]any) domain.CompanyView {
		t.Helper()
		view = act(ctx, seat, session, false, map[string]any{"op": "claim", "id": id, "version": taskVersion(t, view, id)})
		view = act(ctx, seat, session, false, map[string]any{"op": "start", "id": id, "version": taskVersion(t, view, id)})
		submit := map[string]any{"op": "submit", "id": id, "version": taskVersion(t, view, id), "result": "commit abc", "evidence": "tests pass"}
		if usage != nil {
			submit["usage"] = usage
		}
		return act(ctx, seat, session, false, submit)
	}
	view := act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "create", "department": "D2", "title": "Export", "acceptance": "Totals match", "writes": []string{"src/export"}})
	export := view.Receipt.ID
	view = act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "create", "department": "D2", "title": "Import", "acceptance": "Rows match", "writes": []string{"src/import"}})
	imported := view.Receipt.ID

	view = work(coderCtx, coderSeat, "s-coder", export, view, map[string]any{"input_tokens": 1000, "cached_input_tokens": 600, "output_tokens": 200, "cost_usd": 0.5, "wall_seconds": 30})
	stale := map[string]any{"op": "submit", "id": export, "version": taskVersion(t, view, export) - 1, "result": "commit abc", "evidence": "tests pass", "usage": map[string]any{"input_tokens": 9, "output_tokens": 9}}
	if _, err := try(coderCtx, coderSeat, "s-coder", false, stale); err == nil {
		t.Fatal("a stale submission was accepted")
	}
	view = act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "return", "id": export, "version": taskVersion(t, view, export), "evidence": "totals differ", "note": "fix rounding"})
	view = work(coderCtx, coderSeat, "s-coder", export, view, map[string]any{"input_tokens": 500, "cached_input_tokens": 100, "output_tokens": 50})
	work(testerCtx, testerSeat, "s-tester", imported, view, nil)

	usage := func(ctx context.Context, q domain.UsageQuery) domain.UsageSummary {
		t.Helper()
		got, err := h.svc.Usage(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for name, ctx := range map[string]context.Context{"owner": owner, "lead": leadCtx} {
		got := usage(ctx, domain.UsageQuery{GroupBy: "member"})
		total := got.Total
		if got.Scope != name || total.Submissions != 3 || total.Rework != 1 || total.InputReported != 2 || total.InputTokens != 1500 || total.OutputReported != 2 || total.OutputTokens != 250 ||
			total.CacheReported != 2 || total.CachedInputTokens != 700 || total.CacheInputTokens != 1500 || total.CacheHitRate == nil || *total.CacheHitRate != 0.4667 ||
			total.CostReported != 1 || total.CostUSD != 0.5 || total.WallReported != 1 || total.WallSeconds != 30 {
			t.Fatalf("%s totals: %+v", name, got)
		}
		if len(got.Groups) != 2 {
			t.Fatalf("%s member groups: %+v", name, got.Groups)
		}
		for _, g := range got.Groups {
			switch g.Label {
			case "Coder":
				if g.Submissions != 2 || g.Rework != 1 {
					t.Fatalf("coder group: %+v", g)
				}
			case "Tester":
				// A submission without figures is counted and stays unknown, not zero.
				if g.Submissions != 1 || g.InputReported != 0 || g.OutputReported != 0 || g.CacheReported != 0 || g.CacheHitRate != nil || g.CostReported != 0 {
					t.Fatalf("tester group: %+v", g)
				}
			default:
				t.Fatalf("unlabelled member group: %+v", g)
			}
		}
	}
	if got := usage(owner, domain.UsageQuery{GroupBy: "task", Room: "delivery", Member: coderSeat}); len(got.Groups) != 1 || got.Groups[0].Label != "Export" || got.Groups[0].Key != "delivery/"+export || got.Total.Submissions != 2 {
		t.Fatalf("drill down to one member's tasks: %+v", got)
	}
	if got := usage(owner, domain.UsageQuery{GroupBy: "department"}); len(got.Groups) != 1 || got.Groups[0].Label != "Build" || got.Groups[0].Submissions != 3 {
		t.Fatalf("department groups: %+v", got)
	}
	if got := usage(owner, domain.UsageQuery{From: time.Now().Add(time.Hour)}); got.Total.Submissions != 0 {
		t.Fatalf("a later period counted earlier submissions: %+v", got)
	}
	if got := usage(owner, domain.UsageQuery{To: time.Now().Add(time.Hour)}); got.Total.Submissions != 3 {
		t.Fatalf("the period lost submissions: %+v", got)
	}

	if got := usage(coderCtx, domain.UsageQuery{GroupBy: "member"}); got.Scope != "self" || got.Total.Submissions != 2 || len(got.Groups) != 1 || got.Groups[0].Label != "Coder" {
		t.Fatalf("a worker read more than its own usage: %+v", got)
	}
	if got := usage(testerCtx, domain.UsageQuery{Room: "delivery", Member: coderSeat}); got.Total.Submissions != 0 {
		t.Fatalf("a worker read a colleague's usage: %+v", got)
	}
	if got := usage(outsiderCtx, domain.UsageQuery{}); got.Total.Submissions != 0 {
		t.Fatalf("a Lead read a channel without a seat: %+v", got)
	}
	if _, err := h.svc.Usage(outsiderCtx, domain.UsageQuery{Room: "delivery"}); err == nil {
		t.Fatal("a Lead named a channel without a seat")
	}
	if _, err := h.svc.Usage(owner, domain.UsageQuery{GroupBy: "model"}); err == nil {
		t.Fatal("an unknown grouping was accepted")
	}

	reported := func(ctx context.Context) bool {
		t.Helper()
		board, err := h.svc.CompanyBoard(ctx, "delivery")
		if err != nil {
			t.Fatal(err)
		}
		var b struct {
			Jobs []struct {
				ID    string
				Usage json.RawMessage
			}
		}
		if err := json.Unmarshal(board.Board, &b); err != nil {
			t.Fatal(err)
		}
		for _, j := range b.Jobs {
			if j.ID == export {
				return len(j.Usage) > 0
			}
		}
		t.Fatal("task missing from the board")
		return false
	}
	if !reported(owner) || !reported(leadCtx) || !reported(coderCtx) {
		t.Fatal("the board hid usage from the owner, the Lead or the worker who reported it")
	}
	if reported(testerCtx) {
		t.Fatal("the board showed a colleague's usage to a worker")
	}
}
