package hub_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestCapacityOnlyRosterFollowsVisibleRequests(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	sub, child := h.grant("", "Planner", "lead", b.Room)
	id := child.Seats[b.Room]
	if _, err := h.svc.JoinRoom(sub, domain.JoinRoomInput{Room: b.Room, AgentName: "Planner", MCPSessionID: "child"}); err != nil {
		t.Fatal(err)
	}
	act := func(c context.Context, member, session string, op map[string]any) string {
		t.Helper()
		data, _ := json.Marshal(op)
		v, err := h.svc.CompanyAction(c, b.Room, member, session, false, data)
		if err != nil {
			t.Fatal(err)
		}
		return v.Receipt.ID
	}
	dept := act(ctx, b.MemberID, "lead", map[string]any{"op": "department", "member": id, "parent": b.Department, "title": "Copy", "capacity": 1})
	act(sub, id, "child", map[string]any{"op": "request_capacity", "department": dept, "capacity": 2, "version": 0, "note": "New project"})
	for _, viewer := range []context.Context{ctx, context.Background()} {
		page, err := h.svc.DesktopTasks(viewer, "home")
		if err != nil {
			t.Fatal(err)
		}
		rows, _ := page["decisions"].([]domain.PendingDecision)
		names, _ := page["seat_names"].(map[string]map[string]string)
		if len(rows) != 1 || rows[0].AuthorSeat != id || names[b.Room][id] != "Planner" || names[b.Room][b.MemberID] != "Planner" {
			t.Fatalf("requester not matched to their seat: %+v", rows)
		}
		plain, err := h.svc.TaskList(viewer, "home", true)
		if err != nil {
			t.Fatal(err)
		}
		normal, _ := plain["decisions"].([]domain.PendingDecision)
		if len(normal) != 1 || normal[0].AuthorSeat != "" || plain["seat_names"] != nil {
			t.Fatal("ordinary task read included desktop identity data")
		}
	}
	view, err := h.svc.DesktopTasks(sub, "home")
	if err != nil || view["seat_names"] != nil {
		t.Fatalf("employee received an unrelated roster: %v", err)
	}
}

func TestDesktopTaskNamesFollowCurrentChannelAccess(t *testing.T) {
	h, ctx, b := workPlanFixture(t)
	owner := context.Background()
	if _, err := h.svc.PrepareWork(ctx, b, "lead"); err != nil {
		t.Fatal(err)
	}
	if step, err := h.svc.ContinueWork(ctx, b.Room, b.MemberID, "lead", true); err != nil || step.Action != "assigned" {
		t.Fatalf("prepare assignment: %+v %v", step, err)
	}
	viewer, guest := h.grant("", "Worker", "worker", b.Room, "general")
	_, spare := h.grant("", "Unassigned", "worker", b.Room)
	other, _ := h.grant("", "Other", "lead", "general")
	read := func(ctx context.Context, server string) map[string]map[string]string {
		t.Helper()
		body, err := h.svc.DesktopTasks(ctx, server)
		if err != nil {
			t.Fatal(err)
		}
		rosters, _ := body["seat_names"].(map[string]map[string]string)
		return rosters
	}
	list := read(viewer, "home")
	if len(list) != 1 || list[b.Room][guest.Seats[b.Room]] != "Worker" || list[b.Room][b.Worker] != "Worker" ||
		list[b.Room][spare.Seats[b.Room]] != "Unassigned" || list[b.Room][b.MemberID] != "Planner" {
		t.Fatalf("wrong visible names: %v", list)
	}
	if len(read(other, "home")) != 0 || len(read(owner, "another")) != 0 {
		t.Fatal("unrelated project in roster")
	}
	for _, decisions := range []bool{false, true} {
		body, err := h.svc.TaskList(viewer, "home", decisions)
		if err != nil || body["seat_names"] != nil {
			t.Fatalf("ordinary task list gained roster: %v", err)
		}
	}
	h.grant(spare.ID, "Unassigned", "worker", "general")
	if _, ok := read(viewer, "home")[b.Room][spare.Seats[b.Room]]; ok {
		t.Fatal("removed seat in roster")
	}
	h.grant(guest.ID, "Worker", "worker", "general")
	if body, err := h.svc.DesktopTasks(viewer, "home"); err == nil || body != nil {
		t.Fatal("stale access returned roster")
	}
}

