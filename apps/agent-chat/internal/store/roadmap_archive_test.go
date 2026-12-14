package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestArchiveUndoReopenAndUpgrade(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "previous.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec(schemaDDL + `INSERT INTO rooms(slug,title,created_at,updated_at) VALUES('general','General','2025-01-01','2025-01-01'),('plan','Plan','2025-01-01','2025-01-01');
 CREATE TABLE roadmap_items(id TEXT PRIMARY KEY,room_slug TEXT NOT NULL,phase TEXT NOT NULL,title TEXT NOT NULL,details TEXT NOT NULL,status TEXT NOT NULL,position INTEGER NOT NULL,updated_by TEXT NOT NULL,updated_at TEXT NOT NULL);
 INSERT INTO roadmap_items VALUES('legacy','plan','Milestone','Prior delivery','','done',1,'Editor','2025-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, _, err = st.UpdateRoom(ctx, "plan", domain.UpdateRoomInput{Channel: &domain.Channel{ChannelType: "roadmap"}}); err != nil {
		t.Fatal(err)
	}
	issue := func() context.Context {
		t.Helper()
		key, err := st.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: "Same name", Role: "lead", Channels: []string{"plan"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := st.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		return domain.WithAccess(ctx, a)
	}
	lead, other := issue(), issue()
	edit := func(who context.Context, want bool, changes ...domain.RoadmapChange) domain.RoadmapItem {
		t.Helper()
		list, err := st.UpdateRoadmap(who, "plan", "Owner", changes)
		if (err == nil) != want {
			t.Fatalf("wanted success=%t for %s, got %v", want, changes[0].Op, err)
		}
		if want {
			return list[0]
		}
		return domain.RoadmapItem{}
	}
	previous, err := st.Roadmap(ctx, "plan")
	if err != nil || len(previous) != 1 || previous[0].CompletedAt != nil || previous[0].ArchivedAt != nil {
		t.Fatal("incorrect historical date", err)
	}
	reopen := domain.RoadmapChange{Op: "reopen", ID: "legacy", Status: new("in_progress")}
	done := domain.RoadmapChange{Op: "update", ID: "legacy", Status: new("done")}
	edit(lead, false, domain.RoadmapChange{Op: "remove", ID: "legacy"})
	edit(lead, false, domain.RoadmapChange{Op: "update", ID: "legacy", Status: new("pending")})
	one := edit(lead, true, reopen)
	if one.ReworkCount != 1 || len(one.Completions) != 1 || !one.Completions[0].UnknownDate || one.Position != 1 {
		t.Fatal("legacy history lost", one)
	}
	two := edit(lead, true, done)
	if two.ArchivedAt == nil || two.CompletedAt == nil || len(two.Completions) != 2 {
		t.Fatal("missing completion", two)
	}
	undo := domain.RoadmapChange{Op: "undo", ID: "legacy", ExpectedCompletedAt: new(formatTime(*two.CompletedAt))}
	edit(other, false, undo)
	edit(ctx, false, undo)
	edit(lead, false, done)
	resumed := edit(lead, true, undo)
	if resumed.Status != "in_progress" || resumed.ReworkCount != 1 || resumed.CompletedAt != nil || len(resumed.Completions) != 1 {
		t.Fatal("wrong undo", resumed)
	}
	// Force both changes to share a wall-clock timestamp.
	fixed := time.Now().UTC()
	tx, err := st.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for n := 0; n < 2; n++ {
		if err = applyRoadmapChange(ctx, tx, "plan", "Same name", "fixture", fixed, formatTime(fixed), done); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			var stamp string
			if err = tx.QueryRowContext(ctx, "SELECT completed_at FROM roadmap_items WHERE id='legacy'").Scan(&stamp); err != nil {
				t.Fatal(err)
			}
			undo.ExpectedCompletedAt = &stamp
			if err = applyRoadmapChange(ctx, tx, "plan", "Same name", "fixture", fixed, formatTime(fixed), undo); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = applyRoadmapChange(ctx, tx, "plan", "Same name", "fixture", fixed, formatTime(fixed), undo); err == nil {
		t.Fatal("stale undo matched a new completion with the same clock reading")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	undo.ExpectedCompletedAt = new(formatTime(*two.CompletedAt))
	edit(lead, true, done)
	edit(lead, false, undo)
	oldTime := formatTime(time.Now().UTC().Add(-6 * time.Second))
	if _, err = st.writer.ExecContext(ctx, "UPDATE roadmap_items SET completed_at=? WHERE id='legacy'", oldTime); err != nil {
		t.Fatal(err)
	}
	undo.ExpectedCompletedAt = &oldTime
	edit(lead, false, undo)
	edit(lead, true, reopen)
	last := edit(lead, true, done)
	if last.ID != "legacy" || last.Position != 1 || last.ReworkCount != 2 || len(last.Completions) != 3 {
		t.Fatal("identity changed after multiple rounds", last)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	st = reopened
	list, err := st.Roadmap(ctx, "plan")
	if err != nil || len(list) != 1 || len(list[0].Completions) != 3 || list[0].ArchivedAt == nil {
		t.Fatal("restart lost archive", list, err)
	}
	export, err := st.ExportRoomMarkdown(ctx, "plan")
	if err != nil || !strings.Contains(export, "## Archived") || !strings.Contains(export, "Rework x2") || !strings.Contains(export, "legacy") {
		t.Fatal("export lost item", export, err)
	}
	if strings.Contains(export, "(unknown date) \n") {
		t.Fatal("empty author left trailing whitespace in exported history")
	}
	testInitialCompletionStamp(t, ctx, st)
}

func testInitialCompletionStamp(t *testing.T, ctx context.Context, st *Store) {
	t.Helper()
	list, err := st.UpdateRoadmap(ctx, "plan", "Owner", []domain.RoadmapChange{{Op: "add", Title: new("Already done"), Status: new("done")}})
	if err != nil {
		t.Fatal(err)
	}
	last := list[len(list)-1]
	if last.CompletedAt == nil {
		t.Fatal("missing initial completion")
	}
	checkStamp := func() {
		t.Helper()
		var stamp string
		if err := st.reader.QueryRowContext(ctx, "SELECT last_completion_stamp FROM roadmap_items WHERE id=?", last.ID).Scan(&stamp); err != nil || stamp != formatTime(*last.CompletedAt) {
			t.Fatalf("missing initial or restored stamp: %q %v", stamp, err)
		}
	}
	checkStamp()
	if _, err := st.writer.ExecContext(ctx, "UPDATE roadmap_items SET last_completion_stamp='' WHERE id=?", last.ID); err != nil {
		t.Fatal(err)
	}
	if err := migrateRoadmapColumns(ctx, st.writer); err != nil {
		t.Fatal(err)
	}
	checkStamp()
	tx, err := st.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, change := range []domain.RoadmapChange{{Op: "reopen", ID: last.ID}, {Op: "update", ID: last.ID, Status: new("done")}} {
		if err := applyRoadmapChange(ctx, tx, "plan", "Owner", "owner", *last.CompletedAt, formatTime(*last.CompletedAt), change); err != nil {
			t.Fatal(err)
		}
	}
	items, err := roadmapItems(ctx, tx, "plan")
	if err != nil {
		t.Fatal(err)
	}
	again := items[len(items)-1]
	if again.CompletedAt == nil || !again.CompletedAt.After(*last.CompletedAt) || len(again.Completions) != 2 {
		t.Fatalf("initial completion reused after reopen: %+v", again)
	}
}
