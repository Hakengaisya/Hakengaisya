package hub_test

import (
	"context"
	"path/filepath"
	"slices"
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
	calls := make(chan string, 4)
	release := make(chan struct{})
	h := newChannelHub(t,
		hub.WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		hub.WithResumeRunner(func(_ context.Context, _ string, room domain.Room, _ domain.Member, _ string) (int, func() error, error) {
			calls <- room.Slug
			return 4242, func() error { <-release; return nil }, nil
		}),
	)
	defer close(release)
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
	h.post(leadCtx, lead, "general", "@Coder check the export")
	h.post(leadCtx, lead, "delivery", "@Coder the export is ready")

	select {
	case <-calls:
	case <-time.After(3 * time.Second):
		t.Fatal("the shared conversation was not woken")
	}
	select {
	case room := <-calls:
		t.Fatalf("the conversation was resumed again for #%s while the first wake ran", room)
	case <-time.After(300 * time.Millisecond):
	}
}