func TestRoadmapItemsBecomeClaimableTasksAndFollowThem(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	_, lead := h.grant("", "Lead", "lead", "general", "delivery")
	_, worker := h.grant("", "Coder", "worker", "delivery")
	_, outsider := h.grant("", "Planner", "lead", "general")
	roadmap, err := h.svc.EnsureChannel(owner, domain.EnsureChannelInput{
		Channel: domain.Channel{ChannelType: "roadmap"}, Key: "roadmap", Title: "Roadmap",
		Members: []string{lead.Seats["general"], outsider.Seats["general"]},
	})
	if err != nil {
		t.Fatal(err)
	}
	slug := roadmap.Room.Slug
	refresh := func(a *domain.Access) context.Context {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(owner, fresh)
	}
	leadCtx, workerCtx, outsiderCtx := refresh(lead), refresh(worker), refresh(outsider)
	for _, j := range []struct {
		ctx                 context.Context
		name, room, session string
	}{{leadCtx, "Lead", "delivery", "s-lead"}, {workerCtx, "Coder", "delivery", "s-coder"}} {
		if _, err := h.svc.JoinRoom(j.ctx, domain.JoinRoomInput{Room: j.room, AgentName: j.name, MCPSessionID: j.session}); err != nil {
			t.Fatal(err)
		}
	}
	act := func(ctx context.Context, seat, session string, isOwner bool, change map[string]any) domain.CompanyView {
		t.Helper()
		body, _ := json.Marshal(change)
		view, err := h.svc.CompanyAction(ctx, "delivery", seat, session, isOwner, body)
		if err != nil {
			t.Fatalf("%v: %v", change["op"], err)
		}
		return view
	}
	leadSeat, coderSeat := lead.Seats["delivery"], worker.Seats["delivery"]
	act(owner, "", "", true, map[string]any{"op": "open", "title": "Product", "member": leadSeat})
	act(owner, "", "", true, map[string]any{"op": "department", "title": "Build", "member": leadSeat, "capacity": 2})
	act(owner, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": coderSeat})

	items, err := h.svc.UpdateRoadmap(owner, slug, []domain.RoadmapChange{
		{Op: "add", Title: new("Unread badges")}, {Op: "add", Title: new("Archive done items")},
	})
	if err != nil {
		t.Fatal(err)
	}
	badges, archive := items[0].ID, items[1].ID
	convert := domain.RoadmapTaskInput{Room: "delivery", Department: "D2", Acceptance: "Badges render"}
	made, err := h.svc.RoadmapToTask(leadCtx, slug, badges, convert)
	if err != nil {
		t.Fatal(err)
	}
	if len(made.Item.Tasks) != 1 || made.Item.Tasks[0].State != "queued" || made.Item.Status != domain.RoadmapPending {
		t.Fatalf("the item does not show its queued task: %+v", made.Item)
	}
	invalidPolicy := convert
	invalidPolicy.ReviewPolicy = &domain.ReviewPolicy{Mode: "cross_review", Required: 1, PassRatio: 100, Reviewers: []string{}}
	if _, err := h.svc.RoadmapToTask(leadCtx, slug, badges, invalidPolicy); err == nil {
		t.Fatal("explicit empty reviewer list changed to automatic review")
	}
	changed := convert
	changed.ReviewPolicy = &domain.ReviewPolicy{Mode: "human_only", Required: 1, PassRatio: 100}
	if _, err := h.svc.RoadmapToTask(leadCtx, slug, badges, changed); err == nil {
		t.Fatal("replaying a conversion with a different review policy must fail")
	}
	again, err := h.svc.RoadmapToTask(leadCtx, slug, badges, convert)
	if err != nil || again.ID != made.ID {
		t.Fatalf("repeating the request made another task: %+v %v", again, err)
	}
	if _, err := h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{{Op: "update", ID: badges, Status: new("done")}}); err == nil {
		t.Fatal("an item with tasks was checked off by hand")
	}

	// The worker sees the task as claimable but not the roadmap it came from; a lead who may
	// see the roadmap but not the Work channel sees no task on the item.
	tasks, err := h.svc.Tasks(workerCtx, "")
	if err != nil || len(tasks) != 1 || !tasks[0].CanClaim || tasks[0].Roadmap != nil || tasks[0].DepartmentName != "Build" {
		t.Fatalf("worker task list: %+v %v", tasks, err)
	}
	if tasks, err := h.svc.Tasks(leadCtx, ""); err != nil || tasks[0].Roadmap == nil || tasks[0].Roadmap.Item != badges {
		t.Fatalf("lead task list: %+v %v", tasks, err)
	}
	if seen, err := h.svc.Roadmap(outsiderCtx, slug); err != nil || len(seen[0].Tasks) != 0 {
		t.Fatalf("a task leaked to a viewer of the roadmap only: %+v %v", seen, err)
	}

	view := act(workerCtx, coderSeat, "s-coder", false, map[string]any{"op": "claim", "id": made.ID, "version": tasks[0].Version})
	status := func() domain.RoadmapItem {
		t.Helper()
		got, err := h.svc.Roadmap(owner, slug)
		if err != nil {
			t.Fatal(err)
		}
		return got[0]
	}
	if it := status(); it.Status != domain.RoadmapInProgress || it.Tasks[0].State != "assigned" {
		t.Fatalf("claiming did not move the item: %+v", it)
	}
	beforeStart := status().UpdatedAt
	view = act(workerCtx, coderSeat, "s-coder", false, map[string]any{"op": "start", "id": made.ID, "version": taskVersion(t, view, made.ID)})
	if it := status(); !it.UpdatedAt.After(beforeStart) || it.Status != domain.RoadmapInProgress || it.Tasks[0].State != "working" {
		t.Fatalf("task activity did not refresh the in-progress item: %+v", it)
	}
	view = act(workerCtx, coderSeat, "s-coder", false, map[string]any{"op": "submit", "id": made.ID, "version": taskVersion(t, view, made.ID), "result": "commit abc", "evidence": "screenshot"})
	act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "accept", "id": made.ID, "version": taskVersion(t, view, made.ID), "evidence": "checked", "note": "good"})
	if it := status(); it.Status != domain.RoadmapDone {
		t.Fatalf("accepting the only task did not complete the item: %+v", it)
	}
	if _, err := h.svc.RoadmapToTask(leadCtx, slug, badges, convert); err == nil {
		t.Fatal("a done item made a new task")
	}

	if it := status(); it.CompletedAt == nil || it.ArchivedAt == nil || len(it.Completions) != 1 || it.Completions[0].CompletedBy != "Work" {
		t.Fatalf("accepted item was not archived: %+v", it)
	}
	if _, err = h.svc.UpdateRoadmap(owner, slug, []domain.RoadmapChange{{Op: "reopen", ID: badges}}); err != nil {
		t.Fatal(err)
	}
	reopened, err := h.svc.RoadmapToTask(leadCtx, slug, badges, convert)
	if err != nil || reopened.ID == made.ID {
		t.Fatalf("rework reused previous round: %v %v", reopened.ID, err)
	}
	if it := status(); it.Status != "pending" || len(it.Tasks) != 2 || it.Tasks[0].Round != 0 || it.Tasks[1].Round != 1 || it.ID != badges || it.ReworkCount != 1 || len(it.Completions) != 1 {
		t.Fatalf("rework inherited a closed task: %+v", it)
	}
	if _, err = h.svc.UpdateRoadmap(owner, slug, []domain.RoadmapChange{{Op: "update", ID: " " + badges + " ", Status: new("done")}}); err == nil {
		t.Fatal("padded ID bypassed linked status")
	}
	next := convert
	next.Title = "Check theme support"
	sibling, err := h.svc.RoadmapToTask(leadCtx, slug, badges, next)
	if err != nil || sibling.ID == reopened.ID {
		t.Fatal("second linked task missing", err)
	}
	runToReview := func(id string) {
		t.Helper()
		view, err := h.svc.CompanyBoard(owner, "delivery")
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"claim", "start", "submit"} {
			view = act(workerCtx, coderSeat, "s-coder", false, map[string]any{"op": op, "id": id, "version": taskVersion(t, view, id), "result": "artifact", "evidence": "verified"})
		}
		act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "accept", "id": id, "version": taskVersion(t, view, id), "evidence": "independent verification", "note": "pass"})
	}
	runToReview(reopened.ID)
	if it := status(); it.Status != "in_progress" || it.ArchivedAt != nil {
		t.Fatalf("archived before all reviews: %+v", it)
	}
	if retried, err := h.svc.RoadmapToTask(leadCtx, slug, badges, convert); err != nil || retried.ID != reopened.ID {
		t.Fatalf("retry duplicated accepted task: %s %v", retried.ID, err)
	}
	runToReview(sibling.ID)
	if it := status(); it.Status != "done" || len(it.Completions) != 2 || it.ReworkCount != 1 || len(it.Tasks) != 3 {
		t.Fatalf("incorrect second archive: %+v", it)
	}

	// A revised task hands its link to the replacement.
	second, err := h.svc.RoadmapToTask(leadCtx, slug, archive, domain.RoadmapTaskInput{Room: "delivery", Department: "D2", Acceptance: "Archive works"})
	if err != nil {
		t.Fatal(err)
	}
	board, err := h.svc.CompanyBoard(owner, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	act(leadCtx, leadSeat, "s-lead", false, map[string]any{
		"op": "revise", "id": second.ID, "version": taskVersion(t, board, second.ID), "department": "D2",
		"title": "Archive and restore items", "acceptance": "Archive works", "writes": []string{},
	})
	got, err := h.svc.Roadmap(owner, slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[1].Tasks) != 2 || got[1].Tasks[1].Title != "Archive and restore items" || got[1].Status != domain.RoadmapPending {
		t.Fatalf("the replacement task lost the item: %+v", got[1])
	}
	replaceID := got[1].Tasks[1].ID
	cancel := func(id string) {
		t.Helper()
		v, err := h.svc.CompanyBoard(owner, "delivery")
		if err != nil {
			t.Fatal(err)
		}
		act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "cancel", "id": id, "version": taskVersion(t, v, id)})
	}
	manual := func(allowed bool) {
		t.Helper()
		items, err := h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{{Op: "update", ID: archive, Status: new("in_progress")}})
		if (err == nil) != allowed || allowed && items[1].Status != "in_progress" {
			t.Fatalf("manual status allowed=%v: %v", allowed, err)
		}
	}
	manual(false)
	cancel(replaceID)
	manual(true)
	if _, err := h.svc.UpdateRoadmap(owner, slug, []domain.RoadmapChange{{Op: "remove", ID: archive}}); err == nil {
		t.Fatal("removal discarded cancelled task history")
	}
	retry := domain.RoadmapTaskInput{Room: "delivery", Department: "D2", Acceptance: "Archive works"}
	if original, err := h.svc.RoadmapToTask(leadCtx, slug, archive, retry); err == nil || original.ID != "" {
		t.Fatal("a delayed retry silently returned or recreated cancelled work")
	}
	retry.AfterCancel = made.ID
	if _, err := h.svc.RoadmapToTask(leadCtx, slug, archive, retry); err == nil {
		t.Fatal("accepted a task outside this item as the cancellation")
	}
	retry.AfterCancel = second.ID
	fresh, err := h.svc.RoadmapToTask(leadCtx, slug, archive, retry)
	if err != nil || fresh.ID == second.ID || len(fresh.Item.Tasks) != 3 || fresh.Item.Tasks[2].State != "queued" {
		t.Fatalf("new card after cancellation: %+v %v", fresh.Item, err)
	}
	manual(false)
	same, err := h.svc.RoadmapToTask(leadCtx, slug, archive, retry)
	if err != nil || same.ID != fresh.ID || len(same.Item.Tasks) != 3 {
		t.Fatal("replacement retry was not idempotent", err)
	}
	cancel(fresh.ID)
	if _, err = h.svc.RoadmapToTask(leadCtx, slug, archive, retry); err == nil {
		t.Fatal("stale retry restored a later cancellation")
	}
	retry.AfterCancel = fresh.ID
	retry.ReviewPolicy = changed.ReviewPolicy
	renewed, err := h.svc.RoadmapToTask(leadCtx, slug, archive, retry)
	if err != nil || renewed.ID == fresh.ID || len(renewed.Item.Tasks) != 4 {
		t.Fatal("second replacement failed", err)
	}
	var result struct {
		Jobs []struct {
			ID     string               `json:"id"`
			Policy *domain.ReviewPolicy `json:"review_policy"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(renewed.Company.Board, &result); err != nil {
		t.Fatal(err)
	}
	last := result.Jobs[len(result.Jobs)-1]
	if last.ID != renewed.ID || last.Policy == nil || last.Policy.Mode != "human_only" {
		t.Fatal("the conversion lost its review policy")
	}
}

func taskVersion(t *testing.T, view domain.CompanyView, id string) int {
	t.Helper()
	var b struct {
		Jobs []struct {
			ID      string
			Version int
		}
	}
	if err := json.Unmarshal(view.Board, &b); err != nil {
		t.Fatal(err)
	}
	for _, j := range b.Jobs {
		if j.ID == id {
			return j.Version
		}
	}
	t.Fatalf("no task %s", id)
	return 0
}
