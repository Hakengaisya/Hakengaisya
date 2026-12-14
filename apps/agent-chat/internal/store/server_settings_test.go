package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestServerLimitsFollowOverrideAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "team.db")
	st, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	name := "Studio"
	initial := 88
	server, err := st.ConfigureServer(ctx, "", domain.ServerSettings{Name: &name, MaxAutoTurns: &initial})
	if err != nil || server.MaxAutoTurns != 88 {
		t.Fatal(server, err)
	}
	set := func(limit int, scope string) {
		t.Helper()
		saved, err := st.ConfigureServer(ctx, server.ID, domain.ServerSettings{MaxAutoTurns: &limit, ApplyTo: scope})
		if err != nil || saved.MaxAutoTurns != limit || saved.Name != name {
			t.Fatalf("save: %+v %v", saved, err)
		}
	}
	verify := func(slug string, n int, follow bool) {
		t.Helper()
		room, err := st.GetRoom(ctx, slug)
		if err != nil || room.MaxAutoTurns != n || room.FollowServer != follow {
			t.Fatalf("%s got %d follow=%t, want %d follow=%t: %v", slug, room.MaxAutoTurns, room.FollowServer, n, follow, err)
		}
	}
	general, delivery := server.ID+"-general", server.ID+"-delivery"
	verify(general, 88, true)
	verify(delivery, 88, true)
	zero := 0
	if _, _, err = st.UpdateRoom(ctx, general, domain.UpdateRoomInput{MaxAutoTurns: &zero}); err != nil {
		t.Fatal(err)
	}
	verify(general, 0, false)
	set(25, "following")
	verify(general, 0, false)
	verify(delivery, 25, true)
	set(30, "new")
	verify(delivery, 25, false)
	if _, err = st.CreateRoom(ctx, domain.CreateRoomInput{Slug: "custom", ServerID: server.ID, Title: "New"}); err != nil {
		t.Fatal(err)
	}
	verify("custom", 30, true)
	keyed, _, _, err := st.EnsureChannel(ctx, domain.EnsureChannelInput{Key: "scope", ServerID: server.ID, Title: "Created by Lead"})
	if err != nil {
		t.Fatal(err)
	}
	verify(keyed, 30, true)
	if _, err = st.writer.ExecContext(ctx, "UPDATE rooms SET auto_turns_used=13,paused=1,archived=1 WHERE slug=?", delivery); err != nil {
		t.Fatal(err)
	}
	set(10, "all")
	verify("general", 50, true)
	for _, slug := range []string{delivery, general, "custom", keyed} {
		verify(slug, 10, true)
	}
	r, err := st.GetRoom(ctx, delivery)
	if err != nil || r.AutoTurnsUsed != 13 || !r.Archived || !r.Paused {
		t.Fatal("unexpected change of counter or state", err)
	}
	for _, n := range []int{-1, 1001} {
		if _, err = st.ConfigureServer(ctx, server.ID, domain.ServerSettings{MaxAutoTurns: &n, ApplyTo: "all"}); err == nil {
			t.Fatal("invalid server limit accepted")
		}
	}
	if _, err = st.ConfigureServer(domain.WithAccess(ctx, &domain.Access{Role: "lead"}), server.ID, domain.ServerSettings{MaxAutoTurns: &zero, ApplyTo: "all"}); err == nil {
		t.Fatal("member changed server limits")
	}
	if _, err = st.writer.ExecContext(ctx, `CREATE TRIGGER break_bulk BEFORE UPDATE OF max_auto_turns ON rooms WHEN NEW.slug='custom' BEGIN SELECT RAISE(ABORT,'simulated failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = st.ConfigureServer(ctx, server.ID, domain.ServerSettings{MaxAutoTurns: &zero, ApplyTo: "all"}); err == nil {
		t.Fatal("expected aborted update")
	}
	verify(general, 10, true)
	if _, err = st.writer.ExecContext(ctx, "DROP TRIGGER break_bulk"); err != nil {
		t.Fatal(err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st2, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	st = st2
	d, err := st.Directory(ctx)
	if err != nil || len(d.Servers) != 2 || d.Servers[1].MaxAutoTurns != 10 {
		t.Fatal("lost default after restart", err)
	}
	verify(general, 10, true)
	set(0, "all")
	verify(general, 0, true)
}
