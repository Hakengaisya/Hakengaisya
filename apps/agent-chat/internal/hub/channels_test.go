package hub_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

type channelHub struct {
	t   *testing.T
	svc *hub.Service
	st  *store.Store
}

func newChannelHub(t *testing.T, opts ...hub.Option) *channelHub {
	t.Helper()
	st, err := store.OpenWorkspace(context.Background(), filepath.Join(t.TempDir(), "company.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &channelHub{t, hub.NewService(st, opts...), st}
}

// grant creates or updates an invitation on the home server and returns its scoped context.
func (h *channelHub) grant(id, name, role string, channels ...string) (context.Context, *domain.Access) {
	h.t.Helper()
	ctx := context.Background()
	key, err := h.svc.SaveAccess(ctx, id, domain.Access{ServerID: "home", Role: role, Channels: channels, Name: name}, false)
	if err != nil {
		h.t.Fatal(err)
	}
	if id != "" {
		return nil, nil
	}
	a, err := h.svc.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		h.t.Fatal(err)
	}
	return domain.WithAccess(ctx, a), a
}

func (h *channelHub) member(room, id string) domain.Member {
	h.t.Helper()
	m, err := h.st.GetMember(context.Background(), room, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return m
}

func (h *channelHub) post(ctx context.Context, a *domain.Access, room, content string) domain.Message {
	h.t.Helper()
	res, err := h.svc.PostMessage(ctx, domain.PostMessageInput{Room: room, MemberID: a.Seats[room], Content: content})
	if err != nil || res.Message == nil {
		h.t.Fatalf("post in %s: %+v %v", room, res, err)
	}
	return *res.Message
}

func rooms(channels []domain.ChannelSeat) []string {
	out := make([]string, len(channels))
	for i, c := range channels {
		out[i] = c.Room
	}
	return out
}

func TestInvitationJoinBringsEveryChannelOnline(t *testing.T) {
	h := newChannelHub(t)
	ctx, coder := h.grant("", "Coder", "worker", "general", "delivery", "review")

	res, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Coder", ClientType: "codex", ConversationRef: "thread-1", MCPSessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := rooms(res.Channels); !slices.Equal(got, []string{"general", "delivery", "review"}) {
		t.Fatalf("channels after join: %v", got)
	}
	for _, room := range []string{"delivery", "review"} {
		m := h.member(room, coder.Seats[room])
		if m.Status != domain.StatusOnline || m.MCPSessionID != "s1" || m.ClientType != "codex" || m.ConversationRef != "thread-1" {
			t.Fatalf("%s seat did not come online with the client: %+v", room, m)
		}
	}

	// A channel left on its own stays out when another channel is joined again.
	if _, err = h.svc.LeaveRoom(ctx, "review", coder.Seats["review"]); err != nil {
		t.Fatal(err)
	}
	res, err = h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Coder", MCPSessionID: "s2"})
	if err != nil {
		t.Fatal(err)
	}
	if got := rooms(res.Channels); !slices.Equal(got, []string{"general", "delivery"}) {
		t.Fatalf("channels after rejoin: %v", got)
	}
	if m := h.member("review", coder.Seats["review"]); m.Status != domain.StatusOffline {
		t.Fatalf("a left channel came back online: %+v", m)
	}
	if _, err = h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "review", AgentName: "Coder"}); err != nil {
		t.Fatal(err)
	}
	if m := h.member("review", coder.Seats["review"]); m.Status != domain.StatusOnline {
		t.Fatalf("joining the left channel did not bring it back: %+v", m)
	}
}

