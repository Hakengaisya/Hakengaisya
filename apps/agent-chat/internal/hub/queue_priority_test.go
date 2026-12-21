package hub

import (
	"encoding/json"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestPlannerQueueSkipsOnlyIndependentUnstaffedWork(t *testing.T) {
	var board taskBoard
	if err := json.Unmarshal([]byte(`{"departments":[
		{"id":"D1","lead":"lead","staff":["editor"]},
		{"id":"D2","lead":"lead","staff":["artist"]},
		{"id":"D3","lead":"peer","staff":[]}
	],"jobs":[
		{"id":"T1","version":3,"state":"queued","department":"D1","title":"Text","writes":["copy"]},
		{"id":"T2","version":1,"state":"queued","department":"D3","title":"Other"},
		{"id":"T3","version":4,"state":"accepted","department":"D2","title":"Artwork","result":"OK"}
	]}`), &board); err != nil {
		t.Fatal(err)
	}
	editor := domain.Member{MemberID: "editor", ClientType: "codex", ConversationRef: "editor", Status: domain.StatusOnline}
	lead := domain.Member{MemberID: "lead", Status: domain.StatusOnline}
	roster := queueRoster([]domain.Member{lead, editor, {MemberID: "artist", Status: domain.StatusOnline}})
	roles := map[string][]string{"lead": {domain.WorkPlan, domain.WorkDispatch}}
	p := domain.PreparedWork{WorkBrief: domain.WorkBrief{Department: "D2", Worker: "artist", Writes: []string{"art"}}}
	q := func() plannerQueue { return inspectQueue(&board, "lead", roster, roles) }
	check := func(id string) {
		t.Helper()
		step, blocked := q().before(&board, p)
		if blocked != (id != "") || step.Task != id {
			t.Fatalf("expected %q first, got %+v", id, step)
		}
	}
	check("T1")
	for _, reason := range []string{"offline", "muted", "removed", "human", "chat", "restricted", "reviewer", "shared review", "occupied", "missing"} {
		t.Run(reason, func(t *testing.T) {
			worker := editor
			switch reason {
			case "offline":
				worker.Status = domain.StatusOffline
			case "muted":
				worker.Muted = true
			case "removed":
				worker.Removed = true
			case "human":
				worker.IsHuman = true
			case "chat":
				worker.ClientType = codexWorkerClient
			case "restricted":
				roles["editor"] = []string{domain.WorkReview}
			case "reviewer":
				board.Jobs[0].ReviewPolicy = &domain.ReviewPolicy{Reviewers: []string{"editor"}}
			case "shared review":
				roster["peer"] = domain.Member{MemberID: "peer", ClientType: "codex", ConversationRef: "EDITOR"}
				board.Jobs[0].ReviewPolicy = &domain.ReviewPolicy{Reviewers: []string{"peer"}}
			case "occupied":
				board.Jobs[2].Worker = "editor"
				board.Jobs[2].State = "working"
			}
			roster["editor"] = worker
			if reason == "missing" {
				delete(roster, "editor")
			}
			defer func() {
				roster["editor"] = editor
				delete(roles, "editor")
				board.Jobs[0].ReviewPolicy = nil
				board.Jobs[2].Worker = ""
				board.Jobs[2].State = "accepted"
			}()
			queue := q()
			current := queue.first(&board)
			if !queue.stillWaiting(&board, current) {
				t.Fatal("lost the current task")
			}
			current.Version++
			if queue.stillWaiting(&board, current) {
				t.Fatal("carried an old task across a board edit")
			}
			if _, blocked := queue.before(&board, p); blocked || len(queue.waiting) != 1 {
				t.Fatalf("ready sibling blocked: %+v", queue)
			}
			for _, held := range []domain.WorkBrief{
				{Department: "D1"}, {Department: "D2", Writes: []string{"Copy/pages"}}, {Department: "D2", DependsOn: []string{"T1"}},
			} {
				step, blocked := queue.before(&board, domain.PreparedWork{WorkBrief: held})
				if !blocked || step.Task != "T1" || step.Version != 3 {
					t.Fatalf("lost queued priority: %+v", step)
				}
			}
		})
	}
	delete(roster, "editor")
	board.Jobs[0].From = "T8"
	check("T1")
	board.Jobs[2].State = "review"
	board.Jobs[2].Writes = []string{"copy/data"}
	if hold := board.queueStatus()["T1"]; hold.BlockedBy != "T3" {
		t.Fatal("expected an overlapping review")
	}
	check("T1")
	board.Jobs[0].DependsOn = []string{"T3"}
	check("")
	board.Jobs[0].DependsOn = nil
	board.Jobs[0].HandoffOffer = &struct{}{}
	check("")
	board.Jobs[2].State = "accepted"
	board.Jobs[2].Writes = nil
	check("")
	board.Jobs[0].Dispute = "X1"
	check("T1")
	board.Jobs[0].Dispute = ""
	board.Jobs[2].State = "queued"
	check("T3")
	board.Jobs[2].State = "stopping"
	board.Jobs[2].Worker = "lead"
	if step := q().priority; step.Action != "current" || step.Task != "T3" {
		t.Fatalf("lost active lead work: %+v", step)
	}
	board.Jobs[2].State = "accepted"
	roles["lead"] = []string{domain.WorkExecute}
	check("T1")
	board.Jobs[0].DependsOn = []string{"T9"}
	check("")
}
