package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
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

func reassignFixture(t *testing.T) (*channelHub, context.Context, domain.WorkBrief, string, string) {
	t.Helper()
	h, ctx, b := workPlanFixture(t)
	other, a := h.grant("", "Backup", "worker", b.Room)
	if _, err := h.svc.JoinRoom(other, domain.JoinRoomInput{Room: b.Room, AgentName: "Backup", MCPSessionID: "other"}); err != nil {
		t.Fatal(err)
	}
	target := a.Seats[b.Room]
	raw, _ := json.Marshal(map[string]any{"op": "staff", "department": b.Department, "member": target})
	if _, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, raw); err != nil {
		t.Fatal(err)
	}
	b.Constraints = []string{"Keep approval marks"}
	b.Requirements = &domain.WorkRequirements{TaskType: "testing", Difficulty: "routine"}
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	return h, ctx, b, plan.PlanID, target
}

func TestComparePreparedWorkRequiresVisiblePlanAndActivePlanner(t *testing.T) {
	h, ctx, b, id, target := reassignFixture(t)
	read := func(viewer context.Context, session, plan string) (domain.PlanEvidence, error) {
		return h.svc.ComparePreparedWork(viewer, b.Room, b.MemberID, session, plan)
	}
	owner := context.Background()
	before := h.member(b.Room, b.MemberID)
	first, err := read(ctx, "lead", id)
	if err != nil || first.Worker != b.Worker || first.Reason != "ready" || first.Requirements != *b.Requirements || len(first.Members) != 3 {
		t.Fatalf("unexpected comparison: %+v %v", first, err)
	}
	plans, err := h.svc.OwnerUpcoming(owner, b.Room)
	if err != nil || len(plans) != 1 {
		t.Fatalf("owner plan: %v %v", plans, err)
	}
	compare := func(who context.Context, project, ref string, revision int64) (domain.PlanEvidence, error) {
		return h.svc.CompareOwnerPlan(who, project, ref, revision)
	}
	ref := plans[0].Reference
	report, err := compare(owner, b.Room, ref, first.Revision)
	if err != nil || report.Reference != ref || report.PlanID != "" || first.Reference != "" || first.PlanID != id {
		t.Fatalf("owner and planner handles: %v %v", report, err)
	}
	report.Reference, report.PlanID = "", id
	actual, _ := json.Marshal(report)
	expect, _ := json.Marshal(first)
	if string(actual) != string(expect) {
		t.Fatal("owner did not see the same department evidence")
	}
	if _, err := compare(ctx, b.Room, ref, first.Revision); err == nil {
		t.Fatal("planner used owner comparison")
	}
	if _, err := compare(owner, b.Room, ref, first.Revision+1); err == nil {
		t.Fatal("stale board comparison")
	}
	if _, err := compare(owner, b.SourceRoom, ref, first.Revision); err == nil {
		t.Fatal("cross-room comparison")
	}
	for _, row := range first.Members {
		if row.Accepted.MeanCostUSD != nil || row.Accepted.MeanWallSeconds != nil || row.Accepted.Tasks != 0 || row.Availability != "available" {
			t.Fatalf("invented measurements: %+v", row)
		}
	}
	raw, _ := json.Marshal(first)
	for _, hidden := range []string{b.Item, b.SourceRoom, b.TodoRoom, b.Details, b.Title, b.Acceptance, b.Writes[0], b.Constraints[0], "mcp_session_id", "conversation_ref"} {
		if strings.Contains(string(raw), hidden) {
			t.Fatalf("comparison exposed %q", hidden)
		}
	}
	if _, err := read(owner, "lead", id); err == nil {
		t.Fatal("unscoped read")
	}
	if _, err := read(ctx, "stale", id); err == nil {
		t.Fatal("stale session read")
	}
	after := h.member(b.Room, b.MemberID)
	if after.LastReadSeq != before.LastReadSeq || after.LastDeliveredSeq != before.LastDeliveredSeq {
		t.Fatal("report advanced chat")
	}
	moved, err := h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", id, target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read(ctx, "lead", id); err == nil {
		t.Fatal("stale handle exposed reassigned plan")
	}
	if _, err := compare(owner, b.Room, ref, first.Revision); err == nil {
		t.Fatal("stale owner reference exposed reassigned plan")
	}
	now, err := read(ctx, "lead", moved.PlanID)
	if err != nil || now.Worker != target || now.Revision != first.Revision {
		t.Fatalf("reassigned report: %+v %v", now, err)
	}
	a := domain.Scope(ctx)
	h.grant(a.ID, "Planner", "lead", b.Room, b.TodoRoom)
	if _, err := read(ctx, "lead", moved.PlanID); err == nil {
		t.Fatal("stale invitation exposed report")
	}
	fresh, err := h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = read(domain.WithAccess(owner, fresh), "lead", moved.PlanID); err == nil {
		t.Fatal("missing source access exposed report")
	}
}

func TestReassignPreparedWorkChangesOnlyItsWorker(t *testing.T) {
	h, ctx, b, id, target := reassignFixture(t)
	second := b
	items, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{{Op: "add", Title: new("Additional pages")}})
	if err != nil {
		t.Fatal(err)
	}
	second.Item, second.Title, second.ExpectedUpdatedAt = items[1].ID, "Second", items[1].UpdatedAt.Format(time.RFC3339Nano)
	if _, err = h.svc.PrepareWork(ctx, second, "lead"); err != nil {
		t.Fatal(err)
	}
	read := func() []domain.PreparedWork {
		t.Helper()
		plans, err := h.st.WorkPlans(ctx, b.Room)
		if err != nil || len(plans) != 2 {
			t.Fatalf("plans: %v", err)
		}
		return plans
	}
	old := read()
	before := h.member(b.Room, b.MemberID)
	move := func(plan, worker string) (domain.Continuation, error) {
		return h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", plan, worker)
	}
	if _, err := move(id, b.Worker); err == nil {
		t.Fatal("same employee accepted")
	}
	if _, err := h.svc.ReassignWork(ctx, b.Room, b.MemberID, "other", id, target); err == nil {
		t.Fatal("stale session changed worker")
	}
	if _, err := move(id, "unrelated"); err == nil {
		t.Fatal("unrelated worker accepted")
	}
	if _, err := h.svc.UpdateRoom(context.Background(), b.SourceRoom, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := move(id, target); err == nil {
		t.Fatal("edited held source")
	}
	if _, err := h.svc.UpdateRoom(context.Background(), b.SourceRoom, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	moved, err := move(id, target)
	if err != nil || moved.PlanID == id || moved.Action != "reassigned" {
		t.Fatalf("move: %+v %v", moved, err)
	}
	old[0].PlanID, old[0].Worker = moved.PlanID, target
	if !reflect.DeepEqual(read(), old) {
		t.Fatal("scope or plan order changed")
	}
	if _, err := move(id, target); err == nil {
		t.Fatal("stale move applied twice")
	}
	if _, err := h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", id); err == nil {
		t.Fatal("retired plan ID still valid")
	}
	back, err := move(moved.PlanID, b.Worker)
	if err != nil || back.PlanID == id || back.PlanID == moved.PlanID {
		t.Fatalf("move back revived an old plan: %+v %v", back, err)
	}
	if _, err := move(id, target); err == nil {
		t.Fatal("old ID revived after moving back")
	}
	if list, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(list) != 0 {
		t.Fatal("reassignment dispatched work")
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("move advanced chat")
	}
}

func TestReassignDoesNotReviveWithdrawnPlan(t *testing.T) {
	h, ctx, b, original, target := reassignFixture(t)
	move := func(id string) (domain.Continuation, error) {
		return h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", id, target)
	}
	first, err := move(original)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", first.PlanID); err != nil {
		t.Fatal(err)
	}
	again, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil || again.PlanID == original {
		t.Fatalf("recreated stale ID: %v", err)
	}
	if _, err = move(original); err == nil {
		t.Fatal("stale edit hit recreated plan")
	}
	if replay, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil || replay.PlanID != again.PlanID {
		t.Fatalf("prepare retry created another version: %v", err)
	}
	second, err := move(again.PlanID)
	if err != nil || second.PlanID == first.PlanID {
		t.Fatalf("move revived withdrawn ID: %v", err)
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", first.PlanID); err == nil {
		t.Fatal("old withdrawal affected recreated plan")
	}
}

func TestOwnerPlanReassignmentUsesCurrentRevisionAndRoles(t *testing.T) {
	h, ctx, b, _, target := reassignFixture(t)
	owner := context.Background()
	load := func() domain.OwnerUpcoming {
		t.Helper()
		plans, err := h.svc.OwnerUpcoming(owner, b.Room)
		if err != nil || len(plans) != 1 {
			t.Fatal("expected exactly one plan")
		}
		return plans[0]
	}
	initial := load()
	before, err := h.st.Company(owner, b.Room)
	if err != nil {
		t.Fatal(err)
	}
	move := func(who context.Context, project string, rev int64, worker string) error {
		return h.svc.ReassignOwnerPlan(who, project, initial.Reference, worker, rev)
	}
	if move(ctx, b.Room, before.Revision, target) == nil || move(owner, "general", before.Revision, target) == nil ||
		move(owner, b.Room, before.Revision-1, target) == nil || move(owner, b.Room, before.Revision, b.Worker) == nil {
		t.Fatal("foreign, stale or unchanged employee accepted")
	}
	roles := []string{domain.WorkReview}
	if _, err = h.svc.SaveGroup(owner, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Review only"}, Work: &roles, AccessIDs: []string{domain.Scope(ctx).ID}}, false); err != nil {
		t.Fatal(err)
	}
	if move(owner, b.Room, before.Revision, target) == nil {
		t.Fatal("lost planner roles did not stop reassignment")
	}
	if got := load(); got.Reference != initial.Reference || got.Worker != b.Worker {
		t.Fatal("rejected action changed the plan")
	}
}