func TestAnnouncementThreadsDoNotWakeWaiters(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	_, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{
		Slug: "notice", Title: "Notices", Channel: domain.Channel{ChannelType: "announcement"}, CommentsEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	leadCtx, lead := h.grant("", "Lead", "lead", "notice", "general")
	ctx, coder := h.grant("", "Coder", "worker", "notice", "general")
	if _, err = h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Coder"}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	post := func(kind domain.MessageKind, parent *int64) int64 {
		res, err := h.svc.PostMessage(leadCtx, domain.PostMessageInput{
			Room: "notice", MemberID: lead.Seats["notice"], Content: "@all @Coder release window", Kind: kind, ReplyToSeq: parent,
		})
		if err != nil || res.Message == nil {
			t.Fatalf("post %s: %v", kind, err)
		}
		return res.Message.Seq
	}
	limit := 1
	if _, err := h.svc.UpdateRoom(owner, "notice", domain.UpdateRoomInput{MaxAutoTurns: &limit}); err != nil {
		t.Fatal(err)
	}
	root := post(domain.KindAnnouncement, nil)
	last := post(domain.KindComment, &root)
	if room, err := h.svc.GetRoom(owner, "notice"); err != nil || room.AutoTurnsUsed != 0 {
		t.Fatalf("a publication consumed chat turns: %d, err=%v", room.AutoTurnsUsed, err)
	}
	for _, mentions := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			result, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{
				Room: "notice", MemberID: coder.Seats["notice"], OnlyMentions: mentions, TimeoutSec: 1,
				AllChannels: all, AfterSeqs: map[string]int64{"notice": 0, "general": 0},
			})
			if err != nil || !result.TimedOut || len(result.Messages) != 0 {
				t.Fatalf("mentions=%t all=%t: timedOut=%t count=%d err=%v", mentions, all, result.TimedOut, len(result.Messages), err)
			}
			if all && result.AfterSeqs["notice"] != last {
				t.Fatalf("cursor did not pass the announcement thread: %v", result.AfterSeqs)
			}
		}
	}
	sent := h.post(leadCtx, lead, "general", "@Coder start the export")
	result, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 1, OnlyMentions: true})
	if err != nil || len(result.Messages) != 1 || result.Messages[0].RoomSlug != "general" || result.Messages[0].Seq != sent.Seq {
		t.Fatalf("normal channel mention lost: %+v %v", result, err)
	}
}

func TestAllChannelWaitWatchesEveryChannel(t *testing.T) {
	h := newChannelHub(t)
	leadCtx, lead := h.grant("", "Lead", "lead", "general", "delivery")
	ctx, coder := h.grant("", "Coder", "worker", "general", "delivery")
	if _, err := h.svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	// Posted before the coder ever joined: the seat's read position still delivers it.
	sent := h.post(leadCtx, lead, "delivery", "Start the export")

	res, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 5})
	if err != nil {
		t.Fatal(err)
	}
	if res.Room != "delivery" || len(res.Messages) != 1 || res.Messages[0].Seq != sent.Seq || res.AfterSeqs["delivery"] != sent.Seq {
		t.Fatalf("unexpected all-channel result: %+v", res)
	}
	if got := rooms(res.Channels); !slices.Equal(got, []string{"delivery", "general"}) {
		t.Fatalf("watched channels: %v", got)
	}

	// With the returned cursors nothing repeats; the timeout moves each cursor to its latest seq.
	res, err = h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, AfterSeqs: res.AfterSeqs, TimeoutSec: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Room != "" || res.RoomState.Room != "" || res.LatestSeq != 0 || len(res.Channels) != 2 {
		t.Fatalf("a quiet timeout must not name a source room: %+v", res)
	}
	if !res.TimedOut || len(res.Messages) != 0 || res.AfterSeqs["delivery"] != sent.Seq {
		t.Fatalf("expected a clean timeout without repeats: %+v", res)
	}

	// While both seats listen, news in one channel leaves the other working, not idle.
	until := func(room string, want domain.MemberStatus) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for h.member(room, coder.Seats[room]).Status != want {
			if time.Now().After(deadline) {
				t.Fatalf("%s seat is not %s: %+v", room, want, h.member(room, coder.Seats[room]))
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// The timed-out wait settles both seats online first, so listening below is the new wait.
	until("general", domain.StatusOnline)
	until("delivery", domain.StatusOnline)
	woke := make(chan error, 1)
	go func() {
		_, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, AfterSeqs: res.AfterSeqs, TimeoutSec: 10})
		woke <- err
	}()
	until("general", domain.StatusListening)
	until("delivery", domain.StatusListening)
	sent = h.post(leadCtx, lead, "delivery", "Export is ready")
	if err := <-woke; err != nil {
		t.Fatal(err)
	}
	until("general", domain.StatusWorking)
	res.AfterSeqs["delivery"] = sent.Seq

	// Two channels with news: only the returned channel's cursor moves.
	h.post(leadCtx, lead, "general", "first")
	h.post(leadCtx, lead, "delivery", "second")
	cursors := res.AfterSeqs
	seen := map[string]int{}
	for range 2 {
		res, err = h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, AfterSeqs: cursors, TimeoutSec: 5})
		if err != nil || len(res.Messages) != 1 {
			t.Fatalf("expected one channel's message: %+v %v", res, err)
		}
		seen[res.Room]++
		cursors = res.AfterSeqs
	}
	if seen["general"] != 1 || seen["delivery"] != 1 {
		t.Fatalf("a channel's message was skipped or repeated: %v", seen)
	}
}

