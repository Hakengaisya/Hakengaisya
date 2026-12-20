package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestMoveRepairsLegacySlotsAndPreservesArchive(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, slug := range []string{"plan", "todo"} {
		if _, err := st.CreateRoom(ctx, domain.CreateRoomInput{Slug: slug, Title: slug, Channel: domain.Channel{ChannelType: "roadmap"}}); err != nil {
			t.Fatal(err)
		}
	}
	_, err = st.writer.ExecContext(ctx, `INSERT INTO roadmap_items(id,room_slug,phase,title,status,position,updated_at)
	VALUES ('b','plan','','Second','pending',0,'2026-01-01T00:00:00Z'),
	('a','plan','','First','pending',0,'2026-01-01T00:00:00Z'),
	('c','plan','General','Named group','pending',2,'2026-01-01T00:00:00Z'),
	('d','plan','Archive','History','done',2,'2026-01-01T00:00:00Z'),
	('e','plan','General','Another','pending',2,'2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	read := func() []domain.RoadmapItem {
		t.Helper()
		items, err := st.Roadmap(ctx, "plan")
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	before := read()
	if before[0].ID != "a" || before[1].ID != "b" || before[3].ID != "d" {
		t.Fatal("unstable legacy order")
	}
	stamp := before[0].UpdatedAt.Format(time.RFC3339Nano)
	move := domain.RoadmapChange{Op: "move", ID: "a", ExpectedOrder: []string{"a", "b", "c", "e"}, Phase: new(""), BeforeID: new("b"), ExpectedUpdatedAt: &stamp}
	edit := func(c domain.RoadmapChange) []domain.RoadmapItem {
		t.Helper()
		items, err := st.UpdateRoadmap(ctx, "plan", "Owner", []domain.RoadmapChange{c})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	if !reflect.DeepEqual(edit(move), before) {
		t.Fatal("a no-op changed stored positions")
	}
	route := domain.RoadmapChange{Op: "route", ID: "a", TargetRoom: "todo", Title: new("Check copy"), Details: new("Read the proof"), Acceptance: "No errors", ExpectedUpdatedAt: &stamp}
	edit(route)
	check := func(changed bool) {
		t.Helper()
		target, err := st.Roadmap(ctx, "todo")
		if err != nil {
			t.Fatal(err)
		}
		if err = st.AttachRoadmapRoutes(ctx, "todo", target); err != nil {
			t.Fatal(err)
		}
		if len(target) != 1 || target[0].Source == nil || target[0].Source.SourceChanged != changed {
			t.Fatalf("bad source: %+v", target)
		}
	}
	move.BeforeID = new("")
	after := edit(move)
	for i, id := range []string{"b", "d", "a", "c", "e"} {
		if after[i].ID != id || after[i].Position != i+1 {
			t.Fatalf("slot %d: %+v", i, after[i])
		}
	}
	if !reflect.DeepEqual(after[1], before[3]) || after[2].Phase != "" || after[3].Phase != "General" || after[2].UpdatedAt != before[0].UpdatedAt {
		t.Fatal("changed source or archive")
	}
	check(false)
	edit(route)
	check(false)
	move.ExpectedOrder = []string{"b", "a", "c", "e"}
	move.Phase = new("General")
	move.BeforeID = new("c")
	edit(move)
	check(true)
	if _, err := st.UpdateRoadmap(ctx, "plan", "Owner", []domain.RoadmapChange{move}); err == nil {
		t.Fatal("same ID order allowed an old source stamp")
	}
	reopened := edit(domain.RoadmapChange{Op: "reopen", ID: "d"})
	if reopened[1].ID != "d" || reopened[1].ReworkCount != 1 || reopened[1].Position != 2 {
		t.Fatal("archive lost its position")
	}
}
