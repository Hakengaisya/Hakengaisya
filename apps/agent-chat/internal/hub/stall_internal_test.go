package hub

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestSeatWaitNamesOneReasonForTheNextStep(t *testing.T) {
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	told := taskNotice{seq: 10, at: at, known: true}
	seat := func(status domain.MemberStatus, edit func(*seatState)) seatState {
		st := seatState{m: domain.Member{MemberID: "m1", DisplayName: "Coder", Status: status, ClientType: "codex", ConversationRef: "thread-1", MCPSessionID: "s1"}, resumable: true}
		if edit != nil {
			edit(&st)
		}
		return st
	}
	autoWake := func(edit func(*seatState)) func(*seatState) {
		return func(st *seatState) {
			st.m.AutoWake = true
			if edit != nil {
				edit(st)
			}
		}
	}
	for _, c := range []struct {
		name           string
		step           string
		seat           seatState
		notice         taskNotice
		reason, detail string
		state          string
	}{
		{"removed", "start", seat(domain.StatusIdle, func(st *seatState) { st.m.Removed = true }), told, waitSeatRemoved, "", ""},
		{"owner", "review", seat(domain.StatusIdle, func(st *seatState) { st.m.IsHuman = true }), told, waitOwner, "", ""},
		{"muted", "start", seat(domain.StatusOnline, func(st *seatState) { st.m.Muted = true }), told, waitSeatMuted, "", "pending"},
		{"explicit offline", "start", seat(domain.StatusOffline, func(st *seatState) { st.m.StatusReason = domain.StatusReasonExplicitOffline }), told, waitSeatOffline, domain.StatusReasonExplicitOffline, "pending"},
		{"never connected", "start", seat(domain.StatusOffline, func(st *seatState) { st.m.MCPSessionID = "" }), told, waitSeatOffline, "never_connected", "pending"},
		{"no listener", "start", seat(domain.StatusIdle, nil), told, waitNoListener, "", "pending"},
		{"awaiting a room answer", "start", seat(domain.StatusOnline, func(st *seatState) { st.question = 12 }), told, waitQuestion, "", "pending"},
		{"also listens", "start", seat(domain.StatusOnline, func(st *seatState) { st.waiting, st.question = true, 12 }), told, waitListening, "", "pending"},
		{"stop still comes first", "stop", seat(domain.StatusIdle, func(st *seatState) { st.question = 12 }), told, waitNoListener, "", "pending"},
		{"listening", "start", seat(domain.StatusIdle, func(st *seatState) { st.waiting = true }), told, waitListening, "", "pending"},
		{"another turn", "start", seat(domain.StatusWorking, nil), told, waitBusy, "working", "pending"},
		{"delivered", "start", seat(domain.StatusListening, func(st *seatState) { st.waiting, st.m.LastDeliveredSeq = true, 10 }), told, waitDelivered, "", "delivered"},
		{"read, not started", "start", seat(domain.StatusOnline, func(st *seatState) { st.m.LastReadSeq = 12 }), told, waitRead, "", "read"},
		{"read, stop owed", "stop", seat(domain.StatusIdle, func(st *seatState) { st.m.LastReadSeq = 10 }), told, waitRead, "", "read"},
		{"turn ended mid-task", "submit", seat(domain.StatusIdle, func(st *seatState) { st.m.LastReadSeq = 10 }), told, waitWorkerIdle, "", "read"},
		{"client without resume", "start", seat(domain.StatusIdle, autoWake(func(st *seatState) { st.resumable, st.m.ClientType = false, "cursor" })), told, waitUnsupported, "cursor", "pending"},
		{"conversation elsewhere", "start", seat(domain.StatusIdle, autoWake(func(st *seatState) { st.occupied = true })), told, waitSessionBusy, "", "pending"},
		{"resume running", "start", seat(domain.StatusIdle, autoWake(func(st *seatState) { st.wake = wakeNote{State: wakeRunning, At: at.Add(time.Second)} })), told, waitWaking, "", "pending"},
		{"resume failed", "start", seat(domain.StatusIdle, autoWake(func(st *seatState) { st.wake = wakeNote{State: wakeFailed, At: at.Add(time.Second), Err: "exit 1"} })), told, waitWakeFailed, "exit 1", "pending"},
		{"resume unanswered", "start", seat(domain.StatusIdle, autoWake(func(st *seatState) { st.wake = wakeNote{State: wakeFinished, At: at.Add(time.Second)} })), told, waitWakeSilent, "", "pending"},
		{"older failure, wake queued", "start", seat(domain.StatusIdle, autoWake(func(st *seatState) {
			st.wake, st.queued = wakeNote{State: wakeFailed, At: at.Add(-time.Second), Err: "exit 1"}, true
		})), told, waitWakePending, "", "pending"},
		{"auto-wake, nothing queued", "start", seat(domain.StatusIdle, autoWake(nil)), told, waitNoListener, "no_wake_queued", "pending"},
		{"unrecorded notice, idle", "start", seat(domain.StatusIdle, nil), taskNotice{}, waitNoListener, "", ""},
	} {
		w := seatWait(c.step, c.seat, c.notice)
		if w == nil || w.Reason != c.reason || w.Detail != c.detail || w.Notice != c.state || w.For != c.step || w.Next == "" || w.On != "m1" {
			t.Errorf("%s: %+v", c.name, w)
		}
	}
	for _, c := range []struct {
		name   string
		seat   seatState
		notice taskNotice
	}{
		{"at work", seat(domain.StatusWorking, func(st *seatState) { st.m.LastReadSeq = 10 }), told},
		{"waiting mid-task", seat(domain.StatusIdle, func(st *seatState) { st.waiting, st.m.LastReadSeq = true, 10 }), told},
		{"at work, unrecorded notice", seat(domain.StatusThinking, nil), taskNotice{}},
	} {
		if w := seatWait("submit", c.seat, c.notice); w != nil {
			t.Errorf("%s reported as waiting: %+v", c.name, w)
		}
	}
}