func TestOwnerReassignmentAndAdvanceCommitOneVersion(t *testing.T) {
	h, ctx, b, _, target := reassignFixture(t)
	owner := context.Background()
	plans, err := h.svc.OwnerUpcoming(owner, b.Room)
	if err != nil || len(plans) != 1 {
		t.Fatal("missing upcoming work")
	}
	view, err := h.st.Company(owner, b.Room)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	edit := make(chan error, 1)
	run := make(chan error, 1)
	go func() {
		<-start
		edit <- h.svc.ReassignOwnerPlan(owner, b.Room, plans[0].Reference, target, view.Revision)
	}()
	go func() {
		<-start
		_, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		run <- err
	}()
	close(start)
	changed, advance := <-edit, <-run
	want := b.Worker
	if changed == nil {
		want = target
		if advance != nil {
			_, advance = h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		}
	}
	if advance != nil {
		t.Fatal(advance)
	}
	jobs, err := h.svc.Tasks(owner, "home")
	if err != nil || len(jobs) != 1 || jobs[0].Worker != want {
		t.Fatalf("conflicting assignment: %+v %v", jobs, err)
	}
	todo, err := h.svc.Roadmap(owner, b.TodoRoom)
	if err != nil || len(todo) != 1 || len(todo[0].Tasks) != 1 || todo[0].Tasks[0].ID != jobs[0].ID {
		t.Fatal("unexpected links")
	}
	if err = h.svc.ReassignOwnerPlan(owner, b.Room, plans[0].Reference, target, view.Revision); err == nil {
		t.Fatal("changed consumed plan")
	}
}

func TestOwnerAndPlannerPausesAreIndependent(t *testing.T) {
	h, ctx, b, id, worker := reassignFixture(t)
	owner := context.Background()
	controls := func() domain.OwnerUpcoming {
		t.Helper()
		rows, err := h.svc.OwnerUpcoming(owner, b.Room)
		if err != nil || len(rows) != 1 {
			t.Fatalf("controls: %v", err)
		}
		return rows[0]
	}
	edit := func(ref string, hold bool) error { return h.svc.SetOwnerPlanHold(owner, b.Room, ref, hold) }
	if _, err := h.svc.OwnerUpcoming(ctx, b.Room); err == nil {
		t.Fatal("planner read owner controls")
	}
	first := controls()
	if err := h.svc.SetOwnerPlanHold(ctx, b.Room, first.Reference, true); err == nil {
		t.Fatal("planner set owner hold")
	}
	if err := edit(first.Reference, true); err != nil {
		t.Fatal(err)
	}
	row := controls()
	if !row.OwnerHeld || row.LeadHeld || row.Reason != "owner_held" {
		t.Fatalf("owner pause missing: %+v", row)
	}
	if err := edit(first.Reference, false); err == nil {
		t.Fatal("stale release accepted")
	}
	saved, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil || saved.PlanID == id {
		t.Fatalf("retry: %v", err)
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", saved.PlanID); err == nil {
		t.Fatal("planner withdrew owner pause")
	}
	if _, err = h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", saved.PlanID, false); err == nil {
		t.Fatal("planner released owner pause")
	}
	paused, err := h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", saved.PlanID, true)
	if err != nil {
		t.Fatal(err)
	}
	switched, err := h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", paused.PlanID, worker)
	if err != nil {
		t.Fatal(err)
	}
	both := controls()
	if !both.OwnerHeld || !both.LeadHeld || both.Worker != worker {
		t.Fatal("lost one of the pauses")
	}
	if err = edit(row.Reference, false); err == nil {
		t.Fatal("released a changed plan")
	}
	if err = edit(both.Reference, false); err != nil {
		t.Fatal(err)
	}
	held, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
	if err != nil || held.Reason != "plan_held" || held.PlanID == switched.PlanID {
		t.Fatalf("lost lead hold: %+v %v", held, err)
	}
	if _, err = h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", held.PlanID, false); err != nil {
		t.Fatal(err)
	}
	if tasks, err := h.svc.Tasks(ctx, "home"); err != nil || len(tasks) != 0 {
		t.Fatal("release triggered dispatch")
	}
	step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
	if err != nil || step.Action != "assigned" {
		t.Fatalf("no assignment: %+v %v", step, err)
	}
	if err = edit(both.Reference, true); err == nil {
		t.Fatal("changed a consumed plan")
	}
}

func TestHoldCompetesWithAdvanceWithoutPartialDelivery(t *testing.T) {
	t.Run("lead", func(t *testing.T) { testHoldRace(t, false) })
	t.Run("owner", func(t *testing.T) { testHoldRace(t, true) })
}

func testHoldRace(t *testing.T, owner bool) {
	h, ctx, b, id, _ := reassignFixture(t)
	controls, err := h.svc.OwnerUpcoming(context.Background(), b.Room)
	if err != nil || len(controls) != 1 {
		t.Fatal("expected one pending plan")
	}
	start := make(chan struct{})
	type result struct {
		step domain.Continuation
		err  error
	}
	held, advanced := make(chan result, 1), make(chan result, 1)
	go func() {
		<-start
		if owner {
			err := h.svc.SetOwnerPlanHold(context.Background(), b.Room, controls[0].Reference, true)
			held <- result{err: err}
			return
		}
		step, err := h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", id, true)
		held <- result{step, err}
	}()
	go func() {
		<-start
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		advanced <- result{step, err}
	}()
	close(start)
	hold, run := <-held, <-advanced
	plans, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil {
		t.Fatal(err)
	}
	todo, err := h.svc.Roadmap(ctx, b.TodoRoom)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := h.svc.Tasks(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if hold.err == nil {
		if len(plans) != 1 || plans[0].OwnerHeld != owner || plans[0].Held == owner || (!owner && plans[0].PlanID != hold.step.PlanID) ||
			plans[0].PlanID == id || len(todo) != 0 || len(tasks) != 0 || run.step.Action == "assigned" {
			t.Fatalf("dispatch leaked past a pause: %+v %+v", hold, run)
		}
		return
	}
	if run.err != nil || run.step.Action != "assigned" || len(plans) != 0 || len(todo) != 1 || len(tasks) != 1 || run.step.Task != tasks[0].ID {
		t.Fatalf("missing assignment after losing pause: %+v %+v", hold, run)
	}
}

func TestPlanHoldPreservesBriefAcrossEdits(t *testing.T) {
	h, ctx, b, id, worker := reassignFixture(t)
	set := func(plan string, hold bool) (domain.Continuation, error) {
		return h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", plan, hold)
	}
	if _, err := set(id, false); err == nil {
		t.Fatal("resumed an active plan")
	}
	if _, err := h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "other", id, true); err == nil {
		t.Fatal("wrong session changed plan")
	}
	block, err := set(id, true)
	if err != nil || block.PlanID == id || block.Reason != "plan_held" {
		t.Fatalf("hold: %+v %v", block, err)
	}
	if _, err = set(block.PlanID, true); err == nil {
		t.Fatal("double hold accepted")
	}
	replay, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil || replay.PlanID != block.PlanID {
		t.Fatalf("prepare changed hold: %+v %v", replay, err)
	}
	if _, err = set(id, false); err == nil {
		t.Fatal("stale plan resumed")
	}
	moved, err := h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", block.PlanID, worker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set(block.PlanID, false); err == nil {
		t.Fatal("retired hold ID resumed changed plan")
	}
	next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
	if err != nil || next.PlanID != moved.PlanID || next.Reason != "plan_held" {
		t.Fatalf("lost pause: %+v %v", next, err)
	}
	plan, err := h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", moved.PlanID, false)
	if err != nil || plan.PlanID == moved.PlanID || plan.PlanID == id || plan.Action != "resumed" {
		t.Fatalf("resume: %+v %v", plan, err)
	}
	b.Worker = worker
	stored, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(stored) != 1 || stored[0].Held || !reflect.DeepEqual(stored[0].WorkBrief, b) {
		t.Fatal("hold edited delivery scope")
	}
}

func TestReassignAndAdvanceNeverDispatchSupersededPlan(t *testing.T) {
	h, ctx, b, id, target := reassignFixture(t)
	start := make(chan struct{})
	type result struct {
		step domain.Continuation
		err  error
	}
	moved, advanced := make(chan result, 1), make(chan result, 1)
	go func() {
		<-start
		step, err := h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", id, target)
		moved <- result{step, err}
	}()
	go func() {
		<-start
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		advanced <- result{step, err}
	}()
	close(start)
	edit, run := <-moved, <-advanced
	want := b.Worker
	if edit.err == nil {
		want = target
		if run.err != nil || run.step.Action != "assigned" {
			run.step, run.err = h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		}
	}
	if run.err != nil || run.step.Action != "assigned" {
		t.Fatalf("no assignment: %+v", run)
	}
	rows, err := h.svc.Tasks(ctx, "home")
	if err != nil || len(rows) != 1 || rows[0].Worker != want || rows[0].ID != run.step.Task {
		t.Fatalf("wrong employee after race: %+v %v", rows, err)
	}
	todo, err := h.svc.Roadmap(ctx, b.TodoRoom)
	if err != nil || len(todo) != 1 || len(todo[0].Tasks) != 1 || todo[0].Tasks[0].ID != rows[0].ID {
		t.Fatalf("conflicting Todo: %+v %v", todo, err)
	}
	if _, err := h.svc.ReassignWork(ctx, b.Room, b.MemberID, "lead", run.step.PlanID, b.Worker); err == nil {
		t.Fatal("changed dispatched plan")
	}
}