type channelWake struct {
	member domain.Member
	ctx    context.Context
}

func (h *channelHub) awaitWake(w channelWake, seq int64) {
	h.t.Helper()
	select {
	case <-w.ctx.Done():
	case <-time.After(5 * time.Second):
		h.t.Fatal("wake still running before fixture teardown")
	}
	rows, err := h.st.PendingWakes(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, row := range rows {
		if row.Room == w.member.RoomSlug && row.MemberID == w.member.MemberID && row.Seq == seq && row.State == store.WakeAttemptFinished {
			return
		}
	}
	h.t.Fatalf("missing completed wake for %s #%d: %+v", w.member.RoomSlug, seq, rows)
}

func TestFirstMentionInAnOwnerCreatedChannelTargetsTheSameSleepingClient(t *testing.T) {
	owner := context.Background()
	launches := make(chan channelWake, 4)
	h := newChannelHub(t, hub.WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		hub.WithResumeRunner(func(run context.Context, _ string, _ domain.Room, m domain.Member, _ string) (int, func() error, error) {
			launches <- channelWake{m, run}
			return 1, func() error { return nil }, nil
		}))
	defer h.svc.CloseWakeWorkers()
	_, sender := h.grant("", "Coordinator", "lead", "general")
	ctx, employee := h.grant("", "Sam", "worker", "general")
	folder := t.TempDir()
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Sam", ClientType: "codex", ConversationRef: "local-fixture", Workspace: folder, AutoWake: true, MCPSessionID: "prior"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SetStatus(ctx, "general", employee.Seats["general"], domain.StatusIdle); err != nil {
		t.Fatal(err)
	}
	r, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: "handover", Title: "Handover", AccessIDs: []string{employee.ID, sender.ID}})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := h.svc.ResolveAccess(owner, sender.Digest)
	if err != nil {
		t.Fatal(err)
	}
	caller := domain.WithAccess(owner, fresh)
	if _, err := h.svc.JoinRoom(caller, domain.JoinRoomInput{Room: r.Slug, AgentName: sender.Name, MCPSessionID: "sender"}); err != nil {
		t.Fatal(err)
	}
	current, err := h.svc.ResolveAccess(owner, employee.Digest)
	if err != nil {
		t.Fatal(err)
	}
	before := h.member(r.Slug, current.Seats[r.Slug])
	if !before.AutoWake || before.Status != domain.StatusIdle || before.MCPSessionID != "" || before.LastReadSeq != 0 || before.LastDeliveredSeq != 0 {
		t.Fatal("new seat lost its wake binding or inherited presence")
	}
	sent := h.post(caller, fresh, r.Slug, "@Sam Can you check the handoff?")
	select {
	case wake := <-launches:
		h.awaitWake(wake, sent.Seq)
		m := wake.member
		if m.MemberID != before.MemberID || m.RoomSlug != r.Slug || m.Workspace != folder || m.ConversationRef != "local-fixture" || m.ClientType != "codex" {
			t.Fatal("first mention went to the wrong seat or session")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first mention never reached the resume runner")
	}
	if h.member(r.Slug, before.MemberID).LastReadSeq >= sent.Seq {
		t.Fatal("launch marked a request as read")
	}
}

