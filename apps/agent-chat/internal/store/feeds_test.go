package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestFeedSourceIdentityAndRevocation(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	invite := domain.Access{Name: "Scout", Role: "worker", ServerID: "home", Channels: []string{"general", "delivery"}}
	key, err := st.SaveAccess(ctx, "", invite, false)
	if err != nil {
		t.Fatal(err)
	}
	run := func(slug string, commit bool) []domain.FeedUpdate {
		t.Helper()
		tx, err := st.writer.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		event := &domain.CompanyCommit{ID: "T1", Revision: 1, Action: json.RawMessage(`{"op":"create"}`), Board: json.RawMessage(`{"jobs":[{"id":"T1","version":1,"title":"Export","evidence":"private"}]}`)}
		feed, err := routeWork(ctx, tx, event, &domain.Message{RoomSlug: slug, AuthorIsHuman: true, Seq: 1, CreatedAt: time.Now().UTC()})
		if err != nil {
			t.Fatal(err)
		}
		if commit {
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
		}
		return feed
	}
	first := run("delivery", false)
	if len(first) != 2 || !first[0].Room.Feed.Shared {
		t.Fatal("expected the shared pair")
	}
	if _, err = st.GetRoom(ctx, first[0].Room.Slug); err == nil {
		t.Fatal("rollback left a feed")
	}
	first, err = st.SetOwnFeeds(ctx, "delivery", true)
	if err != nil || len(first) != 2 || !first[0].Created || first[0].Room.Feed.Source != "delivery" {
		t.Fatalf("own feeds: %+v %v", first, err)
	}
	progress := first[0].Room.Slug
	if updates := run("delivery", true); len(updates) != 1 || updates[0].Room.Slug != progress {
		t.Fatalf("a channel with feeds of its own used another: %+v", updates)
	}
	if p, err := st.DeletionPreview(ctx, progress); err != nil || p.Blocked == "" {
		t.Fatalf("linked feed could be deleted: %+v %v", p, err)
	}
	if err := st.DeleteRoom(ctx, progress); err == nil {
		t.Fatal("deleted an attached work feed")
	}
	check := func(want bool) {
		t.Helper()
		a, err := st.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		if (a.Seats[progress] != "") != want {
			t.Fatalf("wrong feed visibility: %+v", a.Seats)
		}
	}
	check(true)
	before, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	leadKey, err := st.SaveAccess(ctx, "", domain.Access{Name: "Manager", Role: "lead", ServerID: "home", Channels: []string{"delivery"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	lead, err := st.ResolveAccess(ctx, domain.KeyHash(leadKey))
	if err != nil {
		t.Fatal(err)
	}
	assertGone := func(mid string) {
		t.Helper()
		roster, err := st.ListMembers(ctx, progress, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, member := range roster {
			if member.MemberID == mid {
				t.Fatal("revoked member remains in the progress roster")
			}
		}
		if _, _, _, err = st.EnsureChannel(ctx, domain.EnsureChannelInput{ServerID: "home", Key: "trial", Title: "Trial", Creator: lead.ID, Within: []string{progress}, Members: []string{mid}}); err == nil {
			t.Fatal("stale feed seat was reused")
		}
	}
	if _, err = st.SaveAccess(ctx, "", domain.Access{Name: "Guest", ServerID: "home", Role: "lead", Channels: []string{progress}}, false); err == nil {
		t.Fatal("standalone feed grant succeeded")
	}
	paused := true
	if _, _, err = st.UpdateRoom(ctx, progress, domain.UpdateRoomInput{Paused: &paused}); err != nil {
		t.Fatal(err)
	}
	if updates := run("delivery", true); len(updates) != 0 {
		t.Fatal("paused feed received a notice")
	}
	var discarded, committed AccessChanges
	patch := domain.UpdateRoomInput{Channel: &domain.Channel{MinRole: "lead", ChannelType: "work"}, DutyGroup: new("unknown")}
	if _, _, err = st.UpdateRoomWithChanges(ctx, "delivery", patch, &discarded); err == nil || len(discarded.Detached) != 0 || len(discarded.HandoffRooms) != 0 {
		t.Fatal("failed update reported detached channels")
	}
	check(true)
	patch.DutyGroup = nil
	if _, _, err = st.UpdateRoomWithChanges(ctx, "delivery", patch, &committed); err != nil {
		t.Fatal(err)
	}
	checkDetached := func(changes AccessChanges, access *domain.Access, expected ...string) {
		t.Helper()
		want := map[string]string{}
		for _, slug := range expected {
			want[slug] = access.Seats[slug]
		}
		for _, seat := range changes.Detached {
			if seat.MemberID == "" || want[seat.Room] != seat.MemberID {
				t.Fatalf("wrong detached seat: %+v", seat)
			}
			delete(want, seat.Room)
		}
		if len(want) != 0 || len(changes.HandoffRooms) != 0 {
			t.Fatalf("unexpected handoff or missing seats: %+v %+v", changes, want)
		}
	}
	checkDetached(committed, before, "delivery", progress, first[1].Room.Slug)
	check(false)
	assertGone(before.Seats[progress])
	if _, _, err = st.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Channel: &domain.Channel{MinRole: "worker", ChannelType: "work"}}); err != nil {
		t.Fatal(err)
	}
	check(false)
	archived := true
	if _, _, err = st.UpdateRoom(ctx, progress, domain.UpdateRoomInput{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.SaveAccess(ctx, before.ID, invite, false); err != nil {
		t.Fatal(err)
	}
	check(false)
	archived = false
	if _, _, err = st.UpdateRoom(ctx, progress, domain.UpdateRoomInput{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	check(true)
	restored, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	var removed AccessChanges
	if _, err = st.RemoveMemberWithChanges(ctx, "delivery", restored.Seats["delivery"], &removed); err != nil {
		t.Fatal(err)
	}
	checkDetached(removed, restored, progress, first[1].Room.Slug)
	check(false)
	assertGone(restored.Seats[progress])
	review := first[1].Room.Slug
	if members, err := st.ListMembers(ctx, review, false); err != nil || len(members) != 1 || members[0].MemberID != lead.Seats[review] {
		t.Fatalf("stale review roster: %v %v", members, err)
	}
	if _, err = st.SaveAccess(ctx, before.ID, invite, false); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err = st.DeleteRoom(ctx, "delivery"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.CreateRoom(ctx, domain.CreateRoomInput{Title: "Delivery", Slug: "delivery"}); err != nil {
		t.Fatal(err)
	}
	other := run("delivery", true)
	if other[0].Room.Slug == progress {
		t.Fatal("reused previous project's destination")
	}
	var source sql.NullString
	if err = st.reader.QueryRowContext(ctx, "SELECT source FROM company_feeds WHERE destination=?", progress).Scan(&source); err != nil || source.Valid {
		t.Fatal("old feed still references the new source", err)
	}
	check(false)
}
