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
			if seat.Delivery == nil {
				t.Fatal("lead missing authorized delivery positions")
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
				if seat.Delivery == nil {
					t.Fatal("own delivery position missing")
				}
				own++
			} else if seat.Delivery != nil {
				t.Fatal("another employee's receipts were exposed")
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

func TestWorkTopologyOmitsPrivateWaitDiagnostics(t *testing.T) {
	var tb taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[{"id":"T3","state":"working","worker":"W"}]}`), &tb); err != nil {
		t.Fatal(err)
	}
	w := &domain.TaskWait{Reason: "wake_failed", Detail: "session path", On: "W", Next: "Check the client"}
	r := projectTopology(domain.Room{Paused: true}, &tb, map[string]*domain.TaskWait{"T3": w})
	if !r.Held || r.Tasks[0].Wait.Detail != "" || r.Tasks[0].Wait.Next != w.Next || w.Detail == "" {
		t.Fatal("unsafe or lossy wait projection")
	}
}
