package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestTopologySourcesRespectMessageIdentityAndChecklistRound(t *testing.T) {
	ctx := context.Background()
	s, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "topology.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	author, err := s.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Morgan", ClientType: "codex", Role: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	msg, room, _, err := s.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: author.Member.MemberID, Content: "Request details"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.CreateRoom(ctx, domain.CreateRoomInput{Slug: "checklist", Title: "Private list", Channel: domain.Channel{ChannelType: "roadmap", MinRole: "lead"}})
	if err != nil {
		t.Fatal(err)
	}
	title := "Check release"
	items, err := s.UpdateRoadmap(ctx, list.Slug, "Owner", []domain.RoadmapChange{{Op: "add", Title: &title}})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := s.writer.ExecContext(ctx, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	m := msg.Message
	board := fmt.Sprintf(`{"jobs":[
		{"id":"T1","message_source":{"id":%d,"seq":%d,"created_at":%q}},
		{"id":"T2","message_source":{"id":%d,"seq":%d,"created_at":"old"}}]}`, m.ID, m.Seq, formatTime(m.CreatedAt), m.ID, m.Seq)
	exec("INSERT INTO company_rooms(room_slug,revision,board) VALUES('general',7,?)", board)
	exec("INSERT INTO roadmap_task_links(room_slug,item_id,task_room,task_id,created_at) VALUES('checklist',?,'general','T1','now')", items[0].ID)
	rows := []domain.TopologyTask{{ID: "T1"}, {ID: "T2"}}
	check := func(viewer context.Context, revision int64, seq int64, link bool) {
		t.Helper()
		if err := s.AttachTopologySources(viewer, room, revision, rows); err != nil {
			t.Fatal(err)
		}
		ref := rows[0].Checklist
		if rows[0].MessageSeq != seq || rows[0].MessageChanged || (ref != nil) != link ||
			ref != nil && (ref.Room != list.Slug || ref.Item != items[0].ID) ||
			rows[1].MessageSeq != 0 || rows[1].Checklist != nil {
			t.Fatalf("unexpected task sources: %+v", rows)
		}
	}
	check(ctx, 7, m.Seq, true)
	a := &domain.Access{ServerID: "home", Role: "worker", Seats: map[string]string{"general": "member", "checklist": "member"}}
	scoped := domain.WithAccess(ctx, a)
	check(scoped, 7, m.Seq, false)
	a.Role = "lead"
	check(scoped, 7, m.Seq, true)
	delete(a.Seats, "checklist")
	check(scoped, 7, m.Seq, false)
	delete(a.Seats, "general")
	check(scoped, 7, 0, false)
	check(ctx, 6, 0, false)
	exec("UPDATE rooms SET archived=1 WHERE slug='checklist'")
	check(ctx, 7, m.Seq, false)
	exec("UPDATE rooms SET archived=0 WHERE slug='checklist'")
	exec("UPDATE messages SET timeline_hidden=1 WHERE id=?", m.ID)
	check(ctx, 7, 0, true)
	exec("UPDATE messages SET timeline_hidden=0, history_cleared=1 WHERE id=?", m.ID)
	check(ctx, 7, 0, true)
	exec("UPDATE roadmap_items SET rework_count=1 WHERE id=?", items[0].ID)
	check(ctx, 7, 0, false)
}
