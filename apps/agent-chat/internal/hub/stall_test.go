package hub_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
)

// stallHub is a Work channel with a Lead, a worker nobody can wake and a worker whose client
// the Hub resumes through a test runner.
type stallHub struct {
	*channelHub
	mu       sync.Mutex
	launches int
	// reply is what a resumed client does: "read" the channel, stay "silent" or "fail".
	reply string

	leadCtx, coderCtx, secondCtx    context.Context
	leadSeat, coderSeat, secondSeat string
	secondElsewhere                 string
}

func newStallHub(t *testing.T, debounce time.Duration) *stallHub {
	t.Helper()
	s := &stallHub{reply: "silent"}
	s.channelHub = newChannelHub(t,
		hub.WithWakeTimings(debounce, 5*time.Millisecond),
		hub.WithResumeRunner(func(_ context.Context, _ string, room domain.Room, m domain.Member, _ string) (int, func() error, error) {
			s.mu.Lock()
			s.launches++
			reply := s.reply
			s.mu.Unlock()
			return 1, func() error {
				switch reply {
				case "fail":
					// Longer than the 200 bytes a wait keeps, in three-byte characters (the euro sign).
					return errors.New("exit status 1: " + strings.Repeat("\u20ac", 120))
				case "read":
					r, err := s.svc.GetRoom(context.Background(), room.Slug)
					if err == nil {
						_, err = s.svc.MarkRead(context.Background(), room.Slug, m.MemberID, r.LatestSeq)
					}
					return err
				}
				return nil
			}, nil
		}))
	owner := context.Background()
	_, lead := s.grant("", "Lead", "lead", "general", "delivery")
	_, coder := s.grant("", "Coder", "worker", "delivery")
	_, second := s.grant("", "Second", "worker", "general", "delivery")
	refresh := func(a *domain.Access) context.Context {
		fresh, err := s.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(owner, fresh)
	}
	s.leadCtx, s.coderCtx, s.secondCtx = refresh(lead), refresh(coder), refresh(second)
	for _, j := range []domain.JoinRoomInput{
		{Room: "delivery", AgentName: "Lead", MCPSessionID: "s-lead"},
		{Room: "delivery", AgentName: "Coder", MCPSessionID: "s-coder"},
		{Room: "delivery", AgentName: "Second", ClientType: "codex", ConversationRef: "thread-2", MCPSessionID: "s-second"},
	} {
		ctx := map[string]context.Context{"Lead": s.leadCtx, "Coder": s.coderCtx, "Second": s.secondCtx}[j.AgentName]
		if _, err := s.svc.JoinRoom(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s.leadSeat, s.coderSeat, s.secondSeat, s.secondElsewhere = lead.Seats["delivery"], coder.Seats["delivery"], second.Seats["delivery"], second.Seats["general"]
	for _, c := range []map[string]any{
		{"op": "open", "title": "Product", "member": s.leadSeat},
		{"op": "department", "title": "Build", "member": s.leadSeat, "capacity": 3},
		{"op": "staff", "department": "D2", "member": s.coderSeat},
		{"op": "staff", "department": "D2", "member": s.secondSeat},
	} {
		s.act(owner, "", "", c)
	}
	return s
}

func (s *stallHub) act(ctx context.Context, seat, session string, change map[string]any) domain.CompanyView {
	s.t.Helper()
	body, _ := json.Marshal(change)
	view, err := s.svc.CompanyAction(ctx, "delivery", seat, session, seat == "", body)
	if err != nil {
		s.t.Fatalf("%v: %v", change["op"], err)
	}
	return view
}

// assign registers a task for a worker and returns its ID and the seq of the notice.
func (s *stallHub) assign(title, worker string) (string, int64) {
	s.t.Helper()
	view := s.act(s.leadCtx, s.leadSeat, "s-lead", map[string]any{
		"op": "create", "department": "D2", "title": title, "acceptance": "Checked", "writes": []string{"web/" + title}, "worker": worker,
	})
	return view.Receipt.ID, view.Receipt.Seq
}

func (s *stallHub) status(ctx context.Context, room, seat string, status domain.MemberStatus) {
	s.t.Helper()
	if _, err := s.svc.SetStatus(ctx, room, seat, status); err != nil {
		s.t.Fatal(err)
	}
}

// wait returns what the Lead is told about a task; nil when it is moving.
func (s *stallHub) wait(id string) *domain.TaskWait {
	s.t.Helper()
	return taskWait(s.t, s.svc, s.leadCtx, id)
}

func taskWait(t *testing.T, svc *hub.Service, ctx context.Context, id string) *domain.TaskWait {
	t.Helper()
	tasks, err := svc.Tasks(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tasks {
		if e.ID == id {
			return e.Wait
		}
	}
	t.Fatalf("no task %s", id)
	return nil
}

func (s *stallHub) launched() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.launches
}

func (s *stallHub) version(id string) int {
	s.t.Helper()
	view, err := s.svc.CompanyBoard(context.Background(), "delivery")
	if err != nil {
		s.t.Fatal(err)
	}
	return taskVersion(s.t, view, id)
}

func TestAssignedWorkWithoutAListenerIsExplainedToItsLead(t *testing.T) {
	s := newStallHub(t, 20*time.Millisecond)
	owner := context.Background()
	s.status(s.coderCtx, "delivery", s.coderSeat, domain.StatusIdle)
	id, seq := s.assign("badges", s.coderSeat)

	// Nobody waits on the seat and the Hub may not wake it: the notice reached no client.
	w := s.wait(id)
	if w == nil || w.For != "start" || w.On != s.coderSeat || w.OnName != "Coder" || w.Reason != "no_listener" || w.Notice != "pending" || w.NoticeSeq != seq || w.Since == "" || w.Next == "" {
		t.Fatalf("unexplained assignment: %+v", w)
	}
	if ow := taskWait(t, s.svc, owner, id); ow == nil || ow.Reason != w.Reason {
		t.Fatalf("the owner is told something else: %+v", ow)
	}
	if ww := taskWait(t, s.svc, s.coderCtx, id); ww != nil {
		t.Fatalf("a worker was shown a colleague's reachability: %+v", ww)
	}
	inbox, err := s.svc.CompanyInbox(s.leadCtx, "delivery", s.leadSeat, "s-lead")
	if err != nil {
		t.Fatal(err)
	}
	var mine struct {
		Waiting []struct {
			ID   string
			Wait domain.TaskWait
		}
	}
	if err := json.Unmarshal(inbox, &mine); err != nil || len(mine.Waiting) != 1 || mine.Waiting[0].ID != id || mine.Waiting[0].Wait.Reason != "no_listener" {
		t.Fatalf("Lead inbox: %s %v", inbox, err)
	}

	// The client comes back. Receiving the notice is not reading it, and reading it is not a start.
	got, err := s.svc.WaitForMessages(s.coderCtx, domain.WaitForMessagesInput{Room: "delivery", MemberID: s.coderSeat, MCPSessionID: "s-coder", OnlyMentions: true, AfterSeq: seq - 1, TimeoutSec: 1})
	if err != nil || len(got.Messages) == 0 {
		t.Fatalf("reconnect: %+v %v", got, err)
	}
	if w = s.wait(id); w == nil || w.Reason != "delivered" || w.Notice != "delivered" {
		t.Fatalf("after delivery: %+v", w)
	}
	if _, err = s.svc.MarkRead(s.coderCtx, "delivery", s.coderSeat, seq); err != nil {
		t.Fatal(err)
	}
	if w = s.wait(id); w == nil || w.Reason != "read" || w.Notice != "read" || w.For != "start" {
		t.Fatalf("after reading: %+v", w)
	}
	if s.launched() != 0 {
		t.Fatalf("a seat without auto-wake was resumed %d times", s.launched())
	}

	// At work the task waits for nothing; a turn that ends without a submission does.
	s.status(s.coderCtx, "delivery", s.coderSeat, domain.StatusWorking)
	s.act(s.coderCtx, s.coderSeat, "s-coder", map[string]any{"op": "start", "id": id, "version": s.version(id)})
	if w = s.wait(id); w != nil {
		t.Fatalf("a worker at work reported as waiting: %+v", w)
	}
	s.status(s.coderCtx, "delivery", s.coderSeat, domain.StatusIdle)
	if w = s.wait(id); w == nil || w.Reason != "worker_idle" || w.For != "submit" {
		t.Fatalf("an ended turn: %+v", w)
	}
	s.act(s.coderCtx, s.coderSeat, "s-coder", map[string]any{"op": "submit", "id": id, "version": s.version(id), "result": "commit abc", "evidence": "screenshot"})
	if w = s.wait(id); w == nil || w.For != "review" || w.On != s.leadSeat {
		t.Fatalf("a submission does not wait for its reviewer: %+v", w)
	}

	// A held channel is the reason for every seat in it, and lifting the hold restores the seat's own.
	if _, err = s.svc.UpdateRoom(owner, "delivery", domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	if w = s.wait(id); w == nil || w.Reason != "channel_paused" || w.On != s.leadSeat || w.For != "review" {
		t.Fatalf("paused channel: %+v", w)
	}
	if _, err = s.svc.UpdateRoom(owner, "delivery", domain.UpdateRoomInput{Paused: new(false), MaxAutoTurns: new(1)}); err != nil {
		t.Fatal(err)
	}
	if w = s.wait(id); w == nil || w.Reason == "channel_paused" || w.Reason == "turn_limit" {
		t.Fatalf("resumed channel: %+v", w)
	}
	s.post(s.leadCtx, &domain.Access{Seats: map[string]string{"delivery": s.leadSeat}}, "delivery", "Looking at it.")
	if w = s.wait(id); w == nil || w.Reason != "turn_limit" {
		t.Fatalf("spent turn budget: %+v", w)
	}
}

func TestAStopRequestWaitsForItsReceiptAndIsNotResumedOnceAnswered(t *testing.T) {
	s := newStallHub(t, 20*time.Millisecond)
	if _, err := s.svc.UpdateMember(context.Background(), "delivery", s.secondSeat, domain.UpdateMemberInput{AutoWake: new(true)}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.reply = "read"
	s.mu.Unlock()
	id, _ := s.assign("exports", s.secondSeat)
	s.act(s.secondCtx, s.secondSeat, "s-second", map[string]any{"op": "start", "id": id, "version": s.version(id)})
	if w := s.wait(id); w != nil {
		t.Fatalf("a started task reported as waiting: %+v", w)
	}

	// The Lead changes the task. Until the worker confirms it stopped, that receipt is the step.
	before := s.launched()
	s.act(s.leadCtx, s.leadSeat, "s-lead", map[string]any{
		"op": "revise", "id": id, "version": s.version(id), "department": "D2", "title": "exports v2", "acceptance": "Checked twice", "writes": []string{"web/exports"},
	})
	w := s.wait(id)
	if w == nil || w.For != "stop" || w.On != s.secondSeat || w.Notice != "pending" {
		t.Fatalf("a stop request: %+v", w)
	}
	s.act(s.secondCtx, s.secondSeat, "s-second", map[string]any{"op": "stopped", "id": id, "version": s.version(id), "evidence": "no writes in progress"})
	if w = s.wait(id); w != nil && w.For == "stop" {
		t.Fatalf("a confirmed stop is still awaited: %+v", w)
	}
	// Its turn ends. The stop notice was answered by the receipt, so nothing is left to resume it for.
	s.status(s.secondCtx, "general", s.secondElsewhere, domain.StatusIdle)
	s.status(s.secondCtx, "delivery", s.secondSeat, domain.StatusIdle)
	time.Sleep(150 * time.Millisecond)
	if s.launched() != before {
		t.Fatalf("a worker that confirmed its stop was resumed %d times", s.launched()-before)
	}
}

func TestBusyConversationIsResumedOnceAndASilentResumeIsReported(t *testing.T) {
	s := newStallHub(t, 20*time.Millisecond)
	owner := context.Background()
	if _, err := s.svc.UpdateMember(owner, "delivery", s.secondSeat, domain.UpdateMemberInput{AutoWake: new(true)}); err != nil {
		t.Fatal(err)
	}
	s.status(s.secondCtx, "general", s.secondElsewhere, domain.StatusWorking)
	s.status(s.secondCtx, "delivery", s.secondSeat, domain.StatusIdle)
	id, _ := s.assign("archive", s.secondSeat)
	time.Sleep(80 * time.Millisecond)
	if w := s.wait(id); w == nil || w.Reason != "session_busy" || w.Notice != "pending" || s.launched() != 0 {
		t.Fatalf("a conversation at work elsewhere: %+v, %d resumes", w, s.launched())
	}

	// Its other turn ends: one resume. The client exits without reading and is not run again.
	s.status(s.secondCtx, "general", s.secondElsewhere, domain.StatusIdle)
	eventually(t, func() bool { w := s.wait(id); return w != nil && w.Reason == "wake_unanswered" })
	time.Sleep(120 * time.Millisecond)
	if s.launched() != 1 {
		t.Fatalf("%d resumes for one notice", s.launched())
	}

	// The owner wakes it by hand; force only skips the cooldown left by the run before.
	wake := func(reply string) {
		t.Helper()
		s.mu.Lock()
		s.reply = reply
		s.mu.Unlock()
		if _, err := s.svc.WakeMember(owner, domain.WakeMemberInput{Room: "delivery", MemberID: s.secondSeat, Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	wake("fail")
	eventually(t, func() bool {
		w := s.wait(id)
		return w != nil && w.Reason == "wake_failed" && strings.HasPrefix(w.Detail, "exit status 1") && utf8.ValidString(w.Detail)
	})

	wake("read")
	if !reached(func() bool { w := s.wait(id); return w != nil && w.Reason == "read" && w.Notice == "read" }) {
		t.Fatalf("a resume that read the notice: %+v after %d runs", s.wait(id), s.launched())
	}

	// A seat that set itself offline is not resumed, whatever its auto-wake setting.
	before := s.launched()
	s.status(s.secondCtx, "delivery", s.secondSeat, domain.StatusOffline)
	woke, err := s.svc.WakeMember(owner, domain.WakeMemberInput{Room: "delivery", MemberID: s.secondSeat})
	if err != nil || woke.Woken || s.launched() != before {
		t.Fatalf("an offline seat was resumed: %+v %v", woke, err)
	}
	if w := s.wait(id); w == nil || w.Reason != "seat_offline" || w.Detail != domain.StatusReasonExplicitOffline {
		t.Fatalf("offline seat: %+v", w)
	}
}

func TestAClientThatReconnectsFirstIsNotResumedAsWell(t *testing.T) {
	s := newStallHub(t, 250*time.Millisecond)
	if _, err := s.svc.UpdateMember(context.Background(), "delivery", s.secondSeat, domain.UpdateMemberInput{AutoWake: new(true)}); err != nil {
		t.Fatal(err)
	}
	s.status(s.secondCtx, "general", s.secondElsewhere, domain.StatusIdle)
	s.status(s.secondCtx, "delivery", s.secondSeat, domain.StatusIdle)
	settled := s.launched()

	id, seq := s.assign("search", s.secondSeat)
	if w := s.wait(id); w == nil || w.Reason != "wake_pending" || w.Notice != "pending" {
		t.Fatalf("a queued wake: %+v", w)
	}
	got, err := s.svc.WaitForMessages(s.secondCtx, domain.WaitForMessagesInput{Room: "delivery", MemberID: s.secondSeat, MCPSessionID: "s-second", OnlyMentions: true, AfterSeq: seq - 1, TimeoutSec: 1})
	if err != nil || len(got.Messages) == 0 {
		t.Fatalf("reconnect: %+v %v", got, err)
	}
	time.Sleep(400 * time.Millisecond)
	if s.launched() != settled {
		t.Fatalf("a reconnected client was resumed too: %d runs, %d before", s.launched(), settled)
	}
	if w := s.wait(id); w == nil || w.Reason != "delivered" {
		t.Fatalf("after the client took the notice: %+v", w)
	}
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	if !reached(ok) {
		t.Fatal("condition not reached")
	}
}

func reached(ok func() bool) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}
