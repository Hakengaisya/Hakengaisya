package hub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestPlanDependenciesOnlyFollowPendingWorkInOneTeam(t *testing.T) {
	var board taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[
		{"id":"T1","department":"D1","state":"queued","depends_on":["T4"]},
		{"id":"T2","department":"D1","state":"queued","depends_on":["T1"]},
		{"id":"T3","department":"D1","state":"queued","depends_on":["T1"]},
		{"id":"T4","department":"D1","state":"queued","depends_on":["T2","T3"]},
		{"id":"T5","department":"D2","state":"queued","depends_on":["T1"]},
		{"id":"T6","department":"D1","state":"queued","dispute":"X1","depends_on":["T2"]},
		{"id":"T7","department":"D1","state":"cancelled","depends_on":["T1"]},
		{"id":"T8","department":"D1","state":"queued","depends_on":["T7"]},
		{"id":"T9","department":"D1","state":"accepted","depends_on":["T1"]}
	]}`), &board); err != nil {
		t.Fatal(err)
	}
	path := planDependencies(&board, "D1", "T1")
	if len(path) != 4 || path["T1"] != 1 || path["T2"] != 2 || path["T3"] != 2 || path["T4"] != 3 {
		t.Fatalf("unexpected dependency closure: %v", path)
	}
}

func TestPlanInputRowsStayPinnedAcrossReplacementAndStop(t *testing.T) {
	var board taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[
		{"id":"T1","version":4,"state":"cancelled","department":"D1","superseded_by":"T2"},
		{"id":"T2","version":3,"state":"cancelled","department":"D1","supersedes":{"id":"T1"},"superseded_by":"T3"},
		{"id":"T3","version":2,"state":"working","department":"D1","supersedes":{"id":"T2"}},
		{"id":"T4","version":4,"state":"accepted","department":"D1","result":"private proof"},
		{"id":"T5","version":5,"state":"accepted","department":"D1"},
		{"id":"T6","version":2,"state":"stopping","department":"D1"},
		{"id":"T7","version":2,"state":"working","department":"D2"},
		{"id":"T8","version":2,"state":"working","department":"D1","dispute":"X1"}
	]}`), &board); err != nil {
		t.Fatal(err)
	}
	brief := domain.WorkBrief{Department: "D1", DependsOn: []string{"T1", "T4", "T5", "T6", "T7", "T8", "T9"}}
	rows := planInputRows(&board, brief)
	if len(rows) != len(brief.DependsOn) || rows[0].ID != "T1" || rows[0].Version != 4 || rows[0].Status != "retired" ||
		rows[0].Replacement == nil || rows[0].Replacement.ID != "T3" || rows[0].Replacement.Version != 2 ||
		rows[1].Status != "accepted" || rows[2].Status != "retired" || rows[3].State != "stopping" || rows[3].Status != "retired" {
		t.Fatalf("bad projection: %+v", rows)
	}
	for _, row := range rows[4:] {
		if row.Status != "missing" || row.State != "" || row.Version != 0 || row.Replacement != nil || row.Stopping != nil {
			t.Fatalf("unavailable input exposed: %+v", row)
		}
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "private proof") || brief.DependsOn[0] != "T1" {
		t.Fatal("a result escaped or a prerequisite changed")
	}
	brief.MemberID, brief.Worker = "lead", "staff"
	if err := json.Unmarshal([]byte(`{"departments":[{"id":"D1","lead":"lead","staff":["staff"]}]}`), &board); err != nil {
		t.Fatal(err)
	}
	allowed := func() bool {
		t.Helper()
		data, err := json.Marshal(&board)
		if err != nil {
			t.Fatal(err)
		}
		return checkInputReplacement(domain.PreparedWork{WorkBrief: brief, GoalVersion: 1}, data, "T1", "T3") == nil
	}
	if !allowed() {
		t.Fatal("a verified successor must remain selectable when a different input still needs attention")
	}
	board.Departments[0].Lead = "changed"
	if allowed() {
		t.Fatal("former planner retained authority")
	}
	board.Departments[0].Lead = "lead"
	board.Goals = []json.RawMessage{json.RawMessage("{}"), json.RawMessage("{}")}
	if allowed() {
		t.Fatal("stale goal accepted")
	}
	board.Goals = nil
	next := &board.Jobs[2]
	next.State = "stopping"
	if allowed() {
		t.Fatal("stopping successor accepted")
	}
	held := planInputRows(&board, brief)[0]
	if held.Stopping == nil || held.Stopping.ID != "T3" || held.Replacement != nil || held.ID != "T1" {
		t.Fatal("a stopping successor was suggested")
	}
	next.State = "accepted"
	for _, change := range []func(){
		func() { next.Result = "" },
		func() { next.Result = "ok"; next.Department = "D2" },
		func() { next.Department = "D1"; next.Supersedes.ID = "T9" },
		func() { next.Supersedes.ID = "T2"; next.Dispute = "X1" },
		func() {
			next.Dispute = ""
			next.State = "cancelled"
			next.SupersededBy = "T2"
			board.Jobs[1].Supersedes.ID = "T3"
		},
	} {
		change()
		if allowed() {
			t.Fatal("unverified successor accepted")
		}
		if row := planInputRows(&board, brief)[0]; row.Replacement != nil || row.Stopping != nil {
			t.Fatalf("unverified successor: %+v", row)
		}
	}
}
