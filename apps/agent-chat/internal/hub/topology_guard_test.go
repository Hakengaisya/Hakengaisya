package hub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestTopologyActionRechecksEachBoardSnapshot(t *testing.T) {
	room := domain.Room{Slug: "dev", ServerID: "home"}
	board := `{"director":"boss","departments":[{"id":"D1","lead":"editor","capacity":2}],"goals":[{},{}],
		"jobs":[{"id":"T1","version":1,"state":"queued","department":"D1","goal_version":1,"writes":["proof"]}]}`
	assign := `{"op":"assign","id":"T1","department":"D1","version":1,"worker":"writer","topology":{"server":"home","room":"dev","task_goal":1,"channel_goal":2}}`
	check := func(snapshot, change string, a *domain.Access, valid bool) {
		t.Helper()
		view := domain.CompanyView{Board: json.RawMessage(snapshot)}
		err := checkTopologyAction(room, view, a, json.RawMessage(change))
		if (err == nil) != valid {
			t.Fatalf("valid=%t got %v for %s", valid, err, change)
		}
	}
	check(board, assign, nil, true)
	a := &domain.Access{Role: "lead", Seats: map[string]string{"dev": "editor"}, Writable: map[string]bool{"dev": true}}
	check(board, assign, a, true)
	a.Work = []string{domain.WorkReview}
	check(board, assign, a, false)
	for _, update := range [][2]string{
		{"home", "other"}, {"dev", "other"}, {"D1", "D2"}, {"T1", "T2"}, {"assign", "stopped"},
		{`"version":1`, `"version":2`}, {`"channel_goal":2`, `"channel_goal":1`}, {`"task_goal":1`, `"task_goal":2`},
	} {
		check(board, strings.Replace(assign, update[0], update[1], 1), nil, false)
	}
	check(strings.Replace(board, "[{},{}]", "[{},{},{}]", 1), assign, nil, false)
	check(strings.Replace(board, `"queued"`, `"assigned"`, 1), assign, nil, false)
	check(strings.Replace(board, `"jobs":[`, `"jobs":[{"id":"T2","state":"working","writes":["proof/page"]},`, 1), assign, nil, false)
	seats := `{"op":"capacity","version":0,"department":"D1","topology":{"server":"home","room":"dev","lead":"editor","supervisor":"boss"}}`
	check(board, seats, nil, true)
	check(strings.Replace(board, "editor", "other", 1), seats, nil, false)
	check(strings.Replace(board, "boss", "other", 1), seats, nil, false)
	check(strings.Replace(board, `"capacity":2`, `"capacity":2,"capacity_revision":9`, 1), seats, nil, false)
	staff := `{"op":"staff","department":"D1","member":"new","version":0,"topology":{"server":"home","room":"dev","capacity":2,"lead":"editor","supervisor":"boss"}}`
	check(board, staff, nil, true)
	check(board, staff, a, false)
	a.Work = []string{domain.WorkDispatch}
	check(board, staff, a, true)
	a.Seats["dev"] = "boss"
	check(board, staff, a, false)
	check(strings.Replace(board, `"capacity":2`, `"capacity":2,"staff":["writer","artist"]`, 1), staff, nil, false)
	check(strings.Replace(board, `"capacity":2`, `"capacity":2,"capacity_revision":3`, 1), staff, nil, false)
	check(strings.Replace(board, "editor", "other", 1), staff, nil, false)
	noWork := domain.CompanyView{Board: json.RawMessage(board), WorkRoles: map[string][]string{"new": {domain.WorkReview}}}
	if err := checkTopologyAction(room, noWork, nil, json.RawMessage(staff)); err == nil {
		t.Fatal("review-only employee offered execution placement")
	}
	room.Paused = true
	check(board, staff, nil, false)
	check(board, assign, nil, false)
	check(board, seats, nil, false)
}

func TestTopologyReleaseRequiresTheSelectedEmployeeAndCurrentBoard(t *testing.T) {
	room := domain.Room{Slug: "dev", ServerID: "home"}
	view := domain.CompanyView{Revision: 9, Board: json.RawMessage(`{"director":"boss","departments":[{"id":"D1","lead":"editor","parent":"D2","staff":["writer","artist"],"capacity":2},{"id":"D2","lead":"publisher","capacity":1}],"jobs":[{"id":"T1","state":"review","worker":"artist","department":"D1"}]}`)}
	const action = `{"op":"release","department":"D1","member":"writer","version":9,"topology":{"server":"home","room":"dev","capacity":2,"lead":"editor","supervisor":"publisher","parent":"D2","member":"writer"}}`
	check := func(change string, ok bool) {
		t.Helper()
		if err := checkTopologyAction(room, view, nil, json.RawMessage(change)); (err == nil) != ok {
			t.Fatalf("unexpected release: %s %v", change, err)
		}
	}
	check(action, true)
	for _, pair := range [][2]string{{"writer", "artist"}, {"D2", "D3"}, {"editor", "former"}, {"publisher", "boss"}, {"home", "other"}, {"dev", "other"}, {`"capacity":2`, `"capacity":3`}} {
		check(strings.Replace(action, pair[0], pair[1], 1), false)
	}
	check(strings.ReplaceAll(action, "writer", "artist"), false)
	view.Revision++
	check(action, false)
	view.Revision--
	room.MaxAutoTurns, room.AutoTurnsUsed = 1, 1
	check(action, false)
}

func TestTopologyOmitsMalformedSeatRequests(t *testing.T) {
	const original = `{"director":"boss","departments":[{"id":"D1","lead":"editor","capacity":2,
		"capacity_request":{"revision":5,"current":2,"requested":3,"requested_by":"editor","supervisor":"boss"}}]}`
	for _, update := range [][2]string{
		{`"revision":5`, `"revision":0`}, {`"requested":3`, `"requested":1001`}, {"editor", "boss"},
	} {
		var board taskBoard
		if err := json.Unmarshal([]byte(strings.ReplaceAll(original, update[0], update[1])), &board); err != nil {
			t.Fatal(err)
		}
		team := projectTopology(domain.Room{Slug: "dev"}, &board, nil, nil).Departments[0]
		if team.Requested != 0 || team.SeatAction != nil {
			t.Fatalf("invalid seat request: %+v", team)
		}
	}
}
