package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestProjectHistoryFiltersBeforePagingAndRetainsPrivateNotes(t *testing.T) {
	owner := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	open := func() *Store {
		st, err := OpenWorkspace(owner, path)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	defer func() { _ = st.Close() }()
	token, err := st.SaveAccess(owner, "", domain.Access{ServerID: "home", Role: "worker", Name: "Writer", Channels: []string{"general", "delivery", "review"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	access, err := st.ResolveAccess(owner, domain.KeyHash(token))
	if err != nil {
		t.Fatal(err)
	}
	viewer := domain.WithAccess(owner, access)
	makeView := func(title string, rooms ...string) domain.ProjectView {
		p, err := st.SaveProjectView(owner, "", domain.ProjectViewInput{Name: title, ServerID: "home", Rooms: rooms})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	combined := makeView("Release", "general", "delivery", "leads")
	hidden := makeView("Manager log", "leads")
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := st.writer.ExecContext(owner, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	var general int64
	for _, slug := range []string{"general", "leads", "delivery", "review"} {
		actor := access.Seats[slug]
		if slug == "leads" {
			m, err := st.EnsureHumanMember(owner, slug, "Owner")
			if err != nil {
				t.Fatal(err)
			}
			actor = m.MemberID
		}
		exec(`INSERT INTO company_rooms(room_slug,revision,board) VALUES(?,5,'{}')`, slug)
		exec(`UPDATE members SET status='online' WHERE member_id=?`, actor)
		for i, action := range []string{"start", "submit", "return", "submit", "accept"} {
			post, _, _, err := st.PostMessage(owner, domain.PostMessageInput{Room: slug, MemberID: actor, Content: "Fixture"})
			if err != nil {
				t.Fatal(err)
			}
			exec(`INSERT INTO work_records(room,revision,seq,at,action,actor,author,task,department,worker,title) VALUES(?,?,?,'2026-12-20T00:00:00Z',?,?,'Writer','T1','D2',?,?)`,
				slug, i+1, post.Message.Seq, action, actor, actor, slug+" result")
		}
		if slug == "general" {
			if err = st.reader.QueryRow("SELECT max(id) FROM work_records WHERE room='general'").Scan(&general); err != nil {
				t.Fatal(err)
			}
			exec(`INSERT INTO work_notes(record,room,scope,actor,author,at,finding,evidence,next_step,request_id)
              VALUES(?,'general','employee','different','Other','2026-12-20T00:00:00Z','private details','proof','next','fixture')`, general)
		}
	}
	query := domain.HistoryQuery{Server: "home", Project: combined.ID, IncludeProjects: true, Limit: 3}
	fetch := func(ctx context.Context, q domain.HistoryQuery) domain.WorkHistory {
		t.Helper()
		h, err := st.WorkHistory(ctx, q, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := fetch(viewer, query)
	if len(first.Records) != 3 || first.Next == 0 || len(first.Projects) != 1 || first.ProjectScope == "" {
		t.Fatalf("page: %+v", first)
	}
	query.Before = first.Next
	page := fetch(viewer, query)
	if len(page.Records) != 3 || page.Records[2].ID != general || page.ProjectScope != first.ProjectScope {
		t.Fatalf("hidden rooms consumed a page: %+v", page)
	}
	raw, _ := json.Marshal(page)
	for _, value := range []string{hidden.ID, hidden.Name, "private details", "leads result", "review result"} {
		if strings.Contains(string(raw), value) {
			t.Fatalf("visible %q", value)
		}
	}
	query.Before = 0
	query.Limit = 100
	for kind, n := range map[string]int{"all": 10, "decisions": 4, "rework": 2, "notes": 0} {
		query.View = kind
		if rows := fetch(viewer, query).Records; len(rows) != n {
			t.Fatalf("%s count %d, expected %d", kind, len(rows), n)
		}
	}
	if records := fetch(owner, query); len(records.Projects) != 2 {
		t.Fatal("missing owner projects")
	}
	query.View = "notes"
	if len(fetch(owner, query).Records) != 1 {
		t.Fatal("owner note missing")
	}
	query.View = "all"
	query.Room = "review"
	if len(fetch(viewer, query).Records) != 0 {
		t.Fatal("channel outside the project")
	}
	query.Room = ""
	query.Project = hidden.ID
	if len(fetch(viewer, query).Records) != 0 {
		t.Fatal("unrelated project")
	}
	query.Project = combined.ID
	query.Before = first.Next
	if _, err = st.SaveProjectView(owner, combined.ID, domain.ProjectViewInput{ServerID: "home", Name: "Release", Revision: combined.Revision, Rooms: []string{"general", "leads"}}); err != nil {
		t.Fatal(err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	updated := fetch(viewer, query)
	if len(updated.Records) != 5 || first.ProjectScope == updated.ProjectScope {
		t.Fatal("stale visible project scope")
	}
}
