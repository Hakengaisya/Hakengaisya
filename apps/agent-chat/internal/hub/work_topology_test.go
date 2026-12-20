package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
	_ "modernc.org/sqlite"
)

func TestWorkTopologyWakeEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "delivery.db")
	open := func() *store.Store {
		st, err := store.OpenWorkspace(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st
	}
	st := open()
	done := make(chan error, 1)
	var calls atomic.Int32
	s := NewService(st, WithWakeTimings(time.Hour, 0), WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
		calls.Add(1)
		return 1, func() error { return <-done }, nil
	}))
	defer s.CloseWakeWorkers()
	invite := func(name, role string) *domain.Access {
		key, err := s.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: name, Role: role, Channels: []string{"general"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	target := invite("Morgan", "worker")
	lead := invite("Avery", "lead")
	other := invite("Observer", "worker")
	actor := domain.WithAccess(ctx, target)
	joined, err := s.JoinRoom(actor, domain.JoinRoomInput{Room: "general", AgentName: "Morgan", ClientType: "codex", MCPSessionID: "fixture", ConversationRef: "hidden-session", AutoWake: true})
	if err != nil {
		t.Fatal(err)
	}
	id := joined.Member.MemberID
	m, err := s.SetStatus(actor, "general", id, domain.StatusIdle)
	if err != nil {
		t.Fatal(err)
	}
	post := func() *domain.Message {
		r, err := s.PostHumanMessage(ctx, "general", "Owner", "@Morgan private-message", domain.KindChat, nil, nil, "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return r.Message
	}
	check := func(svc *Service, a *domain.Access, seq int64, want string) {
		t.Helper()
		viewer := ctx
		if a != nil {
			viewer = domain.WithAccess(ctx, a)
		}
		view, err := svc.WorkTopology(viewer, "home")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(view)
		for _, secret := range []string{"private-message", "private-error", "hidden-session", "hidden-attempt", "wake_id", "attempt_id"} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("private data in topology: %s", secret)
			}
		}
		for _, p := range view.People {
			for _, seat := range p.Seats {
				if seat.MemberID != id {
					continue
				}
				if a == other {
					if seat.Delivery != nil {
						t.Fatal("another employee saw receipt")
					}
					return
				}
				if seat.Delivery == nil {
					t.Fatal("missing own delivery")
				}
				got := seat.Delivery.Wake
				if want == "" && got == nil {
					return
				}
				if got == nil || got.State != want || got.Seq != seq || got.VisibleSeq != seq || (got.RecordedAt == "") != (want == "unattempted") {
					t.Fatalf("expected %s #%d, got %+v", want, seq, got)
				}
				return
			}
		}
		t.Fatal("target seat missing")
	}
	msg := post()
	for _, viewer := range []*domain.Access{nil, target, lead, other} {
		check(s, viewer, msg.Seq, "unattempted")
	}
	if calls.Load() != 0 {
		t.Fatal("reading triggered a launch")
	}
	if _, err = s.launchMemberResume(ctx, joined.Room, m, msg, "fixture", false); err != nil {
		t.Fatal(err)
	}
	check(s, target, msg.Seq, "running")
	done <- errors.New("private-error")
	waitForAttempt(t, st, msg.Seq, store.WakeAttemptFailed)
	waitWakeCondition(t, func() bool {
		s.wakeMu.Lock()
		defer s.wakeMu.Unlock()
		return s.wakeNotes[id].State == wakeFailed
	})
	check(s, lead, msg.Seq, "failed")
	msg = post()
	if _, err = s.launchMemberResume(ctx, joined.Room, m, msg, "fixture", false); err != nil {
		t.Fatal(err)
	}
	done <- nil
	waitForAttempt(t, st, msg.Seq, store.WakeAttemptFinished)
	waitWakeCondition(t, func() bool {
		s.wakeMu.Lock()
		defer s.wakeMu.Unlock()
		return s.wakeNotes[id].State == wakeFinished
	})
	check(s, nil, msg.Seq, "finished")
	if _, err = st.MarkRead(ctx, "general", id, msg.Seq); err != nil {
		t.Fatal(err)
	}
	check(s, nil, 0, "")
	msg = post()
	if ok, err := st.BeginWakeAttempt(ctx, m, msg.Seq, "hidden-attempt", "", false); err != nil || !ok {
		t.Fatalf("interrupt: %v %v", ok, err)
	}
	s.CloseWakeWorkers()
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := open()
	later := NewService(reopened, WithWakeTimings(time.Hour, 0))
	defer later.CloseWakeWorkers()
	check(later, nil, msg.Seq, "interrupted")
	after, err := reopened.GetMember(ctx, "general", id)
	if err != nil || after.LastReadSeq >= msg.Seq || calls.Load() != 2 {
		t.Fatal("reading changed the receipt")
	}
}

