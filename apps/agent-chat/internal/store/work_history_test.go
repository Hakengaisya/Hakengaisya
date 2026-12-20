package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestHistoryBackfillPreservesOnlyKnownFacts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	open := func() *Store {
		t.Helper()
		st, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	defer func() { st.Close() }()
	author, err := st.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Original", ClientType: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	mid := author.Member.MemberID
	post, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: mid, Content: "Private artifact details stay in the source."})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.writer.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO company_rooms(room_slug,revision,board) VALUES ('general',1,'{"jobs":[{"id":"T1","title":"New title","worker":"another","department":"D8","version":7}]}')`)
	exec(`INSERT INTO company_events(room_slug,revision,seq,actor,action,task) VALUES('general',1,?,?,'{"op":"submit","id":"T1","version":2,"result":"Not part of the history index"}','T1')`, post.Message.Seq, mid)
	view := func() []domain.WorkRecord {
		t.Helper()
		h, err := st.WorkHistory(ctx, domain.HistoryQuery{Room: "general"}, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return h.Records
	}
	var id int64
	for i := 0; i < 2; i++ {
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
		st = open()
		items := view()
		if len(items) != 1 {
			t.Fatalf("backfilled rows = %d", len(items))
		}
		r := items[0]
		if !r.Historical || r.Actor != mid || r.Author != "Original" || r.Task != "T1" || r.Version != 2 || r.Title != "" || r.Worker != "" || r.Department != "" || r.Goal != 0 || r.Pending != "" {
			t.Fatalf("unexpected reconstruction: %+v", r)
		}
		if i > 0 && r.ID != id {
			t.Fatalf("record changed id from %d to %d", id, r.ID)
		}
		id = r.ID
	}
	input := domain.NoteInput{Record: id, Scope: "project", Finding: "Earlier check was manual.", Evidence: "Source review", Next: "Run both checks.", RequestID: "first"}
	original, err := st.AppendWorkNote(ctx, "general", "", "", input)
	if err != nil {
		t.Fatal(err)
	}
	input.Supersedes = original.ID
	results := make(chan error, 2)
	for _, key := range []string{"change-a", "change-b"} {
		req := input
		req.RequestID = key
		req.Next = key
		go func() { _, err := st.AppendWorkNote(ctx, "general", "", "", req); results <- err }()
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatalf("expected one valid correction, got %v / %v", a, b)
	}
	notes := view()[0].Notes
	if len(notes) != 2 || !notes[1].Replaced || notes[0].Supersedes != original.ID {
		t.Fatalf("correction chain: %+v", notes)
	}
	for _, column := range []string{"timeline_hidden", "history_cleared", "recalled_at"} {
		val, reset := "1", "0"
		if column == "recalled_at" {
			val, reset = "'2026-12-01T00:00:00Z'", "''"
		}
		exec("UPDATE messages SET "+column+"="+val+" WHERE room_slug='general' AND seq=?", post.Message.Seq)
		if len(view()) != 0 {
			t.Fatalf("record visible after %s", column)
		}
		if _, err := st.AppendWorkNote(ctx, "general", "", "", input); err == nil {
			t.Fatalf("write allowed after %s", column)
		}
		exec("UPDATE messages SET "+column+"="+reset+" WHERE room_slug='general' AND seq=?", post.Message.Seq)
	}
}

func TestHistoryViewsFilterBeforePageAndCursor(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	author, err := st.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Writer", ClientType: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	id := author.Member.MemberID
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.writer.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO company_rooms(room_slug,revision,board) VALUES('general',134,'{}')`)
	for n := 1; n <= 134; n++ {
		result, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: id, Content: "Fixture"})
		if err != nil {
			t.Fatal(err)
		}
		action := "start"
		switch n {
		case 1, 3:
			action = "submit"
		case 2:
			action = "return"
		case 4:
			action = "accept"
		}
		exec(`INSERT INTO work_records(room,revision,seq,at,action,actor,author,task,department,worker) VALUES('general',?,?,'2026-12-20T00:00:00Z',?,?,'Writer','T1','D2',?)`, n, result.Message.Seq, action, id, id)
		if n == 3 {
			exec(`INSERT INTO usage_events(room_slug,revision,at,source,task,task_version,attempt,department,member_id,client_type) VALUES('general',3,1,'fixture','T1',7,2,'D2',?,'fixture')`, id)
		}
		if n%30 == 0 {
			exec(`UPDATE rooms SET auto_turns_used=0 WHERE slug='general'`)
		}
	}
	page := func(view string, before int64, limit int) domain.WorkHistory {
		t.Helper()
		h, err := st.WorkHistory(ctx, domain.HistoryQuery{Room: "general", View: view, Before: before, Limit: limit}, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if n := len(page("all", 0, 0).Records); n != 40 {
		t.Fatalf("default page = %d", n)
	}
	missing := page("missing", 0, 2)
	if len(missing.Records) != 2 || missing.Records[0].Revision != 4 || missing.Records[1].Revision != 3 || missing.Next != missing.Records[1].ID {
		t.Fatalf("first missing page = %+v", missing)
	}
	next := page("missing", missing.Next, 2)
	if len(next.Records) != 2 || next.Records[0].Revision != 2 || next.Records[1].Revision != 1 || next.Next != 0 {
		t.Fatalf("last missing page = %+v", next)
	}
	decisions := page("decisions", 0, 2)
	if len(decisions.Records) != 2 || decisions.Records[0].Revision != 4 || decisions.Records[1].Revision != 2 || decisions.Next != 0 {
		t.Fatalf("decisions = %+v", decisions)
	}
	rework := page("rework", 0, 2)
	if len(rework.Records) != 2 || rework.Records[0].Revision != 3 || rework.Records[1].Revision != 2 || rework.Next != 0 {
		t.Fatalf("rework = %+v", rework)
	}
	if _, err := st.WorkHistory(ctx, domain.HistoryQuery{View: "unknown"}, "", ""); err == nil {
		t.Fatal("unknown view returned records")
	}
}

func TestHistoryGoalAtMilestone(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tx, err := st.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	board := []byte(`{"goals":[{"version":1},{"version":2}],"jobs":[{"id":"T1","goal_version":1},{"id":"T2","goal_version":2,"supersedes":{"id":"T1"}}]}`)
	for i, c := range []struct {
		op, id, prev string
		goal         int
	}{{"revise_goal", "", "", 2}, {"cancel", "T1", "", 1}, {"intake", "T2", "T1", 2}} {
		rev := int64(i + 1)
		commit := &domain.CompanyCommit{Board: board, Revision: rev, ID: c.id, Action: []byte(`{"op":"` + c.op + `"}`)}
		if err := recordMilestone(ctx, tx, "general", domain.Member{MemberID: "director"}, commit, rev); err != nil {
			t.Fatal(err)
		}
		var goal int
		var prev string
		if err := tx.QueryRowContext(ctx, "SELECT goal,previous FROM work_records WHERE revision=?", rev).Scan(&goal, &prev); err != nil {
			t.Fatal(err)
		}
		if goal != c.goal || prev != c.prev {
			t.Fatalf("%s goal=%d previous=%s", c.op, goal, prev)
		}
	}
}