func TestPreparedConstraintsKeepTheAuthorizedOrder(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	prepare := func(rules ...string) (domain.Continuation, error) {
		b.Constraints = rules
		return h.svc.PrepareWork(ctx, b, "lead")
	}
	limit := strings.Repeat("\U0001F4C4", 250)
	for _, invalid := range [][]string{
		{"  \t"}, {"\ufeff"}, {"check", " check\n"}, {limit + "x"}, make([]string, 13),
	} {
		if _, err := prepare(invalid...); err == nil {
			t.Fatal("invalid rules accepted")
		}
	}
	legacy, err := prepare()
	if err != nil {
		t.Fatal(err)
	}
	if empty, err := prepare([]string{}...); err != nil || empty.PlanID != legacy.PlanID {
		t.Fatal("empty list changed a legacy plan")
	}
	if _, err := h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", legacy.PlanID); err != nil {
		t.Fatal(err)
	}
	rules := []string{"Keep captions", limit}
	p, err := prepare("\ufeffKeep captions\u00a0", limit)
	if err != nil || p.PlanID == legacy.PlanID {
		t.Fatalf("unable to bind rules: %v", err)
	}
	if retry, err := prepare(rules...); err != nil || retry.PlanID != p.PlanID {
		t.Fatal("normalizing rules changed the plan")
	}
	if _, err = prepare(rules[1], rules[0]); err == nil {
		t.Fatal("rule order changed without withdrawal")
	}
	plans, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(plans) != 1 || !slices.Equal(plans[0].Constraints, rules) {
		t.Fatal("ordered constraints were not retained")
	}
}

func TestReplacePlanInputKeepsBothHoldsAndOnlyOneEditWins(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	act := func(op, id, title string) string {
		t.Helper()
		change := map[string]any{"op": op, "department": b.Department, "title": title, "acceptance": "Pass", "writes": []string{}}
		if id != "" {
			change["id"] = id
			change["version"] = 1
		}
		raw, _ := json.Marshal(change)
		v, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, raw)
		if err != nil {
			t.Fatal(err)
		}
		return v.Receipt.ID
	}
	old := act("create", "", "Master")
	other := act("create", "", "Cover")
	b.DependsOn = []string{old, other}
	b.Constraints = []string{"Check each page", "Keep numbering"}
	b.Requirements = &domain.WorkRequirements{TaskType: "testing", Difficulty: "complex"}
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", plan.PlanID, true); err != nil {
		t.Fatal(err)
	}
	controls, err := h.svc.OwnerUpcoming(owner, b.Room)
	if err != nil || len(controls) != 1 {
		t.Fatalf("owner view: %v", err)
	}
	if err = h.svc.SetOwnerPlanHold(owner, b.Room, controls[0].Reference, true); err != nil {
		t.Fatal(err)
	}
	act("revise", old, "New master")
	read := func() domain.PreparedWork {
		t.Helper()
		rows, err := h.st.WorkPlans(ctx, b.Room)
		if err != nil || len(rows) != 1 {
			t.Fatalf("plan: %v", err)
		}
		return rows[0]
	}
	prior := read()
	report, err := h.svc.PreparedInputs(ctx, b.Room, b.MemberID, "lead", prior.PlanID)
	if err != nil || len(report.Inputs) != 2 || report.Inputs[0].Replacement == nil || !prior.OwnerHeld || !prior.Held {
		t.Fatalf("setup failed: %+v %v", report, err)
	}
	checkPreview := func(want ...string) {
		t.Helper()
		for _, viewer := range []context.Context{owner, ctx} {
			rows, err := h.svc.UpcomingWork(viewer, b.Room)
			if err != nil || len(rows) != 1 || rows[0].Reason != "owner_held" || rows[0].Task != "" ||
				!slices.Equal(rows[0].RetiredInputIDs, want) {
				t.Fatalf("input preview during both pauses: %+v %v", rows, err)
			}
		}
	}
	checkPreview(old)
	next := report.Inputs[0].Replacement.ID
	change := func(session, original, replacement string, rev int64) (domain.Continuation, error) {
		return h.svc.ReplacePlanInput(ctx, b.Room, b.MemberID, session, prior.PlanID, original, replacement, rev)
	}
	for _, bad := range []struct {
		session, old, next string
		rev                int64
	}{
		{"stale", old, next, report.Revision}, {"lead", old, next, report.Revision + 1}, {"lead", old, other, report.Revision},
		{"lead", other, next, report.Revision}, {"lead", old, "T999", report.Revision}, {"lead", next, old, report.Revision},
	} {
		if _, err := change(bad.session, bad.old, bad.next, bad.rev); err == nil {
			t.Fatalf("invalid change %+v", bad)
		}
	}
	if _, err = h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err = change("lead", old, next, report.Revision); err == nil {
		t.Fatal("edited while source paused")
	}
	if _, err = h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(prior, read()) {
		t.Fatal("rejected edit changed a plan")
	}
	start := make(chan struct{})
	done := make(chan string, 2)
	for range 2 {
		go func() {
			<-start
			out, err := change("lead", old, next, report.Revision)
			if err != nil {
				done <- ""
				return
			}
			done <- out.PlanID
		}()
	}
	close(start)
	a, z := <-done, <-done
	if (a == "") == (z == "") {
		t.Fatalf("expected one winner: %q %q", a, z)
	}
	latest := read()
	if latest.PlanID == prior.PlanID || latest.PlanID != a+z {
		t.Fatal("missing fresh plan ID")
	}
	prior.PlanID = latest.PlanID
	prior.DependsOn = []string{other, next}
	slices.Sort(prior.DependsOn)
	if !reflect.DeepEqual(prior, latest) {
		t.Fatal("edit changed another input, pause, employee or work scope")
	}
	checkPreview()
	if v, err := h.st.Company(ctx, b.Room); err != nil || v.Revision != report.Revision {
		t.Fatal("edited the project")
	}
	if todo, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(todo) != 0 {
		t.Fatal("created a Todo")
	}
}

func TestRetiredPlanPreviewKeepsEveryCancelledInputScoped(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	act := func(change map[string]any) string {
		t.Helper()
		raw, err := json.Marshal(change)
		if err != nil {
			t.Fatal(err)
		}
		v, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, raw)
		if err != nil {
			t.Fatal(err)
		}
		return v.Receipt.ID
	}
	for _, title := range []string{"Cover", "Index"} {
		b.DependsOn = append(b.DependsOn, act(map[string]any{"op": "create", "department": b.Department,
			"title": title, "acceptance": "Verified", "writes": []string{}}))
	}
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range b.DependsOn {
		act(map[string]any{"op": "cancel", "id": id, "version": 1, "note": "Retired"})
	}
	preview, err := h.svc.UpcomingWork(ctx, b.Room)
	slices.Sort(b.DependsOn)
	if err != nil || len(preview) != 1 || preview[0].Reason != "input_retired" || preview[0].Task != b.DependsOn[0] ||
		!slices.Equal(preview[0].RetiredInputIDs, b.DependsOn) {
		t.Fatalf("expected both pinned cancellations: %+v %v", preview, err)
	}
	other, _ := h.grant("", "Other planner", "lead", b.Room, b.SourceRoom, b.TodoRoom)
	if rows, err := h.svc.UpcomingWork(other, b.Room); err != nil || len(rows) != 0 {
		t.Fatalf("unrelated lead preview: %+v %v", rows, err)
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", plan.PlanID); err != nil {
		t.Fatal(err)
	}
	if rows, err := h.svc.UpcomingWork(ctx, b.Room); err != nil || len(rows) != 0 {
		t.Fatalf("withdrawn plan preview: %+v %v", rows, err)
	}
}

func TestPlanImpactRechecksThePlannerAndChecklistGrants(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	body, _ := json.Marshal(map[string]any{"op": "create", "department": b.Department, "title": "Source", "acceptance": "Verify", "writes": []string{}})
	task, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, body)
	if err != nil {
		t.Fatal(err)
	}
	b.DependsOn = []string{task.Receipt.ID}
	p, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", p.PlanID, true); err != nil {
		t.Fatal(err)
	}
	rows, err := h.svc.OwnerUpcoming(owner, b.Room)
	if err != nil || len(rows) != 1 {
		t.Fatal("missing upcoming plan")
	}
	if err = h.svc.SetOwnerPlanHold(owner, b.Room, rows[0].Reference, true); err != nil {
		t.Fatal(err)
	}
	read := func(who context.Context) (domain.PlanImpact, error) {
		return h.svc.PlanImpact(who, b.Room, task.Receipt.ID, task.Receipt.Version, task.Revision)
	}
	before := h.member(b.Room, b.MemberID)
	for _, who := range []context.Context{owner, ctx} {
		report, err := read(who)
		if err != nil || len(report.Plans) != 1 || !report.Plans[0].LeadHeld || !report.Plans[0].OwnerHeld {
			t.Fatalf("visible pauses: %+v %v", report, err)
		}
	}
	after := h.member(b.Room, b.MemberID)
	if after.LastReadSeq != before.LastReadSeq || after.LastDeliveredSeq != before.LastDeliveredSeq {
		t.Fatal("preview moved chat position")
	}
	a := domain.Scope(ctx)
	h.grant(a.ID, "Planner", "lead", b.Room, b.TodoRoom)
	if _, err = read(ctx); err == nil {
		t.Fatal("stale grant exposed a plan")
	}
	fresh, err := h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	report, err := read(domain.WithAccess(owner, fresh))
	if err != nil || len(report.Plans) != 0 {
		t.Fatalf("missing source grant: %+v %v", report, err)
	}
}