func TestWorkTopologyLinksHiddenAnswerToVisibleQuestion(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, filepath.Join(t.TempDir(), "question.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewService(st, WithWakeTimings(time.Hour, 0), WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
		t.Error("unexpected resume")
		return 0, nil, errors.New("no launch")
	}))
	defer s.CloseWakeWorkers()
	joined, err := s.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Author", ClientType: "codex", ConversationRef: "local-qa", AutoWake: true})
	if err != nil {
		t.Fatal(err)
	}
	id := joined.Member.MemberID
	q, err := s.AskUser(ctx, domain.AskUserInput{Room: "general", MemberID: id, Kind: domain.QuestionKindOpen, Title: "Proof", Questions: []domain.QuestionItemInput{{Prompt: "Private prompt"}}})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := s.AnswerQuestion(ctx, domain.AnswerQuestionInput{QuestionID: q.Question.ID, AuthorName: "Owner", Answers: []domain.QuestionItemAnswer{{QuestionID: q.Question.Items[0].ID, CustomText: "Private answer"}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.WorkTopology(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(view.People) != 1 || len(view.People[0].Seats) != 1 {
		t.Fatal("unexpected roster")
	}
	wake := view.People[0].Seats[0].Delivery.Wake
	if wake == nil || wake.Seq != answer.ReplyMessage.Seq || wake.VisibleSeq != q.Question.MessageSeq || wake.Seq == wake.VisibleSeq {
		t.Fatalf("wrong source: %+v", wake)
	}
	if raw, _ := json.Marshal(view); strings.Contains(string(raw), "Private ") {
		t.Fatal("question or answer leaked")
	}
}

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

func TestWorkTopologyQueueAssignmentChecksDepartmentAndHolds(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"director":"boss","departments":[
	  {"id":"A","lead":"publisher"},{"id":"B","parent":"A","lead":"editor","staff":["writer"]}],
	  "jobs":[{"id":"T1","department":"B","title":"Proof","state":"queued"},
	    {"id":"T2","department":"B","title":"Proof","state":"queued"},
	    {"id":"T3","department":"B","title":"Print","state":"queued","depends_on":["T1"]},
	    {"id":"T4","department":"B","title":"Cover","state":"queued","writes":["cover"]},
	    {"id":"T5","department":"B","state":"working","worker":"writer","writes":["cover/print"]},
	    {"id":"T6","department":"B","title":"Proposal","state":"queued","dispute":"battle"},
	    {"id":"T7","department":"A","title":"Original","state":"accepted","result":"print"},
	    {"id":"T8","department":"B","title":"Handoff","state":"queued","from":"T7"}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	room := domain.Room{Slug: "dev"}
	check := func(a *domain.Access, want string) {
		t.Helper()
		got := ""
		for _, job := range projectTopology(room, &tb, nil, a).Tasks {
			if job.CanAssign {
				got += job.ID
			}
		}
		if got != want {
			t.Fatalf("assignable = %q, want %q", got, want)
		}
	}
	check(nil, "T1T8")
	a := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "editor"}, Writable: map[string]bool{"dev": true}}
	check(a, "T1T8")
	for _, actor := range []string{"publisher", "boss", "writer"} {
		a.Seats["dev"] = actor
		check(a, "")
	}
	a.Seats["dev"] = "editor"
	a.Writable["dev"] = false
	check(a, "")
	a.Writable["dev"] = true
	a.Work = []string{domain.WorkReview}
	check(a, "")
	room.Paused = true
	check(nil, "")
	room.Paused = false
	room.MaxAutoTurns, room.AutoTurnsUsed = 5, 5
	check(nil, "")
}

func TestWorkTopologyFollowUpsRequireTheCurrentDirectSupervisor(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"director":"boss","departments":[
		{"id":"B","parent":"A","lead":"editor","staff":["writer"]},
		{"id":"A","lead":"publisher"}],
		"jobs":[{"id":"T1","department":"B","worker":"writer","state":"working"},
			{"id":"T2","department":"B","worker":"editor","state":"assigned"},
			{"id":"T3","department":"A","worker":"publisher","state":"working","dispute":"proposal"},
			{"id":"T4","department":"B","worker":"writer","state":"stopping"}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	check := func(a *domain.Access, want string) {
		t.Helper()
		got := ""
		for _, task := range projectTopology(domain.Room{Slug: "dev"}, &tb, nil, a).Tasks {
			if task.FollowUp != nil {
				got += task.ID
			}
		}
		if got != want {
			t.Fatalf("follow-up tasks = %q, want %q", got, want)
		}
	}
	check(nil, "T1T2")
	a := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "boss"}, Writable: map[string]bool{"dev": true}}
	check(a, "")
	a.Seats["dev"] = "publisher"
	check(a, "T2")
	a.Seats["dev"] = "writer"
	check(a, "")
	a.Seats["dev"] = "editor"
	check(a, "T1")
	a.Writable["dev"] = false
	check(a, "")
	a.Writable["dev"] = true
	a.Work = []string{domain.WorkReview}
	check(a, "")
	tb.Departments[0].Lead = "new-lead"
	a.Work = []string{domain.WorkDispatch}
	check(a, "")
	a.Seats["dev"] = "new-lead"
	check(a, "T1")
}

func TestWorkTopologyReleaseRetainsOpenAssignmentsAndReviews(t *testing.T) {
	team := domain.TopologyDepartment{ID: "D1", Lead: "editor", Staff: []string{"writer", "artist", "worker", "proof", "next", "free", "ex", "editor", "director"}}
	jobs := []domain.TopologyTask{
		{Worker: "writer", State: "assigned"}, {Worker: "artist", State: "working"},
		{Worker: "worker", State: "stopping", Replacement: "next"}, {Worker: "proof", State: "review"},
		{Worker: "free", State: "cancelled"}, {Worker: "ex", State: "accepted"},
	}
	check := func(viewer *domain.Access, held bool, revision int64, want bool) {
		t.Helper()
		graph := domain.TopologyRoom{Room: "dev", Director: "director", Departments: []domain.TopologyDepartment{team}, Tasks: jobs, Held: held}
		topologyReleases(graph, viewer, revision)
		got := graph.Departments[0].Release
		if (got != nil) != want || got != nil && (got.Revision != revision || strings.Join(got.Members, ",") != "free,ex") {
			t.Fatalf("unexpected release options: %+v", got)
		}
	}
	check(nil, false, 9, true)
	check(nil, true, 9, false)
	check(nil, false, 0, false)
	a := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "editor"}, Writable: map[string]bool{"dev": true}, Work: []string{domain.WorkDispatch}}
	check(a, false, 9, true)
	a.Seats["dev"] = "director"
	check(a, false, 9, false)
	a.Seats["dev"] = "editor"
	a.Work = []string{domain.WorkPlan}
	check(a, false, 9, false)
}

