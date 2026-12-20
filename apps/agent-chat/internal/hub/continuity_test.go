package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func workPlanFixture(t *testing.T) (*channelHub, context.Context, domain.WorkBrief) {
	t.Helper()
	h := newChannelHub(t)
	t.Cleanup(h.svc.CloseWakeWorkers)
	owner := context.Background()
	_, a := h.grant("", "Planner", "lead", "general", "delivery")
	worker, w := h.grant("", "Worker", "worker", "delivery")
	checklist := func(key string) string {
		ch, err := h.svc.EnsureChannel(owner, domain.EnsureChannelInput{Channel: domain.Channel{ChannelType: "roadmap"}, Key: key, Title: key, Members: []string{a.Seats["general"]}})
		if err != nil {
			t.Fatal(err)
		}
		return ch.Room.Slug
	}
	source, todo := checklist("design"), checklist("todo")
	fresh, err := h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	ctx := domain.WithAccess(owner, fresh)
	for _, entry := range []struct {
		ctx           context.Context
		name, session string
	}{{ctx, "Planner", "lead"}, {worker, "Worker", "worker"}} {
		if _, err = h.svc.JoinRoom(entry.ctx, domain.JoinRoomInput{Room: "delivery", AgentName: entry.name, MCPSessionID: entry.session}); err != nil {
			t.Fatal(err)
		}
	}
	actor, employee := fresh.Seats["delivery"], w.Seats["delivery"]
	act := func(change map[string]any) {
		body, _ := json.Marshal(change)
		if _, err := h.svc.CompanyAction(ctx, "delivery", actor, "lead", false, body); err != nil {
			t.Fatal(err)
		}
	}
	act(map[string]any{"op": "open", "title": "Catalog"})
	act(map[string]any{"op": "department", "title": "Production", "member": actor, "capacity": 2})
	act(map[string]any{"op": "staff", "department": "D2", "member": employee})
	fresh, err = h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	ctx = domain.WithAccess(owner, fresh)
	items, err := h.svc.UpdateRoadmap(ctx, source, []domain.RoadmapChange{{Op: "add", Title: new("Publish the catalog")}})
	if err != nil {
		t.Fatal(err)
	}
	return h, ctx, domain.WorkBrief{Room: "delivery", MemberID: actor, SourceRoom: source, TodoRoom: todo, Item: items[0].ID,
		ExpectedUpdatedAt: items[0].UpdatedAt.Format(time.RFC3339Nano), Department: "D2", Worker: employee,
		Title: "Verify the proof", Details: "Compare the public proof with the manuscript.", Acceptance: "No missing pages.", Writes: []string{"proof.txt"}}
}

func TestContinuationCommitsExactlyOnceAfterRollback(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	advance := func(write bool) (domain.Continuation, error) {
		return h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", write)
	}
	next, err := advance(true)
	if err != nil || next.Action != "plan" || len(next.Candidates) != 1 || next.Candidates[0].Item != b.Item {
		t.Fatalf("missing planning signal: %+v %v", next, err)
	}
	planned, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil || again.PlanID != planned.PlanID {
		t.Fatalf("prepare replay: %+v %v", again, err)
	}
	if next, err = advance(false); err != nil || next.Action != "advance" {
		t.Fatalf("preview: %+v %v", next, err)
	}
	inbox, err := h.svc.CompanyInbox(ctx, b.Room, b.MemberID, "lead")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Next domain.Continuation `json:"continuation"`
	}
	if json.Unmarshal(inbox, &snapshot) != nil || snapshot.Next.Action != "advance" {
		t.Fatalf("inbox preview: %s", inbox)
	}
	db, err := sql.Open("sqlite", h.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := func(statement string) {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	query(`CREATE TRIGGER reject_link BEFORE INSERT ON roadmap_task_links BEGIN SELECT RAISE(ABORT,'interrupted'); END`)
	if _, err = advance(true); err == nil {
		t.Fatal("expected interrupted transaction")
	}
	for _, table := range []string{"roadmap_task_links", "roadmap_routes"} {
		var n int
		if err = db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("partial %s: %d %v", table, n, err)
		}
	}
	tasks, err := h.svc.Tasks(ctx, "home")
	if err != nil || len(tasks) != 0 {
		t.Fatalf("partial tasks: %+v %v", tasks, err)
	}
	todo, err := h.svc.Roadmap(ctx, b.TodoRoom)
	if err != nil || len(todo) != 0 {
		t.Fatalf("partial todo: %+v %v", todo, err)
	}
	query("DROP TRIGGER reject_link")
	before := h.member(b.Room, b.MemberID)
	done := make(chan domain.Continuation, 2)
	for range 2 {
		go func() {
			step, err := advance(true)
			if err != nil {
				t.Errorf("concurrent advance: %v", err)
			}
			done <- step
		}()
	}
	assigned := 0
	for range 2 {
		if step := <-done; step.Action == "assigned" {
			assigned++
		}
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("dispatch acknowledged unread chat")
	}
	if assigned != 1 {
		t.Fatalf("assigned %d", assigned)
	}
	todo, err = h.svc.Roadmap(ctx, b.TodoRoom)
	if err != nil || len(todo) != 1 || todo[0].Status != "in_progress" || len(todo[0].Tasks) != 1 || todo[0].Tasks[0].State != "assigned" ||
		todo[0].Source == nil || todo[0].Source.ID != b.Item || todo[0].DeliveryCheck != b.Acceptance {
		t.Fatalf("broken links: %+v %v", todo, err)
	}
	if _, err = h.svc.PrepareWork(ctx, b, "lead"); err == nil {
		t.Fatal("already routed item was prepared again")
	}
	if next, err = advance(true); err != nil || next.Action == "assigned" {
		t.Fatalf("replayed: %+v %v", next, err)
	}
}

