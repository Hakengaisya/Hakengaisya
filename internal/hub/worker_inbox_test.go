package hub

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestWorkerInboxDeliveryAndIsolation(t *testing.T) {
	ctx := context.Background()
	s, m := workerFixture(t, filepath.Join(t.TempDir(), "room.db"))
	s.wakeDebounce = time.Hour
	post := func(content string) {
		t.Helper()
		res, err := s.PostHumanMessage(ctx, m.RoomSlug, "Human", content, domain.KindChat, nil, nil, "", "", nil)
		if err != nil || !res.Posted {
			t.Fatalf("post: %v", err)
		}
	}
	post("@Reviewer ping")
	post("@SomeoneElse do not include this")
	post("@Reviewer pong")
	data, err := s.workerInbox(ctx, m, 3)
	if err != nil || !strings.Contains(data, "ping") || !strings.Contains(data, "pong") || strings.Contains(data, "do not include") {
		t.Fatalf("unexpected worker input %q %v", data, err)
	}
	for _, bad := range []string{`{}`, `{"seq":4,"reply":"wrong"}`, `{"seq":3}`, "not json"} {
		if err := s.deliverWorkerReply(ctx, m, 3, bad); err == nil {
			t.Fatalf("accepted malformed reply: %q", bad)
		}
	}
	post("@Reviewer later")
	answer := `{"seq":3,"reply":"received"}`
	for range 2 {
		if err := s.deliverWorkerReply(ctx, m, 3, answer); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.store.ReadMessages(ctx, domain.ReadMessagesInput{Room: m.RoomSlug, AfterSeq: 3})
	if err != nil || len(res.Messages) != 2 {
		t.Fatalf("unexpected duplicate or lost reply: %+v %v", res, err)
	}
	reply := res.Messages[1]
	if reply.MemberID != m.MemberID || reply.ReplyToSeq == nil || *reply.ReplyToSeq != 3 || reply.Content != "received" {
		t.Fatal(reply)
	}
	pending, err := s.store.PendingWakes(ctx)
	if err != nil || len(pending) != 1 || pending[0].Seq != 4 {
		t.Fatalf("later trigger lost: %v %v", pending, err)
	}
	if err := s.deliverWorkerReply(ctx, m, 4, `{"seq":4,"reply":""}`); err != nil {
		t.Fatal(err)
	}
	if pending, err = s.store.PendingWakes(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("handled trigger remains: %v %v", pending, err)
	}
}

func TestWorkerRebindAndOfflineDiscardStaleWork(t *testing.T) {
	ctx := context.Background()
	s, m := workerFixture(t, filepath.Join(t.TempDir(), "room.db"))
	s.wakeDebounce = time.Hour
	if err := s.store.BindWorkerThread(ctx, m, "worker-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PostHumanMessage(ctx, m.RoomSlug, "Human", "@Reviewer before", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatal(err)
	}
	other := "new-binding"
	next, err := s.UpdateMember(ctx, m.RoomSlug, m.MemberID, domain.UpdateMemberInput{ConversationRef: &other})
	if err != nil {
		t.Fatal(err)
	}
	if id, err := s.store.WorkerThread(ctx, next); err != nil || id != "" {
		t.Fatalf("old binding survived: %q %v", id, err)
	}
	if err := s.store.BindWorkerThread(ctx, m, "stale"); err == nil {
		t.Fatal("stale worker acquired binding")
	}
	if err := s.deliverWorkerReply(ctx, m, 1, `{"seq":1,"reply":"stale"}`); err == nil {
		t.Fatal("stale reply sent")
	}
	if err := s.deliverWorkerReply(ctx, m, 1, `{"seq":1,"reply":""}`); err == nil {
		t.Fatal("stale worker acknowledged a replacement member's inbox")
	}
	if p, err := s.store.PendingWakes(ctx); err != nil || len(p) != 0 {
		t.Fatalf("stale trigger survived: %v %v", p, err)
	}
	if _, err = s.PostHumanMessage(ctx, m.RoomSlug, "Human", "@Reviewer pending", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetStatus(ctx, m.RoomSlug, m.MemberID, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PostHumanMessage(ctx, m.RoomSlug, "Human", "@Reviewer offline", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if p, err := s.store.PendingWakes(ctx); err != nil || len(p) != 0 {
		t.Fatalf("offline wake: %v %v", p, err)
	}
	if err = s.deliverWorkerReply(ctx, next, 2, `{"seq":2,"reply":"late"}`); err == nil {
		t.Fatal("offline reply sent")
	}
}

func TestWorkerInboxSkipsPassMessages(t *testing.T) {
	ctx := context.Background()
	s, m := workerFixture(t, filepath.Join(t.TempDir(), "pass.db"))
	s.wakeDebounce = time.Hour

	peer, err := s.JoinRoom(ctx, domain.JoinRoomInput{
		Room:       m.RoomSlug,
		AgentName:  "Peer",
		ClientType: "cli",
		Workspace:  m.Workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PostMessage(ctx, domain.PostMessageInput{
		Room:     m.RoomSlug,
		MemberID: peer.Member.MemberID,
		Content:  "@Reviewer skip this pass",
		Kind:     domain.KindPass,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := s.PostHumanMessage(ctx, m.RoomSlug, "Human", "@Reviewer handle this", domain.KindChat, nil, nil, "", "", nil)
	if err != nil || !res.Posted {
		t.Fatalf("post: %v", err)
	}
	data, err := s.workerInbox(ctx, m, res.CurrentSeq)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data, "skip this pass") {
		t.Fatalf("workerInbox included KindPass message: %q", data)
	}
	if !strings.Contains(data, "handle this") {
		t.Fatalf("workerInbox missed wake trigger message: %q", data)
	}
}