func TestWorkTopologyStaffPlacementChecksTheReceivingTeam(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"director":"boss","departments":[
		{"id":"A","lead":"editor","parent":"B","capacity":2,"staff":["writer"],"capacity_revision":5},
		{"id":"B","lead":"publisher","capacity":1}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	room := domain.Room{Slug: "dev"}
	check := func(a *domain.Access, allowed bool) {
		t.Helper()
		action := projectTopology(room, &tb, nil, a).Departments[0].StaffRevision
		if (action != nil) != allowed || action != nil && *action != 5 {
			t.Fatalf("unexpected staff revision %v", action)
		}
	}
	check(nil, true)
	a := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "editor"}, Writable: map[string]bool{"dev": true}}
	check(a, true)
	for _, id := range []string{"boss", "publisher", "writer"} {
		a.Seats["dev"] = id
		check(a, false)
	}
	a.Seats["dev"] = "editor"
	a.Work = []string{domain.WorkPlan}
	check(a, false)
	room.Paused = true
	check(nil, false)
	room.Paused = false
	tb.Departments[0].Staff = append(tb.Departments[0].Staff, "artist")
	check(nil, false)
}

func TestWorkTopologyChecksCurrentCapacityAndSupervisor(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"director":"boss","departments":[
		{"id":"B","parent":"A","lead":"requester","capacity":2,
		"capacity_request":{"revision":9,"requested_by":"requester","supervisor":"parent","current":2,"requested":4}},
		{"id":"A","lead":"parent","capacity":1}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	room := domain.Room{Slug: "dev"}
	viewer := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "parent"}, Writable: map[string]bool{"dev": true}}
	check := func(a *domain.Access, operation string, revision int) {
		t.Helper()
		got := projectTopology(room, &tb, nil, a).Departments[0].SeatAction
		if operation == "" && got == nil {
			return
		}
		if got == nil || got.Operation != operation || got.Supervisor != "parent" || got.Revision != revision {
			t.Fatalf("seat action = %+v, want %q at %d", got, operation, revision)
		}
	}
	check(nil, "review_capacity", 9)
	check(viewer, "review_capacity", 9)
	viewer.Seats["dev"] = "requester"
	check(viewer, "withdraw_capacity", 9)
	viewer.Work = []string{domain.WorkReview}
	check(viewer, "", 0)
	viewer.Work = nil
	viewer.Writable["dev"] = false
	check(viewer, "", 0)
	viewer.Writable["dev"] = true
	room.Paused = true
	check(nil, "", 0)
	room.Paused = false
	viewer.Seats["dev"] = "boss"
	check(viewer, "", 0)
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
	check(nil, "", 0)
	tb.Departments[0].CapacityRequest = nil
	tb.Departments[0].CapacityRevision = 10
	check(nil, "capacity", 10)
	viewer.Seats["dev"] = "requester"
	check(viewer, "request_capacity", 10)
	*tb.Departments[0].Capacity = 1000
	check(viewer, "", 0)
}

func TestWorkTopologyUsesBoardGoalsWithoutChangingLegacyAssignments(t *testing.T) {
	var tb taskBoard
	view := func() domain.TopologyRoom { return projectTopology(domain.Room{Slug: "team"}, &tb, nil, nil) }
	if view().GoalVersion != 0 {
		t.Fatal("channel without a board has a goal")
	}
	if err := json.Unmarshal([]byte(`{"jobs":[
		{"id":"T1","state":"working"},
		{"id":"T2","state":"stopping","replacement":{"goal_version":2}},
		{"id":"T3","state":"stopping"}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	if legacy := view(); legacy.GoalVersion != 1 || legacy.Tasks[0].GoalVersion != 1 {
		t.Fatal("missing legacy goal fallback")
	}
	tb.Goals = []json.RawMessage{[]byte("{}"), []byte("{}"), []byte("{}")}
	v := view()
	if v.GoalVersion != 3 || v.Tasks[1].GoalVersion != 1 || v.Tasks[1].NextGoal != 2 || v.Tasks[2].NextGoal != 0 || tb.Jobs[0].GoalVersion != 0 {
		t.Fatalf("goal versions changed: %+v", v)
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
