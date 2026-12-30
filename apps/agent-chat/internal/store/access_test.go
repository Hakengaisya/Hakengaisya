package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestInvitationRosterChangesFollowCommittedSeats(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tx, err := st.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	shared, err := createSharedFeed(ctx, tx, "home", "progress")
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	feeds, err := st.SetOwnFeeds(ctx, "delivery", true)
	if err != nil || len(feeds) != 2 {
		t.Fatalf("linked feeds: %v (%d)", err, len(feeds))
	}
	progress, review := feeds[0].Room.Slug, feeds[1].Room.Slug
	in := domain.Access{ServerID: "home", Name: "Morgan", Role: "worker", Channels: []string{"general", "general"}}
	check := func(got []string, err error, want ...string) {
		t.Helper()
		slices.Sort(want)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("rosters = %v, want %v, err %v", got, want, err)
		}
	}
	key, rooms, err := st.SaveAccessWithRosters(ctx, "", in, false)
	check(rooms, err, "general", shared)
	who, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	save := func(want ...string) {
		t.Helper()
		_, rooms, err := st.SaveAccessWithRosters(ctx, who.ID, in, false)
		check(rooms, err, want...)
	}
	save()
	in.Channels = []string{"delivery", "delivery"}
	save("general", "delivery", progress, review)
	in.Name = "Avery"
	save("delivery", progress, review, shared)
	in.Role = "lead"
	save("delivery", progress, review, shared)
	position := "Editor"
	if _, _, err := st.RenameAccess(ctx, who.ID, in.Name, &position); err != nil {
		t.Fatal(err)
	}
	in.Role = "worker"
	save()
	in.Channels = []string{"general", "missing"}
	if key, rooms, err := st.SaveAccessWithRosters(ctx, who.ID, in, false); err == nil || rooms != nil || key != "" {
		t.Fatal("failed edit returned changes")
	}
	if _, rooms, err := st.SaveAccessWithRosters(domain.WithAccess(ctx, who), who.ID, in, true); err == nil || rooms != nil {
		t.Fatal("scoped edit returned changes")
	}
	_, rooms, err = st.SaveAccessWithRosters(ctx, who.ID, domain.Access{}, true)
	check(rooms, err, "delivery", progress, review, shared)
}

func TestInvitationCommitFailureReturnsNoRosterOrKey(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, err = st.writer.ExecContext(ctx, `
		CREATE TABLE delayed_check(room TEXT REFERENCES rooms(slug) DEFERRABLE INITIALLY DEFERRED);
		CREATE TRIGGER reject_commit AFTER INSERT ON workspace_seats
		BEGIN INSERT INTO delayed_check VALUES('nonexistent-room'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	in := domain.Access{ServerID: "home", Name: "Morgan", Role: "worker", Channels: []string{"general"}}
	key, rooms, err := st.SaveAccessWithRosters(ctx, "", in, false)
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") || key != "" || rooms != nil {
		t.Fatalf("expected failed commit with no key or rosters, err = %v", err)
	}
	var n int
	if err = st.writer.QueryRowContext(ctx, "SELECT count(*) FROM workspace_access").Scan(&n); err != nil || n != 0 {
		t.Fatalf("failed commit left %d invitations: %v", n, err)
	}
}

func TestConcurrentInvitationMovesReportThePriorCommittedRoom(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	invite := func(room string) domain.Access {
		return domain.Access{ServerID: "home", Name: "Morgan", Role: "worker", Channels: []string{room}}
	}
	key, err := st.SaveAccess(ctx, "", invite("general"), false)
	if err != nil {
		t.Fatal(err)
	}
	who, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	type move struct {
		to    string
		rooms []string
		err   error
	}
	start, done := make(chan struct{}), make(chan move, 2)
	for _, slug := range []string{"delivery", "review"} {
		go func() {
			<-start
			_, rooms, err := st.SaveAccessWithRosters(ctx, who.ID, invite(slug), false)
			done <- move{slug, rooms, err}
		}()
	}
	close(start)
	a, b := <-done, <-done
	if !slices.Contains(a.rooms, "general") {
		a, b = b, a
	}
	if a.err != nil || b.err != nil || len(a.rooms) != 2 || !slices.Contains(a.rooms, "general") ||
		!slices.Contains(a.rooms, a.to) || !slices.Equal(b.rooms, []string{"delivery", "review"}) {
		t.Fatalf("inconsistent invitation moves: %+v, %+v", a, b)
	}
	_, rooms, err := st.SaveAccessWithRosters(ctx, who.ID, domain.Access{}, true)
	if err != nil || !slices.Equal(rooms, []string{b.to}) {
		t.Fatalf("last move to %s, removed %v: %v", b.to, rooms, err)
	}
}

func TestRevocationRollsBackHeldSeatsAndOnlyReportsCommittedChanges(t *testing.T) {
	ctx := context.Background()
	s, err := OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	grant := domain.Access{ServerID: "home", Name: "Print", Role: "lead", Channels: []string{"general", "delivery"}}
	key, err := s.SaveAccess(ctx, "", grant, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	id := a.Seats["general"]
	if _, err = s.writer.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board)
		VALUES('general',1,json_object('director',?,'departments',json_array()))`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, `CREATE TEMP TRIGGER stop_revocation BEFORE DELETE ON workspace_access
		BEGIN SELECT RAISE(ABORT, 'rollback test'); END`); err != nil {
		t.Fatal(err)
	}
	if _, changes, err := s.SaveAccessChanges(ctx, a.ID, domain.Access{}, true); err == nil || changes != nil {
		t.Fatal("an aborted revocation returned changes")
	}
	if current, err := s.ResolveAccess(ctx, domain.KeyHash(key)); err != nil || current.Seats["general"] != id {
		t.Fatalf("rollback lost access: %v", err)
	}
	if seat, err := s.GetMember(ctx, "general", id); err != nil || seat.Removed || seat.StatusReason == domain.StatusReasonAccessRevoked {
		t.Fatalf("rollback lost the seat: %+v %v", seat, err)
	}
	grant.Channels = []string{"delivery"}
	_, changes, err := s.SaveAccessChanges(ctx, a.ID, grant, false)
	if err != nil || !slices.Equal(changes.HandoffRooms, []string{"general"}) ||
		!slices.Equal(changes.Detached, []domain.ChannelSeat{{Room: "general", MemberID: id}}) {
		t.Fatalf("unexpected edit: %+v %v", changes, err)
	}
	if current, err := s.ResolveAccess(ctx, domain.KeyHash(key)); err != nil || current.Seats["general"] != "" ||
		current.Seats["delivery"] != a.Seats["delivery"] {
		t.Fatalf("changed another grant: %v", err)
	}
}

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
