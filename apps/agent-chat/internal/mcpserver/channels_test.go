package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestWaitingForStaffDoesNotHideAnotherProjectQueue(t *testing.T) {
	for _, options := range [][]domain.PlanCandidate{nil, {{NeedsScope: true}}} {
		waiting := domain.Continuation{Room: "alpha", Action: "dispatch_existing", Reason: "queued", Task: "T1", Version: 1, NeedsStaff: true, Candidates: options}
		ready := waiting
		ready.NeedsStaff = false
		if continuationPriority(&ready) <= continuationPriority(&waiting) || continuationPriority(&waiting) <= continuationPriority(&domain.Continuation{Action: "held", Candidates: options}) {
			t.Fatal("work availability must outrank channel order and planning suggestions")
		}
		before, _ := json.Marshal(ready)
		after, _ := json.Marshal(waiting)
		if string(before) != string(after) {
			t.Fatal("internal priority changed the public result")
		}
	}
}

func TestContinuationPriorityKeepsActionableResults(t *testing.T) {
	options := []domain.PlanCandidate{{NeedsScope: true}}
	order := []*domain.Continuation{nil, {Action: "idle"}, {Action: "held", PlanID: "held"}, {Action: "plan", Candidates: options},
		{Action: "held", PlanID: "held", Candidates: options}, {Action: "dispatch_existing"}, {Action: "current"}, {Action: "assigned"}}
	for i := 1; i < len(order); i++ {
		if continuationPriority(order[i]) <= continuationPriority(order[i-1]) {
			t.Fatalf("wrong wait preference at %d", i)
		}
	}
}

// Clients that validate arguments against the schema must be able to send a claim.
func TestCompanyActionSchemaOffersClaim(t *testing.T) {
	change := companyTool(true).InputSchema["properties"].(map[string]any)["change"].(map[string]any)
	ops := change["properties"].(map[string]any)["op"].(map[string]any)["enum"].([]string)
	if !slices.Contains(ops, "claim") {
		t.Fatalf("company_action does not accept claim: %v", ops)
	}
}

func TestCompactActionUsesOnlyTheReceiptedTask(t *testing.T) {
	props := companyTool(true).InputSchema["properties"].(map[string]any)
	if props["compact"] == nil || companyTool(false).InputSchema["properties"].(map[string]any)["compact"] != nil {
		t.Fatal("compact belongs to the action tool")
	}
	view := domain.CompanyView{Revision: 42, Receipt: &domain.CompanyReceipt{ID: "T3", Revision: 3, Reused: true}, Board: json.RawMessage(`{"jobs":[{"id":"T4","version":8,"title":"Other"},{"id":"T3","version":5,"state":"review","review_revision":2,"reviewer":"lead","evidence":"detail"}]}`)}
	got := compactAction(view)
	if got.Revision != 42 || got.Receipt.Revision != 3 || !got.Receipt.Reused || got.Task == nil || got.Task.ID != "T3" || got.Task.Version != 5 || got.Task.ReviewRevision == nil || *got.Task.ReviewRevision != 2 || got.Task.Reviewer != "lead" || got.Dispatch != nil {
		t.Fatalf("missing current state or original receipt: %+v", got)
	}
	view.Receipt.ID = "D8"
	if got := compactAction(view); got.Task != nil || got.Receipt.ID != "D8" {
		t.Fatal("invented task for department")
	}
	view.Board = nil
	if compactAction(view).Receipt != view.Receipt {
		t.Fatal("lost committed receipt")
	}
}

// Work actions check the session's join bindings: a join covers every channel it brought
// online, while an all-channel wait only binds the channels as waits.
func TestInvitationChannelsBindToTheSession(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, filepath.Join(t.TempDir(), "company.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := hub.NewService(st)
	srv := NewServer(svc)
	key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "worker", Channels: []string{"general", "delivery"}, Name: "Coder"}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	scoped := domain.WithAccess(ctx, a)
	call := func(session, tool, args string) {
		t.Helper()
		res, rpcErr := srv.callTool(scoped, session, tool, json.RawMessage(args))
		if rpcErr != nil || res.IsError {
			t.Fatalf("%s failed: %+v %+v", tool, res, rpcErr)
		}
	}

	watcher := srv.createSession()
	call(watcher.ID, "wait_for_messages", `{"all_channels":true,"timeout_sec":1}`)
	if srv.SessionSeat(watcher.ID, "delivery") != "" || !watcher.ownsSeat("delivery", a.Seats["delivery"]) {
		t.Fatal("an all-channel wait must bind the channels as waits only")
	}

	joiner := srv.createSession()
	call(joiner.ID, "join_room", `{"room":"general","agent_name":"Coder"}`)
	if got := srv.SessionSeat(joiner.ID, "delivery"); got != a.Seats["delivery"] {
		t.Fatalf("join did not bind the other channel to the session: %q", got)
	}
}
