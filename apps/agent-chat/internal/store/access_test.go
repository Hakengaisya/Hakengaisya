package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestNewRoomBudgetPreservesExistingLimits(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "existing.db")
	previous, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(schemaDDL, "DEFAULT 50 CHECK (max_auto_turns", "DEFAULT 12 CHECK (max_auto_turns", 1)
	legacy = strings.Replace(legacy, "    follow_server       INTEGER NOT NULL DEFAULT 1 CHECK (follow_server IN (0,1)),", "", 1)
	if _, err = previous.Exec(legacy); err != nil {
		t.Fatal(err)
	}
	if _, err = previous.Exec(`INSERT INTO rooms(slug,title,topic,join_code,created_at,updated_at) VALUES('general','Team','Original','HX4CR9','2026-01-01','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if err = previous.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.SaveServer(ctx, "", "Support"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateRoom(ctx, domain.CreateRoomInput{Slug: "extra", Title: "Delivery", Topic: "New"}); err != nil {
		t.Fatal(err)
	}
	zero := 0
	if _, err = s.CreateRoom(ctx, domain.CreateRoomInput{Slug: "custom", Title: "Custom", Topic: "Unlimited", MaxAutoTurns: &zero}); err != nil {
		t.Fatal(err)
	}
	rooms, err := s.ListRooms(ctx, true)
	if err != nil || len(rooms) != 8 {
		t.Fatalf("expected 8 rooms: %v, %v", len(rooms), err)
	}
	for _, r := range rooms {
		want := 50
		if r.Slug == "general" {
			if r.FollowServer {
				t.Fatal("legacy channel changed to inherited limits")
			}
			want = 12
		}
		if r.Slug == "custom" {
			want = 0
		}
		if r.MaxAutoTurns != want {
			t.Fatalf("%s: got %d, want %d", r.Slug, r.MaxAutoTurns, want)
		}
	}
}

func TestWorkspaceUpgradeAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "previous.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec(schemaDDL); err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`INSERT INTO rooms(slug,title,topic,join_code,created_at,updated_at) VALUES('general','Original team','Keep topic','HX4BR9','2026-01-01','2026-01-01')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	rooms, err := s.ListRooms(ctx, true)
	if err != nil || len(rooms) != 1 || rooms[0].Title != "Original team" || rooms[0].JoinCode != "HX4BR9" || rooms[0].ServerID != "home" || rooms[0].ChannelType != "discussion" {
		t.Fatalf("migration changed room: %v %v", rooms, err)
	}
	server, err := s.SaveServer(ctx, "", "Operations")
	if err != nil {
		t.Fatal(err)
	}
	slug := server.ID + "-delivery"
	key, err := s.SaveAccess(ctx, "", domain.Access{ServerID: server.ID, Role: "worker", Channels: []string{slug}, Name: "Sam"}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	same, err := after.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil || same.Seats[slug] == "" || same.Seats[slug] != a.Seats[slug] {
		t.Fatalf("seat did not persist: %v", err)
	}
	filtered, err := after.ListRooms(domain.WithAccess(ctx, same), true)
	if err != nil || len(filtered) != 1 || filtered[0].Slug != slug || filtered[0].JoinCode != "" {
		t.Fatalf("scope changed: %v", filtered)
	}
}

// Rebinding a seat that holds a board position must surface as SEAT_IN_USE, so callers can
// fall back to joining without the new binding instead of failing with an internal error.
func TestBoardSeatRebindReportsSeatInUse(t *testing.T) {
	ctx := context.Background()
	s, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "board.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	key, err := s.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "lead", Channels: []string{"general"}, Name: "Lee"}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	seat := a.Seats["general"]
	if _, err = s.writer.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board) VALUES('general',1,?)`, `{"director":"`+seat+`","departments":[]}`); err != nil {
		t.Fatal(err)
	}
	scoped := domain.WithAccess(ctx, a)
	_, err = s.JoinRoom(scoped, domain.JoinRoomInput{Room: "general", MemberID: seat, AgentName: "Lee", ClientType: "codex", ConversationRef: "thread-a", Force: true})
	if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrSeatInUse {
		t.Fatalf("rebinding a board seat returned %v, want SEAT_IN_USE", err)
	}
	if _, err = s.JoinRoom(scoped, domain.JoinRoomInput{Room: "general", MemberID: seat, AgentName: "Lee", Force: true}); err != nil {
		t.Fatalf("joining without a new binding failed: %v", err)
	}
}