func TestAllChannelWaitLeavesConflictingBindingsUnset(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	ctx, a := h.grant("", "Operator", "worker", "general")
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: a.Name, ClientType: "codex", ConversationRef: "thread-a", Workspace: t.TempDir(), AutoWake: true}); err != nil {
		t.Fatal(err)
	}
	h.grant(a.ID, a.Name, a.Role, "general", "delivery")
	fresh, err := h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	other := "thread-b"
	if _, err = h.svc.UpdateMember(owner, "delivery", fresh.Seats["delivery"], domain.UpdateMemberInput{ConversationRef: &other}); err != nil {
		t.Fatal(err)
	}
	h.grant(a.ID, a.Name, a.Role, "general", "delivery", "review")
	fresh, err = h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if m := h.member("review", fresh.Seats["review"]); m.AutoWake || m.ClientType != "invited" {
		t.Fatal("grant picked a conversation")
	}
	if _, err = h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 1}); err != nil {
		t.Fatal(err)
	}
	if m := h.member("review", fresh.Seats["review"]); m.AutoWake || m.ClientType != "invited" {
		t.Fatal("wait picked a conversation despite conflicting bindings")
	}
}

func TestArchivedRoomsAndWorkFeedsCannotPropagateWakeBindings(t *testing.T) {
	for _, origin := range []string{"left", "offline", "archived"} {
		t.Run(origin, func(t *testing.T) {
			h := newChannelHub(t)
			owner := context.Background()
			ctx, a := h.grant("", "Employee", "lead", "delivery")
			link := domain.JoinRoomInput{Room: "delivery", AgentName: a.Name, ClientType: "codex", ConversationRef: "fixture-main", Workspace: t.TempDir(), AutoWake: true}
			if _, err := h.svc.JoinRoom(ctx, link); err != nil {
				t.Fatal(err)
			}
			feeds, err := h.svc.SetOwnFeeds(owner, "delivery", true)
			if err != nil || len(feeds) != 2 {
				t.Fatalf("create feeds: %v", err)
			}
			fresh, err := h.svc.ResolveAccess(owner, a.Digest)
			if err != nil {
				t.Fatal(err)
			}
			checkFeeds := func() {
				t.Helper()
				for _, feed := range feeds {
					m := h.member(feed.Slug, fresh.Seats[feed.Slug])
					if m.AutoWake || m.ClientType != "invited" {
						t.Fatal("automatic feed inherited a wake binding")
					}
				}
			}
			checkFeeds()
			if _, err = h.svc.JoinRoom(ctx, link); err != nil {
				t.Fatal(err)
			}
			checkFeeds()
			direct := link
			direct.Room = feeds[0].Slug
			if _, err = h.svc.JoinRoom(domain.WithAccess(owner, fresh), direct); err != nil {
				t.Fatal(err)
			}
			checkFeeds()
			// Simulate a legacy feed carrying an old binding.
			legacy := feeds[0].Slug
			if _, err = h.svc.UpdateMember(owner, legacy, fresh.Seats[legacy], domain.UpdateMemberInput{
				ClientType: &link.ClientType, ConversationRef: &link.ConversationRef, Workspace: &link.Workspace, AutoWake: &link.AutoWake,
			}); err != nil {
				t.Fatal(err)
			}
			switch origin {
			case "left":
				_, err = h.svc.LeaveRoom(ctx, link.Room, a.Seats[link.Room])
			case "offline":
				_, err = h.svc.SetStatus(ctx, link.Room, a.Seats[link.Room], domain.StatusOffline)
			case "archived":
				_, err = h.svc.UpdateRoom(owner, link.Room, domain.UpdateRoomInput{Archived: new(true)})
			}
			if err != nil {
				t.Fatal(err)
			}
			room, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: "rollout", Title: "Rollout", AccessIDs: []string{a.ID}})
			if err != nil {
				t.Fatal(err)
			}
			fresh, err = h.svc.ResolveAccess(owner, a.Digest)
			if err != nil {
				t.Fatal(err)
			}
			m := h.member(room.Slug, fresh.Seats[room.Slug])
			if m.AutoWake || m.ClientType != "invited" || m.Status != domain.StatusOffline {
				t.Fatal("retired room or feed armed the next channel")
			}
			if _, err = h.svc.JoinRoom(domain.WithAccess(owner, fresh), domain.JoinRoomInput{Room: room.Slug, AgentName: a.Name}); err != nil {
				t.Fatal(err)
			}
			if m = h.member(room.Slug, m.MemberID); m.AutoWake || m.ClientType != "invited" {
				t.Fatal("reconnect armed a retired binding")
			}
		})
	}
}