func TestContinuationRejectsOverlappingNormalizedScopes(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	for _, path := range []string{"../other", "folder//file", "folder/./file", "/outside", "D:\\outside", "src/*"} {
		b.Writes = []string{path}
		if _, err := h.svc.PrepareWork(ctx, b, "lead"); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
	b.Writes = []string{"SRC\\Print\\index.ts/"}
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	ctx2, peer := h.grant("", "Peer", "worker", "delivery")
	if _, err := h.svc.JoinRoom(ctx2, domain.JoinRoomInput{Room: "delivery", AgentName: "Peer", MCPSessionID: "peer"}); err != nil {
		t.Fatal(err)
	}
	staff, _ := json.Marshal(map[string]any{"op": "staff", "department": b.Department, "member": peer.Seats[b.Room]})
	if _, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, staff); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"op": "create", "department": b.Department, "worker": peer.Seats[b.Room], "title": "Existing proof", "acceptance": "Read proof", "writes": []string{"src/print"}})
	if _, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, body); err != nil {
		t.Fatal(err)
	}
	plans, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(plans) != 1 || plans[0].Writes[0] != "SRC/Print/index.ts" {
		t.Fatal("path normalization failed")
	}
	for _, advance := range []bool{false, true} {
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", advance)
		if err != nil || step.Action != "held" || step.Reason != "write_conflict" {
			t.Fatalf("overlap: %+v %v", step, err)
		}
	}
}

func TestContinuationSkipsWorkerWithoutExecutionAuthority(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	directory, err := h.svc.Directory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var member string
	for _, p := range directory.People {
		if p.Seats[b.Room] == b.Worker {
			member = p.ID
		}
	}
	roles := []string{domain.WorkReview}
	if _, err = h.svc.SaveGroup(context.Background(), "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Review"}, Work: &roles, AccessIDs: []string{member}}, false); err != nil {
		t.Fatal(err)
	}
	if step := h.svc.ContinueOnDuty(ctx, b.Room, b.MemberID, "lead"); step == nil || step.Reason != "worker_missing_execute" {
		t.Fatalf("missing hold: %+v", step)
	}
	list, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{{Op: "add", Title: new("Other priority")}})
	if err != nil {
		t.Fatal(err)
	}
	b.Worker = b.MemberID
	b.Item = list[1].ID
	b.ExpectedUpdatedAt = list[1].UpdatedAt.Format(time.RFC3339Nano)
	b.Title = "Check the index"
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	if step := h.svc.ContinueOnDuty(ctx, b.Room, b.MemberID, "lead"); step == nil || step.Action != "assigned" {
		t.Fatalf("no fallback: %+v", step)
	}
}

