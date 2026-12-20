package hub

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestComparisonRequiresAnExecutionGrantForInvitedSeats(t *testing.T) {
	ids := []string{"local", "lead", "empty", "worker", "peer", "disconnected"}
	grants := map[string][]string{
		"lead": {domain.WorkDispatch, domain.WorkPlan}, "empty": {},
		"worker": {domain.WorkExecute}, "peer": {domain.WorkReview}, "disconnected": {},
	}
	var seats []domain.Member
	for _, id := range ids {
		seats = append(seats, domain.Member{MemberID: id, Status: domain.StatusIdle, ClientType: "fixture"})
	}
	seats[5].Status = domain.StatusOffline
	rows := compareSeats(&taskBoard{}, "", ids, taskRequirements{}, seats, nil, &domain.ReviewPolicy{Reviewers: []string{"peer"}}, grants)
	for i, expect := range []string{"available", "no_execute", "no_execute", "available", "reviewer", "offline"} {
		if rows[i].Availability != expect {
			t.Fatalf("%s: got %s, want %s", ids[i], rows[i].Availability, expect)
		}
	}
}

func TestReviewReservationsIdentifyEachProducerWithinOneWorkspace(t *testing.T) {
	const data = `{"departments":[{"id":"D1","lead":"boss","staff":["a","b"]}],"jobs":[
		{"id":"T1","state":"working","department":"D1","worker":"busy","writes":["docs/preface"]},
		{"id":"T2","state":"review","department":"D1","worker":"a","writes":["DOCS/first"]},
		{"id":"T3","state":"review","department":"D1","worker":"b","writes":["docs/next/page"]},
		{"id":"T4","state":"review","department":"D1","worker":"a","writes":["docs/end"]},
		{"id":"T5","state":"review","department":"D1","worker":"c","workspace":{"path_key":"isolated"},"writes":["docs"]},
		{"id":"T6","state":"review","department":"D1","worker":"d","writes":["docs-archive"]},
		{"id":"T7","state":"review","department":"D2","worker":"e","writes":["docs/legacy"]},
		{"id":"T8","state":"queued","department":"D1","title":"Assemble manual","writes":["docs"],"review_holds":{"stale":"T1"}}
	]}`
	var board taskBoard
	if err := json.Unmarshal([]byte(data), &board); err != nil {
		t.Fatal(err)
	}
	if block := board.queueStatus()["T8"].BlockedBy; block != "T1" {
		t.Fatalf("changed the first blocker: %s", block)
	}
	want := map[string]string{"a": "T2", "b": "T3"}
	if got := board.reviewReservations(7); !maps.Equal(got, want) {
		t.Fatalf("wrong reservations: %v", got)
	}
	view := domain.CompanyView{Board: json.RawMessage(data)}
	check := func(a *domain.Access, expected map[string]string) {
		t.Helper()
		ctx := context.Background()
		if a != nil {
			ctx = domain.WithAccess(ctx, a)
		}
		visible, err := publicCompany(ctx, "dev", view)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Jobs []struct {
				Reviews map[string]string `json:"review_holds"`
			} `json:"jobs"`
		}
		if err := json.Unmarshal(visible.Board, &result); err != nil {
			t.Fatal(err)
		}
		if got := result.Jobs[7].Reviews; !maps.Equal(got, expected) {
			t.Fatalf("unexpected reservations: %v", got)
		}
	}
	check(nil, want)
	lead := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "boss"}, Writable: map[string]bool{"dev": true}, Work: []string{domain.WorkDispatch}}
	check(lead, want)
	lead.Seats["dev"] = "other"
	check(lead, nil)
	lead.Seats["dev"] = "boss"
	lead.Work = []string{domain.WorkPlan}
	check(lead, nil)
}

func TestSharedDirectorReviewPrefersALocalReference(t *testing.T) {
	const data = `{"director":"boss","departments":[{"id":"D1","lead":"boss"},{"id":"D2","lead":"boss"}],"jobs":[
		{"id":"T1","state":"review","department":"D1","worker":"boss","writes":["print/page"]},
		{"id":"T2","state":"review","department":"D2","worker":"boss","writes":["print/cover"]},
		{"id":"T3","state":"queued","department":"D2","title":"Assemble issue","writes":["print"]}
	]}`
	var board taskBoard
	if err := json.Unmarshal([]byte(data), &board); err != nil {
		t.Fatal(err)
	}
	check := func(expected string) {
		t.Helper()
		if got := board.reviewReservations(2)["boss"]; got != expected {
			t.Fatalf("got %q, want %q", got, expected)
		}
	}
	check("T2")
	board.Jobs[1].State = "accepted"
	check(outsideReview)
	board.Jobs[0].Workspace.PathKey = "separate"
	check("")
	board.Jobs[0].Workspace.PathKey = ""
	board.Jobs[0].Worker = "unrelated"
	if got := board.reviewReservations(2); len(got) != 0 {
		t.Fatalf("unrelated employee: %v", got)
	}
}

func TestReviewReservesScopeWithoutOccupyingProducer(t *testing.T) {
	var board taskBoard
	err := json.Unmarshal([]byte(`{"jobs":[
        {"id":"T1","state":"review","worker":"producer","title":"First","writes":["src/first"]},
        {"id":"T2","state":"queued","title":"Second","writes":["docs"]},
        {"id":"T3","state":"queued","title":"Nested","writes":["src/first/report"]},
        {"id":"T4","state":"queued","title":"Dependent","depends_on":["T1"]},
        {"id":"T5","state":"stopping","worker":"other","replacement":{"worker":"next"}}
    ]}`), &board)
	if err != nil {
		t.Fatal(err)
	}
	holds := board.queueStatus()
	if holds["T2"].BlockedBy != "" || holds["T3"].BlockedBy != "T1" || len(holds["T4"].WaitingFor) != 1 {
		t.Fatalf("review scope and dependencies: %+v", holds)
	}
	ids := []string{"producer", "other", "next"}
	var seats []domain.Member
	for _, id := range ids {
		seats = append(seats, domain.Member{MemberID: id, Status: domain.StatusIdle, ClientType: "fixture"})
	}
	for _, c := range []struct{ state, want string }{{"queued", "available"}, {"assigned", "busy"}, {"working", "busy"}, {"stopping", "busy"}, {"review", "available"}, {"accepted", "available"}} {
		board.Jobs[1].State = c.state
		board.Jobs[1].Worker = "producer"
		rows := compareSeats(&board, "", ids, taskRequirements{}, seats, nil, nil, nil)
		if rows[0].Availability != c.want || rows[1].Availability != "busy" || rows[2].Availability != "busy" {
			t.Fatalf("%s: %+v", c.state, rows)
		}
	}
}