func TestMismatchedWorkspacesStayUnboundAfterJoin(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	ctx, a := h.grant("", "Member", "worker", "general", "delivery")
	in := domain.JoinRoomInput{Room: "general", AgentName: a.Name, ClientType: "codex", ConversationRef: "same", Workspace: t.TempDir(), AutoWake: true}
	if _, err := h.svc.JoinRoom(ctx, in); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if _, err := h.svc.UpdateMember(owner, "delivery", a.Seats["delivery"], domain.UpdateMemberInput{Workspace: &other}); err != nil {
		t.Fatal(err)
	}
	room, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: "new-project", Title: "New project", AccessIDs: []string{a.ID}})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := h.svc.ResolveAccess(owner, a.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if m := h.member(room.Slug, fresh.Seats[room.Slug]); m.AutoWake || m.ClientType != "invited" {
		t.Fatal("grant chose one workspace")
	}
	if _, err = h.svc.JoinRoom(ctx, in); err != nil {
		t.Fatal(err)
	}
	if m := h.member(room.Slug, fresh.Seats[room.Slug]); m.AutoWake || m.ClientType != "invited" {
		t.Fatal("rejoin chose one workspace")
	}
}

func TestCreateRoomGrantsOnlySelectedServerInvitations(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	leadCtx, lead := h.grant("", "Lead", "lead", "general")
	_, worker := h.grant("", "Employee", "worker", "general")
	_, other := h.grant("", "Other", "worker", "delivery")
	server, err := h.st.SaveServer(owner, "", "Another server")
	if err != nil {
		t.Fatal(err)
	}
	key, err := h.svc.SaveAccess(owner, "", domain.Access{Name: "Outsider", ServerID: server.ID, Role: "lead", Channels: []string{server.ID + "-general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := h.svc.ResolveAccess(owner, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	create := func(ctx context.Context, role string, ids ...string) error {
		_, err := h.svc.CreateRoom(ctx, domain.CreateRoomInput{Slug: "intake", Title: "Intake", AccessIDs: ids, Channel: domain.Channel{MinRole: role}})
		return err
	}
	if create(leadCtx, "worker", worker.ID) == nil {
		t.Fatal("an invited lead could grant access through the owner route")
	}
	for _, ids := range [][]string{{lead.ID, worker.ID}, {lead.ID, foreign.ID}, {lead.ID, "missing"}, {lead.ID, lead.ID}, {lead.ID, ""}} {
		if err := create(owner, "lead", ids...); err == nil {
			t.Fatal("invalid selection was accepted")
		}
		if _, err := h.st.GetRoom(owner, "intake"); err == nil {
			t.Fatal("the failed grant left a partial channel")
		}
	}
	if err := create(owner, "owner", lead.ID); err == nil {
		t.Fatal("private room accepted a member")
	}
	if err := create(owner, "worker", lead.ID, worker.ID); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*domain.Access{lead, worker, other, foreign} {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		mid := fresh.Seats["intake"]
		if (mid != "") != (a == lead || a == worker) {
			t.Fatalf("wrong member set for %s", a.Name)
		}
		if mid != "" {
			m := h.member("intake", mid)
			if m.Status != domain.StatusOffline || m.AutoWake || m.LastReadSeq != 0 || m.LastDeliveredSeq != 0 {
				t.Fatalf("unexpected presence or cursor for %s", a.Name)
			}
		}
		for old, seat := range a.Seats {
			if fresh.Seats[old] != seat {
				t.Fatal("changed existing channels")
			}
		}
	}
	if err := create(owner, "worker", other.ID); err == nil {
		t.Fatal("duplicate channel replaced access")
	}
	fresh, err := h.svc.ResolveAccess(owner, other.Digest)
	if err != nil || fresh.Seats["intake"] != "" {
		t.Fatal("failed create modified an existing channel")
	}
}

func TestCreateRoomSupportsAllChannelWaitWithoutClientBinding(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	ctx, worker := h.grant("", "Receiver", "worker", "general")
	_, sender := h.grant("", "Sender", "lead", "general")
	joined, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: worker.Name, MCPSessionID: "foreground"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(joined.EtiquetteHint, "all_channels=true") || !strings.Contains(joined.EtiquetteHint, "channels_changed") || strings.Contains(joined.EtiquetteHint, "wait --room") {
		t.Fatal("an invited client was directed to a single channel")
	}
	type outcome struct {
		res domain.WaitForMessagesResult
		err error
	}
	done := make(chan outcome, 1)
	wait := func(after map[string]int64) (domain.WaitForMessagesResult, error) {
		return h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, AfterSeqs: after, MCPSessionID: "foreground", TimeoutSec: 5})
	}
	go func() { r, e := wait(nil); done <- outcome{r, e} }()
	deadline := time.Now().Add(3 * time.Second)
	for h.member("general", worker.Seats["general"]).Status != domain.StatusListening {
		if time.Now().After(deadline) {
			t.Fatal("wait did not subscribe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	r, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: "new-team", Title: "New team", AccessIDs: []string{worker.ID, sender.ID}})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := h.svc.ResolveAccess(owner, sender.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.JoinRoom(domain.WithAccess(owner, fresh), domain.JoinRoomInput{Room: r.Slug, AgentName: sender.Name, MCPSessionID: "sender"}); err != nil {
		t.Fatal(err)
	}
	sent := h.post(domain.WithAccess(owner, fresh), fresh, r.Slug, "First request")
	first := <-done
	if first.err != nil || !first.res.ChannelsChanged {
		t.Fatalf("new grant did not refresh subscriptions: %+v %v", first.res, first.err)
	}
	if !slices.Equal(rooms(first.res.Channels), []string{"general", "new-team"}) || len(first.res.AfterSeqs) != 2 || first.res.AfterSeqs[r.Slug] != 0 {
		t.Fatalf("missing grant or skipped first message: %+v", first.res)
	}
	second, err := wait(first.res.AfterSeqs)
	if err != nil || second.Room != r.Slug || len(second.Messages) != 1 || second.Messages[0].Seq != sent.Seq || second.AfterSeqs[r.Slug] != sent.Seq {
		t.Fatalf("first request was lost: %+v %v", second, err)
	}
	fresh, err = h.svc.ResolveAccess(owner, worker.Digest)
	if err != nil {
		t.Fatal(err)
	}
	seat := h.member(r.Slug, fresh.Seats[r.Slug])
	if seat.AutoWake || seat.LastReadSeq != 0 || seat.LastDeliveredSeq < sent.Seq {
		t.Fatal("delivery, reading and wake are separate")
	}
}

func TestAllChannelWaitFollowsChannelGrants(t *testing.T) {
	h := newChannelHub(t)
	leadCtx, lead := h.grant("", "Lead", "lead", "general", "leads")
	ctx, coder := h.grant("", "Coder", "lead", "general")
	if _, err := h.svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Coder", ClientType: "codex", ConversationRef: "thread-7"}); err != nil {
		t.Fatal(err)
	}

	type outcome struct {
		res domain.WaitForMessagesResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 30})
		done <- outcome{res, err}
	}()
	time.Sleep(100 * time.Millisecond)
	sent := h.post(leadCtx, lead, "leads", "Planning starts here")
	h.grant(coder.ID, "Coder", "lead", "general", "leads")

	select {
	case o := <-done:
		if o.err != nil || !o.res.ChannelsChanged {
			t.Fatalf("a grant did not end the wait: %+v %v", o.res, o.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the wait did not notice the new channel")
	}

	res, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 5})
	if err != nil {
		t.Fatal(err)
	}
	if res.Room != "leads" || len(res.Messages) != 1 || res.Messages[0].Seq != sent.Seq {
		t.Fatalf("the new channel's earlier message was not delivered: %+v", res)
	}
	fresh, err := h.svc.ResolveAccess(context.Background(), coder.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if m := h.member("leads", fresh.Seats["leads"]); m.ClientType != "codex" || m.ConversationRef != "thread-7" {
		t.Fatalf("the new seat did not take the invitation's client binding: %+v", m)
	}
}