func TestConfirmGoalRequiresExactReviewAndKeepsBothPauses(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	body, _ := json.Marshal(map[string]any{"op": "create", "department": b.Department, "title": "Proof", "acceptance": "Checked", "writes": []string{}})
	input, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, body)
	if err != nil {
		t.Fatal(err)
	}
	b.DependsOn = []string{input.Receipt.ID}
	b.Requirements = &domain.WorkRequirements{TaskType: "testing", Difficulty: "complex"}
	b.Constraints = []string{"Check the cover", "Review the index"}
	saved, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", saved.PlanID, true); err != nil {
		t.Fatal(err)
	}
	controls, err := h.svc.OwnerUpcoming(owner, b.Room)
	if err != nil || len(controls) != 1 {
		t.Fatal("owner view")
	}
	if err = h.svc.SetOwnerPlanHold(owner, b.Room, controls[0].Reference, true); err != nil {
		t.Fatal(err)
	}
	review := func() domain.SavedBrief {
		t.Helper()
		page, err := h.svc.ListPreparedWork(ctx, b.Room, b.MemberID, "lead", "")
		if err != nil || len(page.Plans) != 1 {
			t.Fatalf("plans: %v", err)
		}
		data, err := h.svc.PreparedBrief(ctx, b.Room, b.MemberID, "lead", page.Plans[0].PlanID)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	confirm := func(data domain.SavedBrief) (domain.Continuation, error) {
		return h.svc.ConfirmPlanGoal(ctx, b.Room, b.MemberID, "lead", data)
	}
	if _, err = confirm(review()); err == nil {
		t.Fatal("confirmed a current plan")
	}
	change := func(version int, title string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"op": "revise_goal", "goal": map[string]any{"version": version,
			"objective": title, "criteria": []string{}, "constraints": []string{}, "decisions": []string{}, "reason": "New audience"}})
		if _, err := h.svc.CompanyAction(owner, b.Room, "", "", true, raw); err != nil {
			t.Fatal(err)
		}
	}
	change(1, "Edition 2")
	old := review()
	change(2, "Edition 3")
	if _, err = confirm(old); err == nil {
		t.Fatal("a concurrent goal was ignored")
	}
	current := review()
	if _, err = h.svc.ConfirmPlanGoal(owner, b.Room, b.MemberID, "lead", current); err == nil {
		t.Fatal("unscoped change")
	}
	if _, err = h.svc.ConfirmPlanGoal(ctx, b.Room, b.MemberID, "stale", current); err == nil {
		t.Fatal("old session")
	}
	for _, alter := range []func(*domain.SavedBrief){
		func(x *domain.SavedBrief) { x.Revision++ },
		func(x *domain.SavedBrief) { x.CurrentGoal++ },
		func(x *domain.SavedBrief) { x.GoalVersion++ },
		func(x *domain.SavedBrief) { x.Round++ },
		func(x *domain.SavedBrief) { x.OwnerHeld = false },
		func(x *domain.SavedBrief) { x.Held = false },
		func(x *domain.SavedBrief) { x.Brief.Writes = []string{"other"} },
		func(x *domain.SavedBrief) { x.Brief.DependsOn = nil },
		func(x *domain.SavedBrief) { x.Brief.Requirements = nil },
		func(x *domain.SavedBrief) { x.Brief.Constraints = []string{"Review the index", "Check the cover"} },
		func(x *domain.SavedBrief) { x.Brief.Details = "Changed" },
		func(x *domain.SavedBrief) { x.Brief.Worker = b.MemberID },
	} {
		data := current
		alter(&data)
		if _, err := confirm(data); err == nil {
			t.Fatalf("edited brief accepted: %+v", data)
		}
	}
	if !reflect.DeepEqual(current, review()) {
		t.Fatal("rejected confirmation altered the original")
	}
	before := h.member(b.Room, b.MemberID)
	results := make(chan string, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			out, err := confirm(current)
			if err != nil {
				results <- ""
				return
			}
			results <- out.PlanID
		}()
	}
	close(start)
	first, second := <-results, <-results
	if (first == "") == (second == "") {
		t.Fatal("expected one winner")
	}
	after := review()
	if after.PlanID == current.PlanID || after.PlanID != first+second || after.GoalVersion != 3 || !after.Held || !after.OwnerHeld {
		t.Fatalf("confirmed: %+v", after)
	}
	current.PlanID = after.PlanID
	current.GoalVersion = 3
	if !reflect.DeepEqual(current, after) {
		t.Fatal("unrelated plan fields changed")
	}
	cursor := h.member(b.Room, b.MemberID)
	if cursor.LastReadSeq != before.LastReadSeq || cursor.LastDeliveredSeq != before.LastDeliveredSeq {
		t.Fatal("confirmation moved chat")
	}
	if items, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(items) > 0 {
		t.Fatal("confirmation created work")
	}
}

func TestConfirmGoalRejectsChangedSourceRetiredInputAndLostTeam(t *testing.T) {
	for _, scenario := range []string{"source", "input", "team", "role", "checklist"} {
		t.Run(scenario, func(t *testing.T) {
			h, ctx, b := workPlanFixture(t)
			owner := context.Background()
			act := func(change map[string]any) string {
				t.Helper()
				raw, _ := json.Marshal(change)
				view, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, raw)
				if err != nil {
					t.Fatal(err)
				}
				return view.Receipt.ID
			}
			if scenario == "input" {
				b.DependsOn = []string{act(map[string]any{"op": "create", "department": b.Department, "title": "Proof", "acceptance": "Checked", "writes": []string{}})}
			}
			saved, err := h.svc.PrepareWork(ctx, b, "lead")
			if err != nil {
				t.Fatal(err)
			}
			raw := json.RawMessage(`{"op":"revise_goal","goal":{"version":1,"objective":"New edition","reason":"New readers","criteria":[],"constraints":[],"decisions":[]}}`)
			if _, err = h.svc.CompanyAction(owner, b.Room, "", "", true, raw); err != nil {
				t.Fatal(err)
			}
			if scenario == "input" {
				act(map[string]any{"op": "cancel", "id": b.DependsOn[0], "version": 1, "note": "Withdraw proof"})
			}
			if scenario == "team" {
				act(map[string]any{"op": "release", "department": b.Department, "member": b.Worker})
			}
			data, err := h.svc.PreparedBrief(ctx, b.Room, b.MemberID, "lead", saved.PlanID)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "source":
				if _, err = h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{{Op: "update", ID: b.Item, Details: new("Change the source")}}); err != nil {
					t.Fatal(err)
				}
			case "role":
				roles := []string{domain.WorkPlan}
				if _, err = h.svc.SaveGroup(owner, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Planning"}, Work: &roles, AccessIDs: []string{domain.Scope(ctx).ID}}, false); err != nil {
					t.Fatal(err)
				}
			case "checklist":
				h.grant(domain.Scope(ctx).ID, "Planner", "lead", b.Room, b.TodoRoom)
			}
			if _, err = h.svc.ConfirmPlanGoal(ctx, b.Room, b.MemberID, "lead", data); err == nil {
				t.Fatal("invalid confirmation accepted")
			}
			if items, err := h.svc.Roadmap(owner, b.TodoRoom); err != nil || len(items) != 0 {
				t.Fatal("unexpected Todo")
			}
		})
	}
}

func TestSavedBriefIsPrivateToOneCurrentJoinedPlanner(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	body, _ := json.Marshal(map[string]any{"op": "create", "title": "Earlier proof", "department": b.Department, "acceptance": "Check", "writes": []string{}})
	input, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, body)
	if err != nil {
		t.Fatal(err)
	}
	b.DependsOn = []string{input.Receipt.ID}
	b.Constraints = []string{"Inspect signatures", "Keep footer"}
	b.Requirements = &domain.WorkRequirements{TaskType: "testing", Difficulty: "routine"}
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	read := func(who context.Context, session, id string) (domain.SavedBrief, error) {
		return h.svc.PreparedBrief(who, b.Room, b.MemberID, session, id)
	}
	owner := context.Background()
	for _, bad := range []struct {
		who         context.Context
		session, id string
	}{
		{owner, "lead", plan.PlanID}, {ctx, "other", plan.PlanID}, {ctx, "lead", ""}, {ctx, "lead", "unknown"},
	} {
		if data, e := read(bad.who, bad.session, bad.id); e == nil || data.Brief.Title != "" {
			t.Fatal("unexpected plan access")
		}
	}
	controls, err := h.svc.OwnerUpcoming(owner, b.Room)
	if err != nil || len(controls) != 1 {
		t.Fatal("owner controls")
	}
	if err = h.svc.SetOwnerPlanHold(owner, b.Room, controls[0].Reference, true); err != nil {
		t.Fatal(err)
	}
	if _, err = read(ctx, "lead", plan.PlanID); err == nil {
		t.Fatal("stale handle after owner edit")
	}
	page, err := h.svc.ListPreparedWork(ctx, b.Room, b.MemberID, "lead", "")
	if err != nil || len(page.Plans) != 1 {
		t.Fatal("active plan")
	}
	held, err := h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", page.Plans[0].PlanID, true)
	if err != nil {
		t.Fatal(err)
	}
	before := h.member(b.Room, b.MemberID)
	got, err := read(ctx, "lead", held.PlanID)
	if err != nil || !reflect.DeepEqual(got.Brief, b) || got.PlanID != held.PlanID || !got.Held || !got.OwnerHeld ||
		got.Revision != input.Revision || got.CurrentGoal != 1 || got.GoalVersion != 1 {
		t.Fatalf("saved brief: %+v %v", got, err)
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("changed chat cursors")
	}
	access := domain.Scope(ctx)
	h.grant(access.ID, "Planner", "lead", b.Room, b.SourceRoom)
	if _, err = read(ctx, "lead", held.PlanID); err == nil {
		t.Fatal("expired grant returned a brief")
	}
	fresh, err := h.svc.ResolveAccess(owner, access.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = read(domain.WithAccess(owner, fresh), "lead", held.PlanID); err == nil {
		t.Fatal("missing destination grant returned a brief")
	}
}

