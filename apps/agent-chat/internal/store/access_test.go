package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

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