func TestAllChannelChangeDropsRetiredSeatsAndPreservesUnchangedCursors(t *testing.T) {
	h := newChannelHub(t)
	ctx, worker := h.grant("", "Reader", "worker", "general", "delivery")
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: worker.Name}); err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	type outcome struct {
		res domain.WaitForMessagesResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, e := h.svc.WaitForMessages(waitCtx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 5, AfterSeqs: map[string]int64{"general": 8, "delivery": 6}})
		done <- outcome{r, e}
	}()
	for h.member("general", worker.Seats["general"]).Status != domain.StatusListening ||
		h.member("delivery", worker.Seats["delivery"]).Status != domain.StatusListening {
		if waitCtx.Err() != nil {
			t.Fatal("wait did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.grant(worker.ID, worker.Name, "worker", "general", "review")
	o := <-done
	if o.err != nil || !o.res.ChannelsChanged || !slices.Equal(rooms(o.res.Channels), []string{"general", "review"}) ||
		len(o.res.AfterSeqs) != 2 || o.res.AfterSeqs["general"] != 8 || o.res.AfterSeqs["review"] != 0 {
		t.Fatalf("unexpected grant update: %+v %v", o.res, o.err)
	}
	if _, ok := o.res.AfterSeqs["delivery"]; ok {
		t.Fatal("retired cursor was retained")
	}
}

func TestChangingRoleEndsOnlyDetachedChannelActivity(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	feeds, err := h.svc.SetOwnFeeds(owner, "delivery", true)
	if err != nil || len(feeds) != 2 {
		t.Fatalf("linked feeds: %v", err)
	}
	ctx, worker := h.grant("", "Reader", "worker", "general", "delivery")
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "delivery", AgentName: worker.Name}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"general", "delivery"} {
		if _, err := h.svc.SetTyping(ctx, slug, worker.Seats[slug], worker.Name, false, true); err != nil {
			t.Fatal(err)
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	done := make(chan domain.WaitForMessagesResult, 1)
	go func() {
		res, err := h.svc.WaitForMessages(waitCtx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 5,
			AfterSeqs: map[string]int64{"general": 7, "delivery": 4}})
		if err != nil {
			t.Errorf("wait: %v", err)
		}
		done <- res
	}()
	for slug, mid := range worker.Seats {
		for !findMember(t, h.svc, slug, mid).ListenerActive {
			if waitCtx.Err() != nil {
				t.Fatalf("wait did not start in %s", slug)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	floor := &domain.Channel{MinRole: "lead", ChannelType: "work"}
	if _, err = h.svc.UpdateRoom(owner, "delivery", domain.UpdateRoomInput{Channel: floor, DutyGroup: new("missing")}); err == nil {
		t.Fatal("invalid group edit succeeded")
	}
	if len(h.svc.ListTyping("delivery")) != 1 || !findMember(t, h.svc, "delivery", worker.Seats["delivery"]).ListenerActive {
		t.Fatal("failed edit detached a seat")
	}
	if _, err = h.svc.UpdateRoom(owner, "delivery", domain.UpdateRoomInput{Channel: floor}); err != nil {
		t.Fatal(err)
	}
	if len(h.svc.ListTyping("delivery")) != 0 || len(h.svc.ListTyping("general")) != 1 {
		t.Error("typing state did not follow the channel grant")
	}
	res := <-done
	if !res.ChannelsChanged || !slices.Equal(rooms(res.Channels), []string{"general"}) ||
		len(res.AfterSeqs) != 1 || res.AfterSeqs["general"] != 7 {
		t.Fatalf("wrong surviving cursors: %+v", res)
	}
	for _, slug := range []string{"delivery", feeds[0].Slug, feeds[1].Slug} {
		if seat := h.member(slug, worker.Seats[slug]); !seat.Removed || seat.Status != domain.StatusOffline {
			t.Fatalf("seat still present in %s", slug)
		}
	}
}

func TestAllChannelWaitNeedsAnInvitationAndAJoinableChannel(t *testing.T) {
	h := newChannelHub(t)
	if _, err := h.svc.WaitForMessages(context.Background(), domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 1}); err == nil {
		t.Fatal("an owner wait across all channels was accepted")
	}
	ctx, coder := h.grant("", "Coder", "worker", "general")
	if _, err := h.svc.SetStatus(ctx, "general", coder.Seats["general"], domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{AllChannels: true, TimeoutSec: 1})
	if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrMemberOffline {
		t.Fatalf("a channel set offline was watched again: %v", err)
	}
}

func TestSharedConversationWakesOnceAcrossChannels(t *testing.T) {
	calls := make(chan channelWake, 4)
	release := make(chan struct{})
	h := newChannelHub(t,
		hub.WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		hub.WithResumeRunner(func(run context.Context, _ string, _ domain.Room, m domain.Member, _ string) (int, func() error, error) {
			calls <- channelWake{m, run}
			return 4242, func() error { <-release; return nil }, nil
		}),
	)
	defer h.svc.CloseWakeWorkers()
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	leadCtx, lead := h.grant("", "Lead", "lead", "general", "delivery")
	ctx, coder := h.grant("", "Coder", "worker", "general", "delivery")
	if _, err := h.svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Coder", ClientType: "codex", ConversationRef: "thread-9", AutoWake: true}); err != nil {
		t.Fatal(err)
	}
	for _, room := range []string{"general", "delivery"} {
		if _, err := h.svc.SetStatus(ctx, room, coder.Seats[room], domain.StatusIdle); err != nil {
			t.Fatal(err)
		}
	}
	sent := map[string]int64{
		"general":  h.post(leadCtx, lead, "general", "@Coder check the export").Seq,
		"delivery": h.post(leadCtx, lead, "delivery", "@Coder the export is ready").Seq,
	}
	var first channelWake
	select {
	case first = <-calls:
	case <-time.After(3 * time.Second):
		t.Fatal("the shared conversation was not woken")
	}
	select {
	case wake := <-calls:
		t.Fatalf("the conversation was resumed again for #%s while the first wake ran", wake.member.RoomSlug)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	released = true
	h.awaitWake(first, sent[first.member.RoomSlug])
	select {
	case next := <-calls:
		if next.member.RoomSlug == first.member.RoomSlug || next.member.MemberID != coder.Seats[next.member.RoomSlug] {
			t.Fatal("the second channel did not receive its own wake")
		}
		h.awaitWake(next, sent[next.member.RoomSlug])
	case <-time.After(5 * time.Second):
		t.Fatal("remaining channel was not drained after the first wake")
	}
}