func TestPlanInputsRequireCurrentChecklistAccess(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	saved, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	access := domain.Scope(ctx)
	h.grant(access.ID, "Planner", "lead", b.Room, b.TodoRoom)
	if _, err = h.svc.PreparedInputs(ctx, b.Room, b.MemberID, "lead", saved.PlanID); err == nil {
		t.Fatal("old access continued to read plan inputs after losing the source")
	}
	fresh, err := h.svc.ResolveAccess(context.Background(), access.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.PreparedInputs(domain.WithAccess(context.Background(), fresh), b.Room, b.MemberID, "lead", saved.PlanID); err == nil {
		t.Fatal("current access read a plan without its source")
	}
	if _, err = h.svc.PreparedBrief(domain.WithAccess(context.Background(), fresh), b.Room, b.MemberID, "lead", saved.PlanID); err == nil {
		t.Fatal("missing source grant returned a brief")
	}
}

func TestPreparedInputsPinLocalTaskIDs(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	action := func(change map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(change)
		v, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, raw)
		if err != nil {
			t.Fatal(err)
		}
		return v.Receipt.ID
	}
	create := func(dept, title string) string {
		return action(map[string]any{"op": "create", "department": dept, "title": title, "acceptance": "Check all pages", "writes": []string{}})
	}
	one, two := create(b.Department, "Cover"), create(b.Department, "Contents")
	other := action(map[string]any{"op": "department", "member": b.MemberID, "title": "Design", "capacity": 1})
	foreign := create(other, "Artwork")
	prepare := func(ids ...string) (domain.Continuation, error) {
		b.DependsOn = ids
		return h.svc.PrepareWork(ctx, b, "lead")
	}
	for _, ids := range [][]string{{""}, {one, one}, {foreign}, {"T9999"}, make([]string, 13)} {
		if _, err := prepare(ids...); err == nil {
			t.Fatalf("accepted invalid inputs %q", ids)
		}
	}
	original := []string{two, one}
	saved, err := prepare(original...)
	if err != nil || original[0] != two {
		t.Fatalf("prepare mutated inputs: %v", err)
	}
	if replay, err := prepare(one, two); err != nil || replay.PlanID != saved.PlanID {
		t.Fatalf("reordered inputs changed the plan: %v", err)
	}
	if _, err = prepare(two); err == nil {
		t.Fatal("silently dropped the first input")
	}
	plans, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(plans) != 1 || !slices.Equal(plans[0].DependsOn, []string{one, two}) {
		t.Fatal("unexpected stored dependencies")
	}
	read := func(who context.Context, session, id string) (domain.PlanInputs, error) {
		return h.svc.PreparedInputs(who, b.Room, b.MemberID, session, id)
	}
	for _, invalid := range []struct {
		ctx         context.Context
		session, id string
	}{
		{context.Background(), "lead", saved.PlanID}, {ctx, "stale", saved.PlanID}, {ctx, "lead", "wrong"}, {ctx, "lead", ""},
	} {
		if _, err := read(invalid.ctx, invalid.session, invalid.id); err == nil {
			t.Fatal("unscoped or stale read")
		}
	}
	before := h.member(b.Room, b.MemberID)
	view, err := read(ctx, "lead", saved.PlanID)
	if err != nil || view.Room != b.Room || view.Department != b.Department || view.PlanID != saved.PlanID ||
		len(view.Inputs) != 2 || view.Inputs[0].ID != one || view.Inputs[1].ID != two || view.Inputs[0].State != "queued" ||
		view.Inputs[0].Status != "pending" || view.Inputs[1].Status != "pending" {
		t.Fatalf("pinned inputs: %+v %v", view, err)
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("reading prerequisites advanced chat")
	}
	if next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true); err != nil || next.Action != "dispatch_existing" || next.Task != one {
		t.Fatalf("existing queue lost priority: %+v %v", next, err)
	}
	paused, err := h.svc.SetPlanHold(ctx, b.Room, b.MemberID, "lead", saved.PlanID, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read(ctx, "lead", saved.PlanID); err == nil {
		t.Fatal("old plan still readable after hold")
	}
	action(map[string]any{"op": "cancel", "id": two, "version": 1, "note": "Unused"})
	retired, err := read(ctx, "lead", paused.PlanID)
	if err != nil || retired.Revision <= view.Revision || len(retired.Inputs) != 2 || retired.Inputs[0].Status != "pending" ||
		retired.Inputs[1].Status != "retired" || retired.Inputs[1].State != "cancelled" || retired.Inputs[1].Replacement != nil {
		t.Fatalf("retired prerequisite lost behind the first wait: %+v %v", retired, err)
	}
	rows, err := h.svc.UpcomingWork(ctx, b.Room)
	if err != nil || len(rows) != 1 || rows[0].Reason != "plan_held" || !slices.Equal(rows[0].RetiredInputIDs, []string{two}) {
		t.Fatalf("expected only the cancelled input: %+v %v", rows, err)
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", paused.PlanID); err != nil {
		t.Fatal(err)
	}
	if _, err = prepare(one, two); err == nil {
		t.Fatal("accepted retired prerequisite after pending one")
	}
	if items, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(items) != 0 {
		t.Fatal("invalid plan wrote to Todo")
	}
}

func TestPreparedWorkRequirementsBindOnlyTheAuthorizedBrief(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	prepare := func(r *domain.WorkRequirements) (domain.Continuation, error) {
		b.Requirements = r
		return h.svc.PrepareWork(ctx, b, "lead")
	}
	for _, invalid := range []domain.WorkRequirements{
		{}, {TaskType: "testing"}, {TaskType: "unknown", Difficulty: "standard"},
		{TaskType: "testing", Difficulty: "Routine"},
	} {
		if _, err := prepare(&invalid); err == nil {
			t.Fatalf("accepted invalid profile %+v", invalid)
		}
	}
	old, err := prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	plans, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(plans) != 1 {
		t.Fatalf("expected one untyped plan: %v", err)
	}
	base := plans[0]
	base.PlanID = ""
	raw, err := json.Marshal(base)
	if err != nil || strings.Contains(string(raw), "requirements") || old.PlanID != "plan_"+domain.KeyHash(string(raw))[:32] {
		t.Fatal("omitting task requirements changed the default plan")
	}
	p := &domain.WorkRequirements{TaskType: "research", Difficulty: "complex"}
	if _, err := prepare(p); err == nil {
		t.Fatal("changed requirements silently replaced an existing plan")
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", old.PlanID); err != nil {
		t.Fatal(err)
	}
	current, err := prepare(p)
	if err != nil || current.PlanID == old.PlanID {
		t.Fatalf("profile did not identify a new authorization: %v", err)
	}
	if again, err := prepare(p); err != nil || again.PlanID != current.PlanID {
		t.Fatalf("replay did not reuse the plan: %v", err)
	}
	changed := *p
	changed.Difficulty = "routine"
	if _, err := prepare(&changed); err == nil {
		t.Fatal("different difficulty silently replaced existing requirements")
	}
	plans, err = h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(plans) != 1 || plans[0].Requirements == nil || *plans[0].Requirements != *p {
		t.Fatalf("unexpected saved profile: %v", err)
	}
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
	if routed, err := h.svc.InspectWork(ctx, domain.WorkBrief{Room: b.Room, MemberID: b.MemberID, SourceRoom: b.SourceRoom, Item: b.Item}, "lead"); err != nil || routed.Action != "idle" || len(routed.Candidates) > 0 {
		t.Fatalf("routed source suggested again: %+v %v", routed, err)
	}
	if next, err = advance(true); err != nil || next.Action == "assigned" {
		t.Fatalf("replayed: %+v %v", next, err)
	}
}

