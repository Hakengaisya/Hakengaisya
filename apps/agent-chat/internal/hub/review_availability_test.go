package hub

import (
	"encoding/json"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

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
		rows := compareSeats(&board, "", ids, taskRequirements{}, seats, nil, nil)
		if rows[0].Availability != c.want || rows[1].Availability != "busy" || rows[2].Availability != "busy" {
			t.Fatalf("%s: %+v", c.state, rows)
		}
	}
}
