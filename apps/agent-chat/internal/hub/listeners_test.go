package hub_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestListenerNeedsABlockingMessageWait(t *testing.T) {
	svc := newTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Finch", ConversationRef: "review"})
	if err != nil {
		t.Fatal(err)
	}
	if joined.Member.ListenerActive || joined.Member.ListenerStarted || !strings.Contains(joined.EtiquetteHint, "ask_user") {
		t.Fatalf("join: %+v", joined.Member)
	}
	id := joined.Member.MemberID
	observe := func(started, active bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			m := findMember(t, svc, "general", id)
			if m.ListenerActive == active && m.ListenerStarted == started {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("listener started=%v active=%v, got %+v", started, active, m)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	svc.TouchMember(ctx, "general", id, "s")
	if _, err = svc.SetStatus(ctx, "general", id, domain.StatusListening); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	hello, err := svc.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: id, Content: "Ready for the next brief"})
	if err != nil || !hello.Posted || hello.ListenerActive == nil || *hello.ListenerActive || !strings.Contains(hello.WatchHint, "wait_for_messages") {
		t.Fatalf("greeting: %+v %v", hello, err)
	}
	observe(false, false)
	questions := make(chan error, 1)
	go func() {
		_, err := svc.AskUser(ctx, domain.AskUserInput{Room: "general", MemberID: id, Kind: domain.QuestionKindOpen, Title: "Proof", Questions: []domain.QuestionItemInput{{Prompt: "Which proof?"}}, Wait: true, TimeoutSec: 10})
		questions <- err
	}()
	var card domain.Question
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		qs, err := svc.ListQuestions(ctx, domain.ListQuestionsInput{Room: "general"})
		if err != nil {
			t.Fatal(err)
		}
		if len(qs) > 0 {
			card = qs[0]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if card.ID == "" {
		t.Fatal("question did not open")
	}
	observe(false, false)
	wait := func(after int64) (context.CancelFunc, <-chan error) {
		w, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() {
			_, err := svc.WaitForMessages(w, domain.WaitForMessagesInput{Room: "general", MemberID: id, AfterSeq: after, TimeoutSec: 10})
			done <- err
		}()
		return stop, done
	}
	stop, done := wait(card.MessageSeq)
	observe(true, true)
	stop()
	<-done
	observe(true, false)
	if _, err := svc.CancelQuestion(ctx, card.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-questions; err != nil {
		t.Fatal(err)
	}
	room, err := svc.GetRoom(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	stop, done = wait(room.LatestSeq)
	defer stop()
	observe(true, true)
	if _, err := svc.SetStatus(ctx, "general", id, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	if _, err := svc.SetStatus(ctx, "general", id, domain.StatusOnline); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
	if _, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Finch", ConversationRef: "review", MemberID: id}); err != nil {
		t.Fatal(err)
	}
	observe(false, false)
}

func TestListenerSeparatesCatchupAndOverlappingWaits(t *testing.T) {
	svc := newTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Lou", ConversationRef: "observer"})
	if err != nil {
		t.Fatal(err)
	}
	id := joined.Member.MemberID
	sent, err := svc.PostHumanMessage(ctx, "general", "Editor", "Check the proof", domain.KindChat, nil, []string{id}, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	in := domain.WaitForMessagesInput{Room: "general", MemberID: id, TimeoutSec: 10}
	res, err := svc.WaitForMessages(ctx, in)
	if err != nil || len(res.Messages) != 1 || findMember(t, svc, "general", id).ListenerStarted {
		t.Fatalf("unexpected catchup: %+v %v", res, err)
	}
	in.AfterSeq = sent.Message.Seq
	first, stopFirst := context.WithCancel(ctx)
	defer stopFirst()
	done := make(chan error, 2)
	run := func(c context.Context) { _, err := svc.WaitForMessages(c, in); done <- err }
	go run(first)
	go run(ctx)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (svc.Broker().ActiveWaiterCount() != 2 || !findMember(t, svc, "general", id).ListenerActive) {
		time.Sleep(5 * time.Millisecond)
	}
	if svc.Broker().ActiveWaiterCount() != 2 {
		t.Fatal("did not start both waits")
	}
	stopFirst()
	<-done
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !findMember(t, svc, "general", id).ListenerActive {
		time.Sleep(5 * time.Millisecond)
	}
	if !findMember(t, svc, "general", id).ListenerActive {
		t.Fatal("live waiter was lost")
	}
	if _, err := svc.PostHumanMessage(ctx, "general", "Editor", "New proof", domain.KindChat, nil, []string{id}, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	m := findMember(t, svc, "general", id)
	if m.ListenerActive || !m.ListenerStarted {
		t.Fatalf("completed wait: %+v", m)
	}
}
