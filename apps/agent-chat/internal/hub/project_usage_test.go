package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	_ "modernc.org/sqlite"
)

func TestProjectUsageKeepsVisibleAttemptsAndPairedInputs(t *testing.T) {
	h := newChannelHub(t)
	ctx := context.Background()
	viewer, author := h.grant("", "Staff", "worker", "general", "delivery")
	lead, _ := h.grant("", "Manager", "lead", "general", "delivery")
	project := func(name string, rooms ...string) domain.ProjectView {
		p, err := h.svc.SaveProjectView(ctx, "", domain.ProjectViewInput{Name: name, Rooms: rooms, ServerID: "home"})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	combined := project("Main", "general", "delivery", "leads")
	project("Also delivery", "delivery")
	hidden := project("Protected", "leads")
	db, err := sql.Open("sqlite", h.st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	insert := func(room, member string, rev, attempt int, input, cached any) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO usage_events(room_slug,revision,at,source,task,task_version,attempt,department,member_id,client_type,input_tokens,cached_input_tokens)
          VALUES (?,?,?,'submit','T1',?,?,'D2',?,'fixture',?,?)`, room, rev, rev*1000, rev, attempt, member, input, cached); err != nil {
			t.Fatal(err)
		}
	}
	insert("general", author.Seats["general"], 1, 1, 1000, 200)
	insert("general", author.Seats["general"], 2, 2, 2000, 1600)
	insert("delivery", author.Seats["delivery"], 3, 1, 1000, nil)
	insert("delivery", "peer", 4, 2, 500, 100)
	insert("leads", "other", 5, 1, 100, 100)
	insert("review", "unrelated", 6, 1, 9000, 9000)
	query := domain.UsageQuery{Project: combined.ID, GroupBy: "task", IncludeProjects: true}
	fetch := func(who context.Context) domain.UsageSummary {
		t.Helper()
		got, err := h.svc.Usage(who, query)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if owner := fetch(ctx); owner.Total.Submissions != 5 || len(owner.Groups) != 3 || len(owner.Projects) != 3 {
		t.Fatalf("owner: %+v", owner)
	}
	if manager := fetch(lead); manager.Total.Submissions != 4 || manager.Total.Rework != 2 || len(manager.Groups) != 2 {
		t.Fatalf("manager: %+v", manager)
	}
	own := fetch(viewer)
	raw, _ := json.Marshal(own)
	if strings.Contains(string(raw), hidden.ID) || strings.Contains(string(raw), "leads") || strings.Contains(string(raw), "peer") {
		t.Fatal("hidden scope leaked")
	}
	if own.Total.Submissions != 3 || own.Total.InputTokens != 4000 || own.Total.CacheReported != 2 ||
		own.Total.Rework != 1 || own.Total.CacheHitRate == nil || *own.Total.CacheHitRate != .6 || own.Total.CostReported != 0 {
		t.Fatalf("wrong coverage: %+v", own.Total)
	}
	query.Room = "delivery"
	if got := fetch(viewer); got.Total.Submissions != 1 || got.Total.CacheHitRate != nil {
		t.Fatalf("missing denominator: %+v", got)
	}
	query.Room = ""
	query.From = time.UnixMilli(3000)
	query.To = time.UnixMilli(4000)
	if got := fetch(ctx); got.Total.Submissions != 1 || got.Total.InputTokens != 1000 {
		t.Fatalf("window: %+v", got)
	}
	query.From, query.To = time.Time{}, time.Time{}
	if _, err = h.svc.SaveProjectView(ctx, combined.ID, domain.ProjectViewInput{ServerID: "home", Revision: combined.Revision, Name: "Main", Rooms: []string{"general"}}); err != nil {
		t.Fatal(err)
	}
	if got := fetch(viewer); got.Total.Submissions != 2 || len(got.Groups) != 1 {
		t.Fatalf("stale scope: %+v", got)
	}
	query.Project = hidden.ID
	if got := fetch(viewer); got.Total.Submissions != 0 || len(got.Groups) > 0 {
		t.Fatal("hidden project returned usage")
	}
	query.Project = combined.ID
	h.grant(author.ID, "Staff", "worker", "delivery")
	if _, err = h.svc.Usage(viewer, query); err == nil {
		t.Fatal("stale invitation returned project totals")
	}
}
