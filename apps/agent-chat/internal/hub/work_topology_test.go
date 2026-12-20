package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
	_ "modernc.org/sqlite"
)

func TestWorkTopologyUsesOnlyVisibleSeatsAndTasks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "room.db")
	st, err := store.OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewService(st)
	defer s.CloseWakeWorkers()
	invite := func(name, role string, channels ...string) *domain.Access {
		t.Helper()
		key, err := s.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: name, Role: role, Channels: channels}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	lead := invite("Taylor", "lead", "general", "delivery", "leads", "updates")
	worker := invite("Riley", "worker", "general", "delivery")
	other := invite("Riley", "worker", "review")
	limited := invite("Morgan", "worker", "general")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, slug := range []string{"general", "delivery", "leads"} {
		board := fmt.Sprintf(`{"director":"%s","departments":[{"id":"D1","lead":"%s","name":"Testing","parent":"","staff":["%s"]},{"id":"D2","name":"Quality","parent":"D1"}],
        "jobs":[{"id":"T0","state":"accepted","title":"Archived item"},{"id":"T1","state":"accepted","result":"private-result","department":"D1","title":"Prerequisite"},
        {"id":"T2","state":"assigned","title":"%s proof","worker":"%s","department":"D1","depends_on":["T1"],"writes":["private-file"],"acceptance":"private-detail"},
        {"id":"T3","state":"queued","department":"D2","from":"T1","title":"Handoff","writes":["private-file"]},
        {"id":"T4","state":"queued","department":"D1","title":"Follow up","depends_on":["T2"]}]}`,
			lead.Seats[slug], lead.Seats[slug], worker.Seats[slug], slug, worker.Seats[slug])
		if _, err = db.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board) VALUES(?,1,?)`, slug, board); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.WorkTopology(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(owner.People) != 4 || len(owner.Rooms) != 4 {
		t.Fatalf("unexpected owner counts: %d %d", len(owner.People), len(owner.Rooms))
	}
	full, err := s.WorkTopology(domain.WithAccess(ctx, lead), "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(full.People) != 3 || len(full.Rooms) != 3 {
		t.Fatalf("unexpected lead counts: %d %d", len(full.People), len(full.Rooms))
	}
	for _, p := range full.People {
		for _, seat := range p.Seats {
			if seat.Delivery == nil || seat.WorkRoles == nil {
				t.Fatal("lead missing authorized delivery positions or roles")
			}
		}
		if p.Name == "Riley" && (len(p.Seats) != 2 || !p.Seats[0].CanExecute) {
			t.Fatalf("wrong invitation grouping: %+v", p)
		}
	}
	for _, r := range full.Rooms {
		if len(r.Departments) != 2 || r.Departments[1].Parent != "D1" || len(r.Tasks) != 4 || r.Tasks[0].ID != "T1" || r.Tasks[1].Wait == nil ||
			r.Tasks[2].BlockedBy != "T2" || r.Tasks[2].From != "T1" || strings.Join(r.Tasks[3].WaitingFor, ",") != "T2" {
			t.Fatalf("wrong graph: %+v", r)
		}
	}
	scope := domain.WithAccess(ctx, limited)
	narrow, err := s.WorkTopology(scope, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(narrow.Rooms) != 1 || len(narrow.People) != 3 {
		t.Fatal("unexpected scoped topology")
	}
	own := 0
	for _, p := range narrow.People {
		for _, seat := range p.Seats {
			if seat.MemberID == limited.Seats[seat.Room] {
				if seat.Delivery == nil || seat.WorkRoles == nil || strings.Join(*seat.WorkRoles, ",") != "execute,review" {
					t.Fatal("own delivery position or roles missing")
				}
				own++
			} else if seat.Delivery != nil || seat.WorkRoles != nil {
				t.Fatal("another employee's receipts or roles were exposed")
			}
		}
	}
	if own != 1 {
		t.Fatal("missing own seat")
	}
	raw, err := json.Marshal(narrow)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"private-", "Archived item", `"room":"delivery"`, "leads proof", other.Seats["review"], lead.ID, "conversation_ref", "workspace", `"wait":`} {
		if strings.Contains(string(raw), key) {
			t.Fatalf("out-of-scope data: %q", key)
		}
	}
	if _, err = s.WorkTopology(scope, "other"); err == nil {
		t.Fatal("server mismatch allowed")
	}
	if _, err = s.SaveAccess(ctx, limited.ID, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.WorkTopology(scope, "home"); err == nil {
		t.Fatal("revoked access returned a snapshot")
	}
}

func TestWorkTopologyChecksTheSpecificAssignmentBeforeReportingReuse(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[
		{"id":"T1","version":4,"department":"D","state":"cancelled","worker":"A","binding":"private-value",
		"superseded_by":"T2","change_request":{"revision":9,"version":2},"stop_receipt":{"revision":11,"evidence":"private-evidence"}},
		{"id":"T2","version":1,"department":"D","state":"assigned","worker":"A","reuse":true,"binding":"private-value",
		"supersedes":{"id":"T1","revision":9,"version":2}},
		{"id":"T3","state":"stopping","worker":"A","replacement":{"worker":"B"}},
		{"id":"T4","state":"working","dispute":"C1"}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	view := func(a *domain.Access) []domain.TopologyTask {
		return projectTopology(domain.Room{Slug: "dev"}, &tb, nil, a).Tasks
	}
	tasks := view(nil)
	if len(tasks) != 3 || !tasks[0].CanRevise || !tasks[1].ChangePending || tasks[1].Replacement != "B" ||
		tasks[1].CanRevise || tasks[2].CanRevise || view(&domain.Access{Role: "lead"})[0].CanRevise {
		t.Fatal("wrong task or revision action")
	}
	if p := tasks[0].Prior; p == nil || p.ID != "T1" || p.Version != 2 || p.StopRevision != 11 || !p.SameConversation {
		t.Fatalf("missing revision link: %+v", p)
	}
	if raw, err := json.Marshal(tasks); err != nil || strings.Contains(string(raw), "private-") {
		t.Fatal("private values in topology")
	}
	old, next := &tb.Jobs[0], &tb.Jobs[1]
	next.Binding = "other"
	if view(nil)[0].Prior.SameConversation {
		t.Fatal("reuse of an unrelated earlier conversation")
	}
	next.Binding = old.Binding
	next.Worker = "B"
	if view(nil)[0].Prior.SameConversation {
		t.Fatal("different employee")
	}
	next.Worker = old.Worker
	old.StopReceipt.Revision = 8
	if view(nil)[0].Prior != nil {
		t.Fatal("stop predates request")
	}
	old.StopReceipt = nil
	if view(nil)[0].Prior != nil {
		t.Fatal("missing stop")
	}
	old.Version--
	if p := view(nil)[0].Prior; p == nil || p.StopRevision != 0 {
		t.Fatal("immediate change mistaken for a verified stop")
	}
	next.Department = "wrong"
	if view(nil)[0].Prior != nil {
		t.Fatal("wrong department")
	}
	next.Department = old.Department
	old.ChangeRequest.Version++
	if view(nil)[0].Prior != nil {
		t.Fatal("mismatched version")
	}
	old.ChangeRequest.Version--
	old.SupersededBy = "T3"
	if view(nil)[0].Prior != nil {
		t.Fatal("one-way link")
	}
}

func TestWorkTopologyChecksCurrentCapacityAndSupervisor(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"director":"boss","departments":[
		{"id":"B","parent":"A","lead":"requester","capacity":2,
		"capacity_request":{"requested_by":"requester","supervisor":"parent","current":2,"requested":4}},
		{"id":"A","lead":"parent","capacity":1}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	requested := func(member string, work ...string) int {
		a := &domain.Access{Role: "lead", Seats: map[string]string{"dev": member}, Work: work}
		return projectTopology(domain.Room{Slug: "dev"}, &tb, nil, a).Departments[0].Requested
	}
	if requested("requester") != 4 || requested("parent") != 4 || requested("parent", domain.WorkExecute) != 0 || requested("boss") != 0 {
		t.Fatal("pending count escaped the two current dispatchers")
	}
	tb.Departments[1].Lead = "other"
	if requested("parent") != 0 || requested("other") != 0 || requested("requester") != 0 {
		t.Fatal("stale supervisor")
	}
	tb.Departments[1].Lead = "parent"
	*tb.Departments[0].Capacity = 3
	if requested("parent") != 0 {
		t.Fatal("stale seat count")
	}
}

func TestWorkTopologyDistinguishesRetiredInputAndConfirmedReplacement(t *testing.T) {
	var tb taskBoard
	err := json.Unmarshal([]byte(`{"jobs":[
      {"id":"T1","state":"cancelled","department":"D1","superseded_by":"T2"},
      {"id":"T2","state":"cancelled","department":"D1","supersedes":{"id":"T1"},"superseded_by":"T3"},
      {"id":"T3","state":"accepted","department":"D1","supersedes":{"id":"T2"},"result":"published"},
      {"id":"T4","state":"stopping","department":"D1","replacement":{"worker":"future"}},
      {"id":"T5","state":"queued","department":"D1","title":"Downstream","depends_on":["T1","T4","T90"]},
      {"id":"T6","state":"queued","department":"D1","title":"Sibling","depends_on":["T1"]}]
    }`), &tb)
	if err != nil {
		t.Fatal(err)
	}
	view := func() domain.TopologyRoom { return projectTopology(domain.Room{Slug: "team"}, &tb, nil, nil) }
	result := view()
	if len(result.Tasks) != 5 || result.Tasks[1].ID != "T3" || result.Tasks[3].ID != "T5" {
		t.Fatalf("unexpected projection: %+v", result.Tasks)
	}
	refs := result.Tasks[3].Retired
	if len(refs) != 3 || refs[0].Replacement != "T3" || refs[1].Reason != "stopping" || refs[1].Replacement != "" || refs[2].Reason != "missing" {
		t.Fatalf("wrong causes: %+v", refs)
	}
	if result.Tasks[3].DependsOn[0] != "T1" || result.Tasks[3].WaitingFor[0] != "T1" || tb.Jobs[4].DependsOn[0] != "T1" {
		t.Fatal("dependency silently redirected")
	}
	tb.Jobs[2].State = "stopping"
	stopped := view()
	if len(stopped.Tasks) != 5 || len(stopped.Tasks[3].Retired) != 3 {
		t.Fatalf("missing stop reference: %+v", stopped)
	}
	prior := stopped.Tasks[3].Retired
	if prior[0].ID != "T1" || prior[0].Reason != "stopping" || prior[0].StoppingTask != "T3" || prior[0].Replacement != "" ||
		prior[1].StoppingTask != "T4" || stopped.Tasks[0].State != "cancelled" || stopped.Tasks[1].State != "stopping" {
		t.Fatalf("incorrect stop target: %+v", prior)
	}
	tb.Jobs[2].State = "accepted"
	tb.Jobs[2].Department = "D2"
	if got := view(); got.Tasks[2].Retired[0].Replacement != "" {
		t.Fatal("cross-team candidate")
	}
	tb.Jobs[2].Department = "D1"
	tb.Jobs[2].Supersedes.ID = "other"
	if got := view(); got.Tasks[2].Retired[0].Replacement != "" {
		t.Fatal("unconfirmed candidate")
	}
	tb.Jobs[1].SupersededBy = "T1"
	tb.Jobs[0].Supersedes = tb.Jobs[2].Supersedes
	tb.Jobs[0].Supersedes.ID = "T2"
	if got := view(); got.Tasks[2].Retired[0].Replacement != "" {
		t.Fatal("cyclic candidate")
	}
}

func TestWorkTopologyOmitsPrivateWaitDiagnostics(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[{"id":"T3","state":"working","worker":"W"}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	w := &domain.TaskWait{Reason: "wake_failed", Detail: "session path", On: "W", Next: "Check the client", Notice: "delivered", NoticeSeq: 17}
	r := projectTopology(domain.Room{Paused: true}, &tb, map[string]*domain.TaskWait{"T3": w}, nil)
	if !r.Held || r.Tasks[0].Wait.Detail != "" || r.Tasks[0].Wait.Next != w.Next || w.Detail == "" || r.Tasks[0].Wait.NoticeSeq != 17 {
		t.Fatal("unsafe or lossy wait projection")
	}
}
