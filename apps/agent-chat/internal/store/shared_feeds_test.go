package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type feedFixture struct {
	t  *testing.T
	st *Store
}

func newFeedFixture(t *testing.T) feedFixture {
	t.Helper()
	st, err := OpenWorkspace(context.Background(), filepath.Join(t.TempDir(), "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return feedFixture{t, st}
}

func (f feedFixture) invite(server, role string, channels ...string) (string, *domain.Access) {
	f.t.Helper()
	key, err := f.st.SaveAccess(context.Background(), "", domain.Access{Name: role + " " + channels[0], Role: role, ServerID: server, Channels: channels}, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return key, f.scope(key)
}

func (f feedFixture) scope(key string) *domain.Access {
	f.t.Helper()
	a, err := f.st.ResolveAccess(context.Background(), domain.KeyHash(key))
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

// work commits one task registration from the owner in the channel and returns its feed updates.
func (f feedFixture) work(slug string) []domain.FeedUpdate {
	f.t.Helper()
	ctx := context.Background()
	tx, err := f.st.writer.BeginTx(ctx, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback()
	event := &domain.CompanyCommit{ID: "T1", Revision: 1, Action: json.RawMessage(`{"op":"create"}`), Board: json.RawMessage(`{"jobs":[{"id":"T1","version":1,"title":"Export"}]}`)}
	updates, err := routeWork(ctx, tx, event, &domain.Message{RoomSlug: slug, AuthorIsHuman: true, Seq: 1, CreatedAt: time.Now().UTC()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	return updates
}

func TestWorkFeedsRemainReadableWithoutAcceptingManualContent(t *testing.T) {
	f := newFeedFixture(t)
	ctx := context.Background()
	key, _ := f.invite("home", "lead", "general", "review")
	shared := f.work("general")
	project, err := f.st.SetOwnFeeds(ctx, "general", true)
	if err != nil {
		t.Fatal(err)
	}
	f.work("general")
	grant := f.scope(key)
	deny := func(err error) {
		t.Helper()
		if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrPermissionDenied {
			t.Fatalf("expected read-only feed: %v", err)
		}
	}
	for _, update := range append(shared, project...) {
		room, err := f.st.GetRoom(ctx, update.Room.Slug)
		if err != nil {
			t.Fatal(err)
		}
		id := grant.Seats[room.Slug]
		if id == "" || !grant.Allows(room) || grant.CanWrite(room) || grant.Writable[room.Slug] {
			t.Fatalf("unexpected feed access: %s", room.Slug)
		}
		_, _, _, err = f.st.PostMessage(ctx, domain.PostMessageInput{Room: room.Slug, MemberID: id, Content: "manual"})
		deny(err)
		_, _, _, _, err = f.st.CreateQuestion(ctx, domain.AskUserInput{Room: room.Slug, MemberID: id, Title: "Question", Questions: []domain.QuestionItemInput{{Kind: "open", Prompt: "Ready?"}}})
		deny(err)
		_, err = f.st.SetMessageDecision(ctx, room.Slug, 1, true, nil, nil)
		deny(err)
		_, err = f.st.EditMessage(ctx, domain.EditMessageInput{Room: room.Slug, MemberID: id, Seq: 1, Content: "edit"})
		deny(err)
		_, err = f.st.RecallMessage(ctx, domain.RecallMessageInput{Room: room.Slug, MemberID: id, Seq: 1})
		deny(err)
		after, err := f.st.GetRoom(ctx, room.Slug)
		if err != nil || after.LatestSeq != room.LatestSeq || after.AutoTurnsUsed != room.AutoTurnsUsed {
			t.Fatalf("unexpected feed change: %v", err)
		}
	}
	if !grant.Writable["review"] {
		t.Fatal("ordinary review channel became read only")
	}
}

func TestWorkUpdatesShareOnePairPerServer(t *testing.T) {
	f := newFeedFixture(t)
	ctx := context.Background()
	other, err := f.st.SaveServer(ctx, "", "Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	wideKey, _ := f.invite("home", "worker", "general", "delivery")
	leadKey, lead := f.invite("home", "lead", "delivery")
	awayKey, _ := f.invite(other.ID, "lead", other.ID+"-general")

	first := f.work("general")
	if len(first) != 2 || !first[0].Created || !first[1].Created || first[0].Message == nil || first[1].Message != nil {
		t.Fatalf("first task did not open the shared pair: %+v", first)
	}
	progress, review := first[0].Room, first[1].Room
	if !progress.Feed.Shared || progress.Feed.Source != "" || progress.ServerID != "home" || progress.ChannelType != "announcement" || review.ChannelType != "review" {
		t.Fatalf("shared feeds: %+v %+v", progress, review)
	}
	// Another channel and a lead-only one report to the same pair without opening more.
	for _, slug := range []string{"delivery", "leads"} {
		if again := f.work(slug); len(again) != 1 || again[0].Created || again[0].Room.Slug != progress.Slug {
			t.Fatalf("%s did not reuse the shared pair: %+v", slug, again)
		}
	}
	seated := func(key string, slug string) bool { return f.scope(key).Seats[slug] != "" }
	// Every invitation of the server reads the pair, whatever channels it holds; no other server does.
	if !seated(wideKey, progress.Slug) || !seated(leadKey, progress.Slug) || !seated(leadKey, review.Slug) || seated(awayKey, progress.Slug) {
		t.Fatal("shared pair is not seated per server")
	}
	lateKey, late := f.invite("home", "worker", "general")
	if !seated(lateKey, progress.Slug) || !seated(lateKey, review.Slug) {
		t.Fatal("a later invitation missed the shared pair")
	}
	// Sharing the pair is no ground for a Lead to seat someone in a new channel.
	if _, _, _, err = f.st.EnsureChannel(ctx, domain.EnsureChannelInput{ServerID: "home", Key: "trial", Title: "Trial", Creator: lead.ID, Within: []string{progress.Slug}, Members: []string{late.Seats[progress.Slug]}}); err == nil {
		t.Fatal("the shared pair let a Lead seat a stranger")
	}

	// A channel may take feeds of its own and fold them back.
	if _, err = f.st.SetOwnFeeds(domain.WithAccess(ctx, f.scope(wideKey)), "delivery", true); err == nil {
		t.Fatal("a worker changed the Work feeds")
	}
	if _, err = f.st.SetOwnFeeds(domain.WithAccess(ctx, lead), "general", true); err == nil {
		t.Fatal("a Lead changed the feeds of a channel it is not in")
	}
	own, err := f.st.SetOwnFeeds(domain.WithAccess(ctx, lead), "delivery", true)
	if err != nil || len(own) != 2 || !own[0].Created || own[0].Room.Feed.Source != "delivery" || own[0].Room.Feed.Shared {
		t.Fatalf("own feeds: %+v %v", own, err)
	}
	if got := f.work("delivery"); len(got) != 1 || got[0].Room.Slug != own[0].Room.Slug {
		t.Fatalf("delivery did not use its own feed: %+v", got)
	}
	if got := f.work("general"); len(got) != 1 || got[0].Room.Slug != progress.Slug {
		t.Fatalf("general left the shared pair: %+v", got)
	}
	if !seated(wideKey, own[0].Room.Slug) || seated(lateKey, own[0].Room.Slug) {
		t.Fatal("a channel's own feed is not limited to its members")
	}
	folded, err := f.st.SetOwnFeeds(domain.WithAccess(ctx, lead), "delivery", false)
	if err != nil || len(folded) != 2 || !folded[0].Room.Archived || folded[0].Room.Slug != own[0].Room.Slug {
		t.Fatalf("fold back: %+v %v", folded, err)
	}
	if again, err := f.st.SetOwnFeeds(ctx, "delivery", false); err != nil || len(again) != 0 {
		t.Fatalf("folding twice changed something: %+v %v", again, err)
	}
	if got := f.work("delivery"); len(got) != 1 || got[0].Room.Slug != progress.Slug {
		t.Fatalf("folded channel did not return to the shared pair: %+v", got)
	}
	restored, err := f.st.SetOwnFeeds(ctx, "delivery", true)
	if err != nil || len(restored) != 2 || restored[0].Created || restored[0].Room.Slug != own[0].Room.Slug || restored[0].Room.Archived || !seated(wideKey, own[0].Room.Slug) {
		t.Fatalf("own feeds were not restored: %+v %v", restored, err)
	}
	if _, err = f.st.SetOwnFeeds(ctx, progress.Slug, true); err == nil {
		t.Fatal("a feed took feeds of its own")
	}

	// The owner silences the shared pair by archiving it; restoring seats whoever joined meanwhile.
	archived := true
	if _, _, err = f.st.UpdateRoom(ctx, progress.Slug, domain.UpdateRoomInput{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	if got := f.work("general"); len(got) != 0 {
		t.Fatalf("an archived shared feed took an update or was replaced: %+v", got)
	}
	newKey, _ := f.invite("home", "worker", "delivery")
	if seated(newKey, progress.Slug) || !seated(newKey, review.Slug) {
		t.Fatal("an invitation was seated in the archived feed, or missed the live one")
	}
	archived = false
	if _, _, err = f.st.UpdateRoom(ctx, progress.Slug, domain.UpdateRoomInput{Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	if !seated(newKey, progress.Slug) {
		t.Fatal("restoring the shared feed did not seat the newer invitation")
	}
	// Revoking an invitation takes its shared seats with it.
	revoked := f.scope(newKey)
	if _, err = f.st.SaveAccess(ctx, revoked.ID, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	if roster, err := f.st.ListMembers(ctx, progress.Slug, false); err != nil {
		t.Fatal(err)
	} else {
		for _, m := range roster {
			if m.MemberID == revoked.Seats[progress.Slug] {
				t.Fatal("a revoked invitation stayed in the shared feed")
			}
		}
	}
}

func TestLeadArchivesChannelsOnlyWhenAGroupAllowsIt(t *testing.T) {
	f := newFeedFixture(t)
	ctx := context.Background()
	_, lead := f.invite("home", "lead", "general", "delivery")
	_, outsider := f.invite("home", "lead", "general")
	_, worker := f.invite("home", "worker", "general", "delivery")
	leadCtx := domain.WithAccess(ctx, lead)
	yes, no := true, false
	archive := func(c context.Context, slug string, in domain.UpdateRoomInput) error {
		_, _, err := f.st.UpdateRoom(c, slug, in)
		return err
	}
	if err := archive(leadCtx, "delivery", domain.UpdateRoomInput{Archived: &yes}); err == nil {
		t.Fatal("a Lead archived a channel without a group that allows it")
	}
	group, err := f.st.SaveGroup(ctx, "", domain.AccessGroup{Tag: domain.Tag{Name: "Stewards"}, ServerID: "home", ArchiveChannels: true, AccessIDs: []string{lead.ID, outsider.ID, worker.ID}}, false)
	if err != nil || !group.ArchiveChannels {
		t.Fatalf("group: %+v %v", group, err)
	}
	if groups, err := f.st.InvitationGroups(leadCtx); err != nil || len(groups) != 1 || !groups[0].ArchiveChannels {
		t.Fatalf("the Lead cannot see the switch: %+v %v", groups, err)
	}
	title := "Renamed"
	for name, refused := range map[string]error{
		"other fields":       archive(leadCtx, "delivery", domain.UpdateRoomInput{Archived: &yes, Title: &title}),
		"no archive at all":  archive(leadCtx, "delivery", domain.UpdateRoomInput{Paused: &yes}),
		"default channel":    archive(leadCtx, "general", domain.UpdateRoomInput{Archived: &yes}),
		"not seated":         archive(domain.WithAccess(ctx, outsider), "delivery", domain.UpdateRoomInput{Archived: &yes}),
		"worker in a group":  archive(domain.WithAccess(ctx, worker), "delivery", domain.UpdateRoomInput{Archived: &yes}),
		"channel elsewhere":  archive(leadCtx, "leads", domain.UpdateRoomInput{Archived: &yes}),
		"unknown invitation": archive(domain.WithAccess(ctx, &domain.Access{ID: "access_none", ServerID: "home", Role: "lead"}), "delivery", domain.UpdateRoomInput{Archived: &yes}),
	} {
		if refused == nil {
			t.Fatalf("%s: the archive went through", name)
		}
	}
	feeds := f.work("delivery")
	if err := archive(leadCtx, feeds[0].Room.Slug, domain.UpdateRoomInput{Archived: &yes}); err == nil {
		t.Fatal("a Lead archived a Work feed")
	}
	if _, err = f.st.writer.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board) VALUES('delivery',1,'{"jobs":[{"id":"T1","state":"working"},{"id":"T2","state":"accepted"}]}')`); err != nil {
		t.Fatal(err)
	}
	if err := archive(leadCtx, "delivery", domain.UpdateRoomInput{Archived: &yes}); err == nil {
		t.Fatal("a channel with a task in flight was archived")
	}
	if _, err = f.st.writer.ExecContext(ctx, `UPDATE company_rooms SET board='{"jobs":[{"id":"T1","state":"cancelled"},{"id":"T2","state":"accepted"}]}' WHERE room_slug='delivery'`); err != nil {
		t.Fatal(err)
	}
	if err := archive(leadCtx, "delivery", domain.UpdateRoomInput{Archived: &yes}); err != nil {
		t.Fatalf("allowed archive: %v", err)
	}
	if room, err := f.st.GetRoom(ctx, "delivery"); err != nil || !room.Archived {
		t.Fatalf("channel not archived: %+v %v", room, err)
	}
	// The archived channel left the Lead's visible seats, and it can still bring it back.
	if err := archive(leadCtx, "delivery", domain.UpdateRoomInput{Archived: &no}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	group.ArchiveChannels = false
	if _, err = f.st.SaveGroup(ctx, group.ID, group, false); err != nil {
		t.Fatal(err)
	}
	if err := archive(leadCtx, "delivery", domain.UpdateRoomInput{Archived: &yes}); err == nil {
		t.Fatal("the switch stayed on after the owner turned it off")
	}
}

func TestFoldLegacyWorkFeeds(t *testing.T) {
	for _, mode := range []string{"announcement", "roadmap", "archived"} {
		t.Run(mode, func(t *testing.T) {
			f := newFeedFixture(t)
			ctx := context.Background()
			leadKey, lead := f.invite("home", "lead", "delivery")
			_, worker := f.invite("home", "worker", "delivery")
			_, other := f.invite("home", "lead", "general")
			before := f.work("general")
			pair, err := f.st.SetOwnFeeds(ctx, "delivery", true)
			if err != nil || len(pair) != 2 {
				t.Fatal(err)
			}
			notice := f.work("delivery")
			if len(notice) != 1 || notice[0].Message == nil {
				t.Fatal("missing original notice")
			}
			if mode == "archived" {
				_, _, err = f.st.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Archived: new(true)})
			} else {
				_, _, err = f.st.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Channel: &domain.Channel{ChannelType: mode, MinRole: "worker"}})
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.st.SetOwnFeeds(ctx, "delivery", true); err == nil {
				t.Fatal("split allowed on a legacy source")
			}
			for _, a := range []*domain.Access{other, worker} {
				if _, err = f.st.SetOwnFeeds(domain.WithAccess(ctx, a), "delivery", false); err == nil {
					t.Fatal("unauthorized fold")
				}
			}
			caller := domain.WithAccess(ctx, f.scope(leadKey))
			if mode == "archived" {
				if _, err = f.st.SetOwnFeeds(domain.WithAccess(ctx, lead), "delivery", false); err == nil {
					t.Fatal("stale Lead changed an archived channel")
				}
				caller = ctx
			}
			changed, err := f.st.SetOwnFeeds(caller, "delivery", false)
			if err != nil || len(changed) != 2 {
				t.Fatalf("could not fold legacy feeds: %+v %v", changed, err)
			}
			for _, change := range changed {
				if !change.Room.Archived || change.Created || change.Room.Feed.Shared || change.Room.Feed.Source != "delivery" {
					t.Fatal("changed wrong destination")
				}
			}
			if again, err := f.st.SetOwnFeeds(caller, "delivery", false); err != nil || len(again) > 0 {
				t.Fatal("retry was not idempotent", err)
			}
			if _, err = f.st.SetOwnFeeds(ctx, "delivery", true); err == nil {
				t.Fatal("legacy feeds were reopened")
			}
			for _, channel := range before {
				got, err := f.st.GetRoom(ctx, channel.Room.Slug)
				if err != nil || got.Archived || got.LatestSeq != channel.Room.LatestSeq {
					t.Fatal("shared feed changed")
				}
			}
			var content string
			msg := notice[0].Message
			if err = f.st.reader.QueryRowContext(ctx, "SELECT content FROM messages WHERE room_slug=? AND seq=?", msg.RoomSlug, msg.Seq).Scan(&content); err != nil || content != msg.Content {
				t.Fatal("history changed", err)
			}
			room, err := f.st.GetRoom(ctx, "delivery")
			if err != nil || room.Archived != (mode == "archived") || mode != "archived" && room.ChannelType != mode {
				t.Fatal("source changed")
			}
		})
	}
}