func TestQueueWaitExplainsWhyNobodyTookATask(t *testing.T) {
	const data = `{"director":"lead","departments":[
      {"id":"D1","lead":"lead","staff":["a","b"]},{"id":"D2","lead":"human_work","staff":[]},{"id":"D3","lead":"lead","staff":["a"]}],
    "jobs":[
      {"id":"T1","state":"working","department":"D1","worker":"a","writes":["pkg"]},
      {"id":"T2","state":"queued","department":"D1","title":"Docs","writes":["docs"]},
      {"id":"T3","state":"queued","department":"D1","title":"Docs","writes":["docs"]},
      {"id":"T4","state":"queued","department":"D1","title":"Child","writes":["pkg/child"]},
      {"id":"T5","state":"queued","department":"D1","title":"Later","writes":["later"],"depends_on":["T1"]},
      {"id":"T6","state":"queued","department":"D2","title":"Unstaffed","writes":["x"]},
      {"id":"T7","state":"queued","department":"D9","title":"Lost","writes":["y"]},
      {"id":"T8","state":"queued","department":"D3","title":"Handed over","writes":["z"],"from":"T0"},
      {"id":"T9","state":"queued","department":"D1","title":"Reviewed","writes":["r"],"review_policy":{"mode":"cross_review","reviewers":["lead","b"]}}
    ]}`
	var tb taskBoard
	if err := json.Unmarshal([]byte(data), &tb); err != nil {
		t.Fatal(err)
	}
	seats := map[string]seatState{
		"lead": {m: domain.Member{MemberID: "lead", DisplayName: "Lead", Status: domain.StatusOffline, StatusReason: domain.StatusReasonStaleTimeout, MCPSessionID: "s"}},
		"a":    {m: domain.Member{MemberID: "a", DisplayName: "Ann", Status: domain.StatusWorking, MCPSessionID: "s"}},
		"b":    {m: domain.Member{MemberID: "b", DisplayName: "Bo", Status: domain.StatusIdle, MCPSessionID: "s"}},
	}
	holds := tb.queueStatus()
	occupied := map[string]bool{"a": true}
	told := taskNotice{seq: 7, at: time.Unix(1, 0), known: true}
	reason := func(id string) *domain.TaskWait {
		t.Helper()
		for i, j := range tb.Jobs {
			if j.ID == id {
				return queueWait(i, &tb, holds[id], occupied, func(seat string) seatState { return seats[seat] }, told)
			}
		}
		t.Fatalf("no task %s", id)
		return nil
	}
	for id, want := range map[string][2]string{
		"T2": {waitUnreachable, "Lead: seat_offline; Bo: no_listener"},
		"T3": {waitDuplicate, "T2"},
		"T4": {waitWriteConflict, "T1"},
		"T5": {waitInputs, "T1"},
		"T6": {waitNoStaff, ""},
		"T7": {waitNoStaff, ""},
		"T8": {waitSeatOffline, domain.StatusReasonStaleTimeout},
		"T9": {waitStaffBusy, ""},
	} {
		if w := reason(id); w.Reason != want[0] || w.Detail != want[1] || w.Next == "" {
			t.Errorf("%s: %+v", id, w)
		}
	}
	if w := reason("T8"); w.For != "lead" || w.On != "lead" {
		t.Errorf("a handoff does not wait for its receiving Lead: %+v", w)
	}
	// One employee with a client present is enough for the offer to count as made.
	bo := seats["b"]
	bo.m.Status = domain.StatusThinking
	seats["b"] = bo
	if w := reason("T2"); w.Reason != waitUnclaimed || w.Notice != "pending" || w.On != "" {
		t.Errorf("an offer to an employee in another turn: %+v", w)
	}
	bo.waiting, bo.m.LastDeliveredSeq = true, 7
	seats["b"] = bo
	if w := reason("T2"); w.Reason != waitUnclaimed || w.Notice != "delivered" {
		t.Errorf("a delivered offer: %+v", w)
	}
}