func TestContinuationDraftsOnlyOpenStepsOfEligibleItems(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	details := "Planning note\n[ ] Editorial\n  [ ] Review\n  [ ] Ship\n[ ] Legal\n  [ ] Review\n  [ ] Proofread"
	_, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{
		{Op: "update", ID: b.Item, Details: &details},
		{Op: "add", Title: new("Verified step"), Details: new("[x] Already checked")},
		{Op: "add", Title: new("Plain request")},
		{Op: "add", Title: new("Active elsewhere"), Status: new("in_progress")},
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", false)
	if err != nil || next.Action != "plan" || len(next.Candidates) != 2 {
		t.Fatalf("candidates: %+v %v", next, err)
	}
	first := next.Candidates[0]
	if first.Item != b.Item || !first.NeedsScope || first.Remaining != 1 || len(first.Steps) != 3 || !first.Steps[0].Repeated ||
		first.Steps[0].Parents[0] != "Editorial" || first.Steps[2].Parents[0] != "Legal" || !next.Candidates[1].NeedsScope {
		t.Fatalf("missing context: %+v", first)
	}
	raw, _ := json.Marshal(next)
	if strings.Contains(string(raw), "Planning note") {
		t.Fatal("prose in draft")
	}
	if _, err = h.svc.PrepareWork(ctx, b, "lead"); err == nil {
		t.Fatal("old snapshot accepted")
	}
	b.ExpectedUpdatedAt = first.UpdatedAt
	if _, err = h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	rows, err := h.st.PlanCandidates(ctx, b.SourceRoom)
	if err != nil || len(rows) != 1 || rows[0].Title != "Plain request" {
		t.Fatalf("duplicate draft: %+v %v", rows, err)
	}
}

func TestUpcomingWorkIsScopedAndNeverAdvances(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	before := h.member(b.Room, b.MemberID)
	lead := domain.Scope(ctx)
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	check := func(viewer context.Context, reason string) {
		t.Helper()
		rows, err := h.svc.UpcomingWork(viewer, b.Room)
		if err != nil || len(rows) != 1 || rows[0].Reason != reason || rows[0].Title != b.Title {
			t.Fatalf("preview: %+v %v", rows, err)
		}
		raw, _ := json.Marshal(rows)
		for _, value := range []string{b.SourceRoom, b.TodoRoom, b.Item, plan.PlanID, b.Details, b.Acceptance, b.Writes[0], "mcp_session", "conversation_ref"} {
			if strings.Contains(string(raw), value) {
				t.Fatalf("leaked %s", value)
			}
		}
	}
	check(owner, "ready")
	check(ctx, "ready")
	other, _ := h.grant("", "Unrelated lead", "lead", b.Room, b.SourceRoom, b.TodoRoom)
	if entries, err := h.svc.UpcomingWork(other, b.Room); err != nil || len(entries) > 0 {
		t.Fatalf("unrelated manager: %+v %v", entries, err)
	}
	worker, _ := h.grant("", "Observer", "worker", b.Room)
	if _, err = h.svc.UpcomingWork(worker, b.Room); err == nil {
		t.Fatal("worker got a preview")
	}
	if views, err := h.svc.Tasks(owner, "home"); err != nil || len(views) != 0 {
		t.Fatal("reading dispatched work")
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("preview advanced chat")
	}
	list, err := h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "add", Title: new("Earlier delivery")}})
	if err != nil {
		t.Fatal(err)
	}
	check(ctx, "todo_pending")
	if _, err = h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "update", ID: list[0].ID, Status: new("done")}}); err != nil {
		t.Fatal(err)
	}
	check(ctx, "ready")
	h.grant(lead.ID, "Planner", "lead", b.Room, b.TodoRoom)
	if _, err = h.svc.UpcomingWork(ctx, b.Room); err == nil {
		t.Fatal("old invitation still works")
	}
	fresh, err := h.svc.ResolveAccess(owner, lead.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := h.svc.UpcomingWork(domain.WithAccess(owner, fresh), b.Room); err != nil || len(entries) > 0 {
		t.Fatal("hidden source disclosed")
	}
	check(owner, "planner_access")
}

func TestContinuationChecksExistingTodoSourceAndAuthority(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	if _, err := h.svc.PrepareWork(ctx, b, "wrong"); err == nil {
		t.Fatal("another session prepared work")
	}
	if _, err := h.svc.PrepareWork(context.Background(), b, "lead"); err == nil {
		t.Fatal("missing invitation")
	}
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	check := func(reason string) {
		t.Helper()
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		if err != nil || step.Reason != reason || step.Action == "assigned" {
			t.Fatalf("expected %s, got %+v %v", reason, step, err)
		}
	}
	todo, err := h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "add", Title: new("Existing job")}})
	if err != nil {
		t.Fatal(err)
	}
	check("todo_pending")
	if _, err = h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "update", ID: todo[0].ID, Status: new("done")}}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{{Op: "update", ID: b.Item, Details: new("New constraints")}}); err != nil {
		t.Fatal(err)
	}
	check("source_changed")
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", plan.PlanID); err != nil {
		t.Fatal(err)
	}
	check("inspect_pending_items")
	a := domain.Scope(ctx)
	h.grant(a.ID, "Planner", "lead", "delivery")
	if _, err = h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true); err == nil {
		t.Fatal("stale access after revocation")
	}
}