func TestPreparedWorkMatchesPendingReplacement(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	peerCtx, peer := h.grant("", "Peer", "worker", b.Room)
	if _, err := h.svc.JoinRoom(peerCtx, domain.JoinRoomInput{Room: b.Room, AgentName: "Peer", MCPSessionID: "peer"}); err != nil {
		t.Fatal(err)
	}
	act := func(who context.Context, session, op string, fields map[string]any) string {
		t.Helper()
		fields["op"] = op
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		view, err := h.svc.CompanyAction(who, b.Room, domain.Scope(who).Seats[b.Room], session, false, data)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		return view.Receipt.ID
	}
	partner := peer.Seats[b.Room]
	act(ctx, "lead", "staff", map[string]any{"department": b.Department, "member": partner})
	task := act(ctx, "lead", "create", map[string]any{"department": b.Department, "worker": partner, "title": "Index", "acceptance": "Check pages", "writes": []string{"index"}})
	act(peerCtx, "peer", "start", map[string]any{"id": task, "version": 1})
	act(ctx, "lead", "revise", map[string]any{"id": task, "version": 2, "department": b.Department, "worker": partner, "title": "Verify  the proof", "acceptance": "No missing\npages.", "writes": []string{"Print/B", "Print/A"}})
	b.Writes = []string{"print/a", "PRINT/b"}
	p, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	for _, advance := range []bool{false, true} {
		next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", advance)
		if err != nil || next.Action != "held" || next.Reason != "matching_task" || next.Task != task || next.PlanID != p.PlanID {
			t.Fatalf("replacement not held: %+v %v", next, err)
		}
	}
	preview, err := h.svc.UpcomingWork(ctx, b.Room)
	if err != nil || len(preview) != 1 || preview[0].Reason != "matching_task" || preview[0].Task != task {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if _, err = h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", p.PlanID); err != nil {
		t.Fatal(err)
	}
	b.Writes = []string{"proof.txt"}
	if _, err = h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	if other, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", false); err != nil || other.Action != "advance" {
		t.Fatalf("unrelated scope blocked: %+v %v", other, err)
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
	for _, write := range []bool{false, true, true} {
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", write)
		if err != nil || step.Action != "held" || step.Reason != "worker_missing_execute" || step.PlanID == "" ||
			len(step.Candidates) != 1 || step.Candidates[0].Item != list[1].ID || !step.Candidates[0].NeedsScope {
			t.Fatalf("missing independent planning option: %+v %v", step, err)
		}
	}
	if tasks, err := h.svc.Tasks(ctx, ""); err != nil || len(tasks) != 0 {
		t.Fatalf("unplanned work dispatched: %+v %v", tasks, err)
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

func TestHeldPlanCandidatesRespectHoldsAndMembership(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	a := domain.Scope(ctx)
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	changes := []domain.RoadmapChange{{Op: "update", ID: b.Item, Details: new("The proof changed")}}
	for _, title := range []string{"A", "B", "C", "D", "E", "F"} {
		changes = append(changes, domain.RoadmapChange{Op: "add", Title: &title})
	}
	if _, err = h.svc.UpdateRoadmap(ctx, b.SourceRoom, changes); err != nil {
		t.Fatal(err)
	}
	check := func(reason string, n int) {
		t.Helper()
		next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		if err != nil || next.Action != "held" || next.Reason != reason || len(next.Candidates) != n {
			t.Fatalf("wrong planning options: %+v %v", next, err)
		}
		if reason != "channel_held" && next.PlanID != plan.PlanID {
			t.Fatalf("lost held brief: %+v", next)
		}
		for _, c := range next.Candidates {
			if c.Room != b.SourceRoom || c.Item == b.Item || !c.NeedsScope {
				t.Fatalf("invalid candidate: %+v", c)
			}
		}
	}
	check("source_changed", 4)
	if _, err = h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	check("checklist_held", 0)
	if rows, err := h.st.PlanCandidates(ctx, b.SourceRoom, "", ""); err != nil || len(rows) != 0 {
		t.Fatalf("paused checklist returned planning options: %+v %v", rows, err)
	}
	if _, err = h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	check("source_changed", 4)
	if _, err = h.svc.UpdateRoom(owner, b.Room, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	check("channel_held", 0)
	if _, err = h.svc.UpdateRoom(owner, b.Room, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	h.grant(a.ID, "Planner", "lead", b.Room, b.TodoRoom)
	if step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true); err == nil || len(step.Candidates) > 0 {
		t.Fatal("stale planner still received candidates")
	}
}

func TestHeldPlanCandidatesBoundedAcrossChecklists(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	lead := domain.Scope(ctx)
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, name := range []string{"layout", "printing", "deliverycheck"} {
		ch, err := h.svc.EnsureChannel(owner, domain.EnsureChannelInput{Channel: domain.Channel{ChannelType: "roadmap"},
			Key: name, Title: name, Members: []string{b.MemberID}})
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, ch.Room.Slug)
		var changes []domain.RoadmapChange
		for _, title := range []string{"A", "B", "C", "D", "E"} {
			changes = append(changes, domain.RoadmapChange{Op: "add", Title: &title})
		}
		if _, err = h.svc.UpdateRoadmap(owner, ch.Room.Slug, changes); err != nil {
			t.Fatal(err)
		}
	}
	fresh, err := h.svc.ResolveAccess(owner, lead.Digest)
	if err != nil {
		t.Fatal(err)
	}
	ctx = domain.WithAccess(owner, fresh)
	step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
	if err != nil || step.Action != "held" || step.Reason != "checklist_held" || len(step.Candidates) != 8 {
		t.Fatalf("wrong limit across checklists: %+v %v", step, err)
	}
	slices.Sort(sources)
	check := func(options []domain.PlanCandidate, allowed []string) {
		t.Helper()
		if len(options) != 8 {
			t.Fatalf("wrong number of options: %+v", options)
		}
		for i, c := range options {
			if c.Room != allowed[i%len(allowed)] || c.Title != []string{"A", "B", "C", "D"}[i/len(allowed)] || !c.NeedsScope {
				t.Fatalf("unexpected option %d: %+v", i, c)
			}
		}
	}
	check(step.Candidates, sources)
	h.grant(lead.ID, "Planner", "lead", b.Room, b.SourceRoom, b.TodoRoom, sources[1], sources[2])
	if stale, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", false); err == nil || len(stale.Candidates) > 0 {
		t.Fatal("former checklist access returned options")
	}
	fresh, err = h.svc.ResolveAccess(owner, lead.Digest)
	if err != nil {
		t.Fatal(err)
	}
	step, err = h.svc.ContinueWork(domain.WithAccess(owner, fresh), b.Room, b.MemberID, "lead", false)
	if err != nil || step.Action != "held" || step.Reason != "checklist_held" {
		t.Fatalf("lost hold after checklist removal: %+v %v", step, err)
	}
	check(step.Candidates, sources[1:])
}

func TestPlanningOptionsShareSlotsAcrossAvailableLists(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	lead := domain.Scope(ctx)
	sources := []string{b.SourceRoom}
	for _, name := range []string{"aa", "bb", "cc", "dd", "ee", "ff", "gg", "hh", "ii"} {
		ch, err := h.svc.EnsureChannel(owner, domain.EnsureChannelInput{Channel: domain.Channel{ChannelType: "roadmap"},
			Key: name, Title: name, Members: []string{b.MemberID}})
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, ch.Room.Slug)
		if _, err := h.svc.UpdateRoadmap(owner, ch.Room.Slug, []domain.RoadmapChange{
			{Op: "add", Title: new("First")}, {Op: "add", Title: new("Second")},
		}); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(sources)
	read := func(want []string) {
		t.Helper()
		fresh, err := h.svc.ResolveAccess(owner, lead.Digest)
		if err != nil {
			t.Fatal(err)
		}
		step, err := h.svc.ContinueWork(domain.WithAccess(owner, fresh), b.Room, b.MemberID, "lead", false)
		if err != nil || step.Action != "plan" {
			t.Fatalf("missing options: %+v %v", step, err)
		}
		var got []string
		for _, item := range step.Candidates {
			got = append(got, item.Room)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	read(sources[:8])
	var remaining, second []string
	for _, slug := range sources {
		if slug == b.SourceRoom {
			remaining = append(remaining, slug)
		} else if len(second) < 2 {
			remaining = append(remaining, slug)
			second = append(second, slug)
		} else if _, err := h.svc.UpdateRoom(owner, slug, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
			t.Fatal(err)
		}
	}
	read(append(remaining, second...))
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
	rows, err := h.st.PlanCandidates(ctx, b.SourceRoom, "", "")
	if err != nil || len(rows) != 1 || rows[0].Title != "Plain request" {
		t.Fatalf("duplicate draft: %+v %v", rows, err)
	}
}

func TestListPreparedWorkPagesOnlyCurrentPlannerBriefs(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	changes := make([]domain.RoadmapChange, 20)
	for i := range changes {
		changes[i] = domain.RoadmapChange{Op: "add", Title: new("Another source")}
	}
	items, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, changes)
	if err != nil || len(items) != 21 {
		t.Fatalf("sources: %v (%d)", err, len(items))
	}
	var ids []string
	for _, item := range items {
		b.Item = item.ID
		b.ExpectedUpdatedAt = item.UpdatedAt.Format(time.RFC3339Nano)
		out, err := h.svc.PrepareWork(ctx, b, "lead")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, out.PlanID)
	}
	before := h.member(b.Room, b.MemberID)
	list := func(after string) domain.PlanPage {
		t.Helper()
		page, err := h.svc.ListPreparedWork(ctx, b.Room, b.MemberID, "lead", after)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := list("")
	if first.NextAfter != ids[19] || len(first.Plans) != 20 || first.Room != b.Room {
		t.Fatal("missing page boundary")
	}
	second := list(first.NextAfter)
	if len(second.Plans) != 1 || second.NextAfter != "" {
		t.Fatal("unexpected last page")
	}
	all := append(slices.Clone(first.Plans), second.Plans...)
	for i, r := range all {
		if r.PlanID != ids[i] || r.Item != items[i].ID || r.Title != b.Title || r.Reason != "ready" || r.SourceRoom != b.SourceRoom || r.TodoRoom != b.TodoRoom {
			t.Fatalf("wrong plan at %d: %+v", i, r)
		}
	}
	raw, _ := json.Marshal(all)
	for _, hidden := range []string{b.Details, b.Acceptance, b.Writes[0], "session_id", "conversation_ref", "constraints", "requirements"} {
		if strings.Contains(string(raw), hidden) {
			t.Fatalf("plan summary included %q", hidden)
		}
	}
	after := h.member(b.Room, b.MemberID)
	if after.LastReadSeq != before.LastReadSeq || after.LastDeliveredSeq != before.LastDeliveredSeq {
		t.Fatal("plan listing moved chat cursors")
	}
	if _, err := h.svc.ListPreparedWork(owner, b.Room, b.MemberID, "lead", ""); err == nil {
		t.Fatal("owner read a private planner page")
	}
	if _, err := h.svc.ListPreparedWork(ctx, b.Room, b.MemberID, "other", ""); err == nil {
		t.Fatal("stale session read the plans")
	}
	if _, err := h.svc.WithdrawWork(ctx, b.Room, b.MemberID, "lead", first.NextAfter); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ListPreparedWork(ctx, b.Room, b.MemberID, "lead", first.NextAfter); err == nil {
		t.Fatal("stale cursor restarted pagination")
	}
	if refreshed := list(""); len(refreshed.Plans) != 20 || refreshed.NextAfter != "" || refreshed.Plans[19].PlanID != ids[20] {
		t.Fatal("withdrawal affected the wrong plan")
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
	preview := func(viewer context.Context) []domain.UpcomingWork {
		t.Helper()
		graph, err := h.svc.WorkTopology(viewer, "home")
		if err != nil {
			t.Fatal(err)
		}
		var entries []domain.UpcomingWork
		for _, project := range graph.Rooms {
			if len(project.Tasks) > 0 || project.Room != b.Room && len(project.Upcoming) > 0 {
				t.Fatalf("misplaced brief: %+v", project)
			}
			if project.Room == b.Room {
				entries = project.Upcoming
			}
		}
		return entries
	}
	check := func(viewer context.Context, reason string) {
		t.Helper()
		rows, err := h.svc.UpcomingWork(viewer, b.Room)
		if err != nil || len(rows) != 1 || rows[0].Reason != reason || rows[0].Title != b.Title {
			t.Fatalf("preview: %+v %v", rows, err)
		}
		if entries := preview(viewer); len(entries) != 1 || !reflect.DeepEqual(entries[0], rows[0]) {
			t.Fatalf("topology differs from Work: %+v %+v", entries, rows)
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
	if _, err := h.svc.UpdateRoom(owner, b.Room, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	check(ctx, "channel_held")
	if _, err := h.svc.UpdateRoom(owner, b.Room, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	if stale, err := h.st.VisibleWorkPlans(ctx, b.Room, -1); err != nil || len(stale) != 0 {
		t.Fatalf("preview returned against the wrong board revision: %+v %v", stale, err)
	}
	other, _ := h.grant("", "Unrelated lead", "lead", b.Room, b.SourceRoom, b.TodoRoom)
	if entries, err := h.svc.UpcomingWork(other, b.Room); err != nil || len(entries) > 0 {
		t.Fatalf("unrelated manager: %+v %v", entries, err)
	}
	worker, _ := h.grant("", "Observer", "worker", b.Room)
	if _, err = h.svc.UpcomingWork(worker, b.Room); err == nil {
		t.Fatal("worker got a preview")
	}
	if len(preview(worker)) != 0 || len(preview(other)) != 0 {
		t.Fatal("topology disclosed a private plan")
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
	if _, err = h.svc.ListPreparedWork(ctx, b.Room, b.MemberID, "lead", ""); err == nil {
		t.Fatal("old invitation still listed plan IDs")
	}
	if _, err = h.svc.WorkTopology(ctx, "home"); err == nil {
		t.Fatal("old invitation still reads topology")
	}
	fresh, err := h.svc.ResolveAccess(owner, lead.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := h.svc.UpcomingWork(domain.WithAccess(owner, fresh), b.Room); err != nil || len(entries) > 0 {
		t.Fatal("hidden source disclosed")
	}
	if len(preview(domain.WithAccess(owner, fresh))) != 0 {
		t.Fatal("topology disclosed a plan after source access loss")
	}
	if page, err := h.svc.ListPreparedWork(domain.WithAccess(owner, fresh), b.Room, b.MemberID, "lead", ""); err != nil || len(page.Plans) != 0 {
		t.Fatalf("plan page after losing source: %+v %v", page, err)
	}
	check(owner, "planner_access")
}

func TestInspectWorkRespectsChecklistScope(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	lead := domain.Scope(ctx)
	lookup := domain.WorkBrief{Room: b.Room, MemberID: b.MemberID, SourceRoom: b.SourceRoom, Item: b.Item, ExpectedUpdatedAt: b.ExpectedUpdatedAt}
	check := func(q domain.WorkBrief, available bool) {
		t.Helper()
		step, err := h.svc.InspectWork(ctx, q, "lead")
		if err != nil {
			t.Fatal(err)
		}
		if available {
			if step.Action != "plan" || len(step.Candidates) != 1 || step.Candidates[0].Item != b.Item {
				t.Fatalf("missing requested draft: %+v", step)
			}
		} else if step.Action != "idle" || step.Reason != "no_eligible_source" || len(step.Candidates) > 0 {
			t.Fatalf("unexpected fallback: %+v", step)
		}
	}
	check(lookup, true)
	if _, err := h.svc.InspectWork(ctx, lookup, "other"); err == nil {
		t.Fatal("different session inspected candidates")
	}
	for _, slug := range []string{b.Room, b.TodoRoom, "not-a-checklist"} {
		q := lookup
		q.SourceRoom = slug
		check(q, false)
	}
	if _, err := h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	check(lookup, false)
	if _, err := h.svc.UpdateRoom(owner, b.SourceRoom, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	check(lookup, true)
	h.grant(lead.ID, "Planner", "lead", b.Room, b.TodoRoom)
	if stale, err := h.svc.InspectWork(ctx, lookup, "lead"); err == nil || len(stale.Candidates) > 0 {
		t.Fatal("stale membership inspected source")
	}
	fresh, err := h.svc.ResolveAccess(owner, lead.Digest)
	if err != nil {
		t.Fatal(err)
	}
	ctx = domain.WithAccess(owner, fresh)
	check(lookup, false)
}

func TestUnstaffedQueueOptionsKeepTheTaskAndChatPosition(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	change, _ := json.Marshal(map[string]any{"op": "create", "title": "Unstaffed work", "department": b.Department, "acceptance": "Check", "writes": []string{}})
	job, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, change)
	if err != nil {
		t.Fatal(err)
	}
	access := domain.Scope(ctx)
	roles := []string{domain.WorkPlan, domain.WorkDispatch}
	if _, err = h.svc.SaveGroup(owner, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Managers"}, Work: &roles, AccessIDs: []string{access.ID}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.SetStatus(owner, b.Room, b.Worker, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", false); err == nil {
		t.Fatal("stale grant read candidates")
	}
	fresh, err := h.svc.ResolveAccess(owner, access.Digest)
	if err != nil {
		t.Fatal(err)
	}
	ctx = domain.WithAccess(owner, fresh)
	before := h.member(b.Room, b.MemberID)
	for _, advance := range []bool{false, true, true} {
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", advance)
		if err != nil || !step.NeedsStaff || step.Action != "dispatch_existing" || step.Task != job.Receipt.ID || step.Version != job.Receipt.Version ||
			len(step.Candidates) != 1 || step.Candidates[0].Item != b.Item || !step.Candidates[0].NeedsScope {
			t.Fatalf("lost queue or options: %+v %v", step, err)
		}
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("inspecting options moved chat")
	}
	if _, err = h.svc.UpdateRoom(owner, b.Room, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	if step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true); err != nil || len(step.Candidates) != 0 || step.Reason != "channel_held" {
		t.Fatalf("paused queue returned options: %+v %v", step, err)
	}
	if items, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(items) > 0 {
		t.Fatal("planning created a Todo")
	}
}

func TestContinuationRespectsExistingBoardWorkBeforeRefill(t *testing.T) {
	for _, state := range []string{"queued", "assigned"} {
		t.Run(state, func(t *testing.T) {
			h, ctx, b := workPlanFixture(t)
			if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
				t.Fatal(err)
			}
			job := map[string]any{"op": "create", "department": b.Department, "title": "Existing task", "acceptance": "Proof", "writes": []string{}}
			action := "dispatch_existing"
			if state == "assigned" {
				job["worker"] = b.MemberID
				action = "current"
			}
			body, _ := json.Marshal(job)
			current, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, body)
			if err != nil {
				t.Fatal(err)
			}
			filtered, err := h.svc.InspectWork(ctx, domain.WorkBrief{Room: b.Room, MemberID: b.MemberID, SourceRoom: b.SourceRoom}, "lead")
			if err != nil || filtered.Action != action || filtered.Task != current.Receipt.ID || len(filtered.Candidates) > 0 {
				t.Fatalf("checklist filter hid work: %+v %v", filtered, err)
			}
			for _, write := range []bool{false, true} {
				step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", write)
				if err != nil || step.NeedsStaff || step.Action != action || step.Task != current.Receipt.ID {
					t.Fatalf("existing work bypassed: %+v %v", step, err)
				}
			}
			if items, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(items) != 0 {
				t.Fatalf("unexpected refill: %+v %v", items, err)
			}
		})
	}
}

func TestContinuationSkipsLegacyUndeliverableText(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	b.Acceptance = strings.Repeat("\U0001f4c4", 251)
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err == nil {
		t.Fatal("new plan accepted text that the controller cannot dispatch")
	}
	old := domain.PreparedWork{WorkBrief: b, GoalVersion: 1}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	old.PlanID = "plan_" + domain.KeyHash(string(raw))[:32]
	if _, err = h.st.PrepareWork(ctx, old, "lead"); err != nil {
		t.Fatal(err)
	}
	check := func(reason string) {
		t.Helper()
		next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
		if err != nil || next.PlanID != old.PlanID || next.Reason != reason {
			t.Fatalf("unexpected result: %+v %v", next, err)
		}
		rows, err := h.svc.UpcomingWork(ctx, b.Room)
		if err != nil || len(rows) != 1 || rows[0].Reason != reason {
			t.Fatalf("preview: %+v %v", rows, err)
		}
	}
	check("brief_text_invalid")
	list, err := h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "add", Title: new("Prior entry")}})
	if err != nil {
		t.Fatal(err)
	}
	check("todo_pending")
	if _, err = h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "update", ID: list[0].ID, Status: new(domain.RoadmapDone)}}); err != nil {
		t.Fatal(err)
	}
	check("brief_text_invalid")
	items, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{{Op: "add", Title: new("Index")}})
	if err != nil {
		t.Fatal(err)
	}
	b.Item = items[1].ID
	b.ExpectedUpdatedAt = items[1].UpdatedAt.Format(time.RFC3339Nano)
	b.Title = "Independent pages"
	b.Acceptance = strings.Repeat("\U0001f4c4", 250)
	valid, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	for _, advance := range []bool{false, true} {
		next, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", advance)
		if err != nil || next.PlanID != valid.PlanID || (advance && next.Action != "assigned") {
			t.Fatalf("independent plan did not progress: %+v %v", next, err)
		}
	}
	remaining, err := h.st.WorkPlans(ctx, b.Room)
	if err != nil || len(remaining) != 1 || remaining[0].PlanID != old.PlanID || remaining[0].Acceptance != old.Acceptance {
		t.Fatal("legacy plan was consumed or rewritten")
	}
}

