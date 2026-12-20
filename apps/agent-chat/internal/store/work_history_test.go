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
