package hub

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestPrerequisiteHoldsTrackIndependentInputAcceptance(t *testing.T) {
	const data = `{"jobs":[
	{"id":"T1","department":"D1","state":"accepted","result":"left.csv"},
	{"id":"T2","department":"D1","state":"review"},
	{"id":"T3","department":"D1","state":"queued","title":"Combine","depends_on":["T1","T2"]},
	{"id":"T4","department":"D1","state":"queued","title":"Broken","depends_on":["T6","T9"]},
	{"id":"T6","department":"D2","state":"accepted","result":"outside.csv"}
	]}`
	var board taskBoard
	if err := json.Unmarshal([]byte(data), &board); err != nil {
		t.Fatal(err)
	}
	ready := board.queueStatus()
	if len(ready["T3"].WaitingFor) != 1 || ready["T3"].WaitingFor[0] != "T2" || len(ready["T4"].WaitingFor) != 2 {
		t.Fatalf("unexpected holds: %+v", ready)
	}
	board.Jobs[1].State = "accepted"
	if len(board.queueStatus()["T3"].WaitingFor) != 1 {
		t.Fatal("missing artifact released a dependency")
	}
	board.Jobs[1].Result = "right.csv"
	if len(board.queueStatus()["T3"].WaitingFor) != 0 {
		t.Fatal("accepted inputs did not release the task")
	}
}

func TestQueueMatchesTheControllerAcrossDuplicatesAndWorktrees(t *testing.T) {
	const data = `{"jobs":[
      {"id":"T1","state":"cancelled","department":"D1","title":"Build","acceptance":"Pass","writes":["a","b"]},
      {"id":"T2","state":"queued","department":"D1","title":"Build","acceptance":" Pass ","writes":["a","b"]},
      {"id":"T3","state":"queued","department":"D1","title":" Build ","acceptance":"Pass","writes":["B","A"]},
      {"id":"T4","state":"queued","department":"D1","title":"Build","acceptance":"Pass","writes":["a","b"],"from":"T0"},
      {"id":"T5","state":"queued","department":"D2","title":"Build","acceptance":"Pass","writes":["a","b"]},
      {"id":"T6","state":"working","department":"D2","title":"Pilot","acceptance":"Compile","writes":["a"],"workspace":{"path_key":"arena-1"}},
      {"id":"T7","state":"queued","department":"D1","title":"Pilot","acceptance":"Test","writes":["A/child"],"workspace":{"path_key":"arena-1"}},
      {"id":"T8","state":"queued","department":"D1","title":"Pilot","acceptance":"Test","writes":["a/child"],"dispute":"x2","workspace":{"path_key":"arena-2"}},
      {"id":"T9","state":"stopping","department":"D2","title":"Pause","acceptance":"Yield","writes":["pkg"]},
      {"id":"T10","state":"queued","department":"D1","title":"Read","acceptance":"Verified","writes":["PKG/item"]},
      {"id":"T11","state":"queued","department":"D1","title":"Clean","acceptance":"Empty","writes":["pkg-other"]}
    ]}`
	var board taskBoard
	if err := json.Unmarshal([]byte(data), &board); err != nil {
		t.Fatal(err)
	}
	ready := board.queueStatus()
	if len(ready) != 3 || ready["T3"].DuplicateOf != "T2" || ready["T7"].BlockedBy != "T6" || ready["T10"].BlockedBy != "T9" {
		t.Fatalf("wrong queue status: %+v", ready)
	}
	view, err := publicCompany(context.Background(), "general", domain.CompanyView{Board: json.RawMessage(data)})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Jobs []struct {
			ID          string
			BlockedBy   string `json:"blocked_by"`
			DuplicateOf string `json:"duplicate_of"`
		}
	}
	if err := json.Unmarshal(view.Board, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, j := range decoded.Jobs {
		if j.BlockedBy != ready[j.ID].BlockedBy || j.DuplicateOf != ready[j.ID].DuplicateOf {
			t.Errorf("inconsistent board hint: %+v", j)
		}
	}
	board.Jobs[1].State = "accepted"
	board.Jobs[8].State = "cancelled"
	ready = board.queueStatus()
	if len(ready) != 1 || ready["T7"].BlockedBy != "T6" {
		t.Fatalf("released work still blocked: %+v", ready)
	}
}