func TestPreparedTodoCapacityKeepsPendingRowsFirst(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	planned, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	add := func(n int, status string) []domain.RoadmapItem {
		t.Helper()
		var items []domain.RoadmapItem
		for n > 0 {
			changes := make([]domain.RoadmapChange, min(n, 100))
			for i := range changes {
				changes[i] = domain.RoadmapChange{Op: "add", Title: new("Proof"), Status: &status}
			}
			items, err = h.svc.UpdateRoadmap(ctx, b.TodoRoom, changes)
			if err != nil {
				t.Fatal(err)
			}
			n -= len(changes)
		}
		return items
	}
	check := func(reason, action, id string) {
		t.Helper()
		preview, err := h.svc.UpcomingWork(ctx, b.Room)
		if err != nil || len(preview) != 1 || preview[0].Reason != reason {
			t.Fatalf("preview: %+v %v", preview, err)
		}
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", false)
		if err != nil || step.PlanID != planned.PlanID || step.Reason != reason || step.Action != action || step.Todo != id {
			t.Fatalf("continuation: %+v %v", step, err)
		}
	}
	add(domain.MaxRoadmapItems-1, domain.RoadmapDone)
	check("ready", "advance", "")
	items := add(1, domain.RoadmapPending)
	last := items[len(items)-1]
	check("todo_pending", "dispatch_existing", last.ID)
	if _, err = h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "update", ID: last.ID, Status: new(domain.RoadmapDone)}}); err != nil {
		t.Fatal(err)
	}
	check("todo_full", "held", "")
}

func TestContinuationChecksIndependentTodoLists(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	lead := domain.Scope(ctx)
	other, err := h.svc.EnsureChannel(owner, domain.EnsureChannelInput{
		Channel: domain.Channel{ChannelType: "roadmap"}, Key: "second", Title: "Second", Members: []string{lead.Seats["general"]},
	})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := h.svc.ResolveAccess(owner, lead.Digest)
	if err != nil {
		t.Fatal(err)
	}
	ctx = domain.WithAccess(owner, fresh)
	add := func(slug, title string) domain.RoadmapItem {
		t.Helper()
		items, err := h.svc.UpdateRoadmap(ctx, slug, []domain.RoadmapChange{{Op: "add", Title: &title}})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.Title == title {
				return item
			}
		}
		t.Fatalf("missing %s", title)
		return domain.RoadmapItem{}
	}
	pending := add(b.TodoRoom, "Already scheduled")
	prepare := func(title, destination string) string {
		t.Helper()
		item := add(b.SourceRoom, title)
		brief := b
		brief.Title, brief.Item, brief.TodoRoom = title, item.ID, destination
		brief.ExpectedUpdatedAt = item.UpdatedAt.Format(time.RFC3339Nano)
		plan, err := h.svc.PrepareWork(ctx, brief, "lead")
		if err != nil {
			t.Fatal(err)
		}
		return plan.PlanID
	}
	first := prepare("Next print proof", b.TodoRoom)
	prepare("Another print proof", b.TodoRoom)
	ready := prepare("Tablet proof", other.Room.Slug)
	advance := func(write bool) domain.Continuation {
		t.Helper()
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", write)
		if err != nil {
			t.Fatal(err)
		}
		return step
	}
	queue, err := h.svc.UpcomingWork(ctx, b.Room)
	if err != nil || len(queue) != 3 || queue[0].Reason != "todo_pending" || queue[1].Reason != "todo_pending" || queue[2].Reason != "ready" {
		t.Fatalf("queue: %+v %v", queue, err)
	}
	if step := advance(false); step.Action != "advance" || step.PlanID != ready {
		t.Fatalf("wrong preview: %+v", step)
	}
	if items, err := h.svc.Roadmap(ctx, other.Room.Slug); err != nil || len(items) != 0 {
		t.Fatalf("preview changed Todo: %+v %v", items, err)
	}
	type result struct {
		step domain.Continuation
		err  error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true)
			results <- result{step, err}
		}()
	}
	assigned := 0
	for range 2 {
		out := <-results
		if out.err != nil {
			t.Fatal(out.err)
		}
		if out.step.Action == "assigned" {
			assigned++
			if out.step.PlanID != ready {
				t.Fatalf("wrong plan: %+v", out.step)
			}
		}
	}
	if assigned != 1 {
		t.Fatalf("independent assignments: %d", assigned)
	}
	if step := advance(true); step.Action != "dispatch_existing" || step.Todo != pending.ID || step.PlanID != first {
		t.Fatalf("existing Todo lost priority: %+v", step)
	}
	if items, err := h.svc.Roadmap(ctx, b.TodoRoom); err != nil || len(items) != 1 || items[0].ID != pending.ID || len(items[0].Tasks) != 0 {
		t.Fatalf("original list changed: %+v %v", items, err)
	}
	if items, err := h.svc.Roadmap(ctx, other.Room.Slug); err != nil || len(items) != 1 || len(items[0].Tasks) != 1 || items[0].Title != "Tablet proof" {
		t.Fatalf("wrong new tasks: %+v %v", items, err)
	}
}

func TestContinuationKeepsPreparedWorkAfterSortingItsSource(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	items, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{
		{Op: "add", Title: new("Proof two")}, {Op: "add", Title: new("Held"), Phase: new("Later")},
	})
	if err != nil {
		t.Fatal(err)
	}
	move := domain.RoadmapChange{Op: "move", ID: b.Item, Phase: new(""), BeforeID: new(""), ExpectedUpdatedAt: &b.ExpectedUpdatedAt,
		ExpectedOrder: []string{b.Item, items[1].ID, items[2].ID}}
	sorted, err := h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{move})
	if err != nil || sorted[1].ID != b.Item {
		t.Fatalf("move: %+v %v", sorted, err)
	}
	check := func(reason string) {
		t.Helper()
		queue, err := h.svc.UpcomingWork(ctx, b.Room)
		if err != nil || len(queue) != 1 || queue[0].Reason != reason {
			t.Fatalf("preview: %+v %v", queue, err)
		}
		result, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", false)
		if err != nil || result.Reason != reason {
			t.Fatalf("continuation: %+v %v", result, err)
		}
	}
	check("ready")
	if _, err = h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{move}); err == nil {
		t.Fatal("old order was reused")
	}
	move.Phase = new("Later")
	move.ExpectedOrder = []string{items[1].ID, b.Item, items[2].ID}
	if _, err = h.svc.UpdateRoadmap(ctx, b.SourceRoom, []domain.RoadmapChange{move}); err != nil {
		t.Fatal(err)
	}
	check("source_changed")
}

func TestIndependentTodoPrecedesUnstaffedQueueOnlyWithCurrentAccess(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	act := func(fields map[string]any) string {
		t.Helper()
		data, _ := json.Marshal(fields)
		result, err := h.svc.CompanyAction(ctx, b.Room, b.MemberID, "lead", false, data)
		if err != nil {
			t.Fatal(err)
		}
		return result.Receipt.ID
	}
	empty := act(map[string]any{"op": "department", "member": b.MemberID, "title": "Copy", "capacity": 1})
	queue := act(map[string]any{"op": "create", "department": empty, "title": "Write notes", "acceptance": "Review", "writes": []string{"notes"}})
	plan, err := h.svc.PrepareWork(ctx, b, "lead")
	if err != nil {
		t.Fatal(err)
	}
	list, err := h.svc.UpdateRoadmap(ctx, b.TodoRoom, []domain.RoadmapChange{{Op: "add", Title: new("Current Todo")}})
	if err != nil {
		t.Fatal(err)
	}
	a := domain.Scope(ctx)
	roles := []string{domain.WorkPlan, domain.WorkDispatch}
	if _, err = h.svc.SaveGroup(owner, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Managers"}, Work: &roles, AccessIDs: []string{a.ID}}, false); err != nil {
		t.Fatal(err)
	}
	rejoin := func() context.Context {
		t.Helper()
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		return domain.WithAccess(owner, fresh)
	}
	ctx = rejoin()
	before := h.member(b.Room, b.MemberID)
	for _, advance := range []bool{false, true, true} {
		step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", advance)
		if err != nil || step.Todo != list[0].ID || step.PlanID != plan.PlanID || step.NeedsStaff || step.Task != "" || len(step.Candidates) > 0 {
			t.Fatalf("lost pending Todo: %+v %v", step, err)
		}
	}
	after := h.member(b.Room, b.MemberID)
	if before.LastReadSeq != after.LastReadSeq || before.LastDeliveredSeq != after.LastDeliveredSeq {
		t.Fatal("Todo lookup moved chat")
	}
	h.grant(a.ID, "Planner", "lead", b.Room, b.SourceRoom)
	if _, err = h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true); err == nil {
		t.Fatal("stale access")
	}
	step, err := h.svc.ContinueWork(rejoin(), b.Room, b.MemberID, "lead", true)
	if err != nil || step.Task != queue || !step.NeedsStaff || step.Todo != "" || step.PlanID != "" {
		t.Fatalf("queue exposed inaccessible Todo: %+v %v", step, err)
	}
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
	lookup := domain.WorkBrief{Room: b.Room, MemberID: b.MemberID, SourceRoom: b.TodoRoom, Item: todo[0].ID}
	if filtered, err := h.svc.InspectWork(ctx, lookup, "lead"); err != nil || filtered.Todo != todo[0].ID || filtered.Action != "dispatch_existing" || len(filtered.Candidates) > 0 {
		t.Fatalf("filtered inspection hid pending Todo: %+v %v", filtered, err)
	}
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
