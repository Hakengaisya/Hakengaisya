package hub

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

// Why an open Work task is not moving, told to the owner and the Leads. Every answer is read
// from the board, the channel and the seat at the time of the call. Reading changes nothing:
// it starts no wake and retries no delivery.

const (
	wakeRunning  = store.WakeAttemptRunning
	wakeFinished = store.WakeAttemptFinished
	wakeFailed   = store.WakeAttemptFailed
	wakeUnknown  = "interrupted"
)

// A manual wake may have no source notice.
type wakeNote struct {
	State     string
	At        time.Time
	Err       string
	Seq       int64
	Attempt   string
	Retryable bool
}

// The reasons, in the order a reader should act on them: the channel first, then the queue,
// then the seat whose step is next.
const (
	waitPaused        = "channel_paused"
	waitTurnLimit     = "turn_limit"
	waitDuplicate     = "duplicate"
	waitInputs        = "inputs_pending"
	waitWriteConflict = "write_conflict"
	waitNoStaff       = "no_staff"
	waitStaffBusy     = "staff_busy"
	waitUnreachable   = "nobody_reachable"
	waitUnclaimed     = "unclaimed"
	waitOwner         = "owner"
	waitPeerReview    = "peer_review"
	waitQuestion      = "question_wait"
	waitSeatRemoved   = "seat_removed"
	waitSeatMuted     = "seat_muted"
	waitSeatOffline   = "seat_offline"
	waitListening     = "listening"
	waitBusy          = "busy"
	waitNoListener    = "no_listener"
	waitUnsupported   = "wake_unsupported"
	waitSessionBusy   = "session_busy"
	waitWaking        = "waking"
	waitWakeFailed    = "wake_failed"
	waitWakeUnknown   = "wake_interrupted"
	waitWakeSilent    = "wake_unanswered"
	waitWakePending   = "wake_pending"
	waitDelivered     = "delivered"
	waitRead          = "read"
	waitWorkerIdle    = "worker_idle"
)

var waitNext = map[string]string{
	waitPaused:        "Resume the channel.",
	waitTurnLimit:     "Raise or reset the channel's turn limit.",
	waitDuplicate:     "Cancel this card or the earlier one.",
	waitInputs:        "Wait for the listed inputs to be accepted.",
	waitWriteConflict: "Wait for the named task to finish, or narrow this task's write paths.",
	waitNoStaff:       "Add an employee to the department or assign the task.",
	waitStaffBusy:     "Wait for an employee to finish, or request more capacity.",
	waitUnreachable:   "Have an employee reconnect, or wake one that can be resumed. Do not start a second session for a busy one.",
	waitUnclaimed:     "Assign the task, or wait for a claim.",
	waitOwner:         "The owner decides.",
	waitQuestion:      "Check the open question in this channel. Its author is waiting for an answer.",
	waitPeerReview:    "Check peer votes in Work. Invite an independent lead or reconnect the selected reviewers.",
	waitSeatRemoved:   "Reassign the task.",
	waitSeatMuted:     "Unmute the member or reassign the task.",
	waitSeatOffline:   "Have the member rejoin, or reassign the task. An offline seat is not woken.",
	waitListening:     "Wait. A client is listening on this seat.",
	waitBusy:          "Wait for the current turn to end. Do not start a second session.",
	waitNoListener:    "Wake the member if its client can be resumed, have it reconnect, or reassign the task.",
	waitUnsupported:   "Have the member reconnect from its client, or reassign the task. This client cannot be woken from outside.",
	waitSessionBusy:   "Wait. The same conversation is at work in another channel and is woken when it ends.",
	waitWaking:        "Wait. A resume is running.",
	waitWakeFailed:    "Check the client before retrying the wake or reassigning the task.",
	waitWakeUnknown:   "The Hub restarted before the previous attempt reported its result. Check the original client before retrying.",
	waitWakeSilent:    "The resume ended without the notice being read. Check the client, then wake again or reassign.",
	waitWakePending:   "Wait. A wake is queued.",
	waitDelivered:     "Wait for the reply. A client received the notice and has not read past it.",
	waitRead:          "Ask the member, or stop and reassign the task. It read the notice and has not acted.",
	waitWorkerIdle:    "Ask the member, or stop and reassign the task. Its turn ended without a submission.",
}

// seatState is what the Hub knows about the seat a task waits for.
type seatState struct {
	m domain.Member
	// waiting: a client holds a live wait on the seat.
	waiting  bool
	question int64
	// occupied: the seat's conversation is at work in another channel.
	occupied bool
	// resumable: the Hub can resume the seat's client.
	resumable bool
	// queued: an unanswered wake trigger is kept for the seat.
	queued bool
	wake   wakeNote
}

// taskNotice is the task's latest Work event. An unknown notice predates recorded task events.
type taskNotice struct {
	seq   int64
	at    time.Time
	known bool
}

func newWait(step, reason, detail string, n taskNotice) *domain.TaskWait {
	w := &domain.TaskWait{For: step, Reason: reason, Detail: detail, Next: waitNext[reason]}
	if n.known {
		w.Since = n.at.UTC().Format(time.RFC3339)
	}
	return w
}

// seatWait explains why the seat has not taken its step. It returns nil for a worker at work.
func seatWait(step string, st seatState, n taskNotice) *domain.TaskWait {
	m := st.m
	say := func(reason, detail string) *domain.TaskWait {
		w := newWait(step, reason, detail, n)
		w.On, w.OnName = m.MemberID, m.DisplayName
		if n.known && !m.IsHuman && !m.Removed {
			w.NoticeSeq, w.Notice = n.seq, "pending"
			if m.LastReadSeq >= n.seq {
				w.Notice = "read"
			} else if m.LastDeliveredSeq >= n.seq {
				w.Notice = "delivered"
			}
		}
		return w
	}
	switch {
	case m.Removed:
		return say(waitSeatRemoved, "")
	case m.IsHuman:
		return say(waitOwner, "")
	case m.Muted:
		return say(waitSeatMuted, "")
	case m.Status == domain.StatusOffline:
		detail := m.StatusReason
		if detail == "" && m.MCPSessionID == "" {
			detail = "never_connected"
		}
		return say(waitSeatOffline, detail)
	}
	if st.question > 0 && !st.waiting && step != "stop" {
		w := say(waitQuestion, "")
		w.QuestionSeq = st.question
		return w
	}
	// A live wait counts as presence whatever the stored status says.
	active := st.waiting || m.Status.IsActive()
	if n.known && m.LastReadSeq >= n.seq {
		if step != "submit" {
			return say(waitRead, "")
		}
		if active {
			return nil
		}
		return say(waitWorkerIdle, "")
	}
	if n.known && m.LastDeliveredSeq >= n.seq {
		return say(waitDelivered, "")
	}
	if st.waiting {
		if !n.known {
			return nil
		}
		return say(waitListening, "")
	}
	matching := st.wake.Seq == 0 || n.known && st.wake.Seq == n.seq
	if matching && st.wake.State == wakeUnknown {
		return say(waitWakeUnknown, "")
	}
	if active {
		if !n.known && step == "submit" {
			return nil
		}
		return say(waitBusy, string(m.Status))
	}
	switch {
	case !m.AutoWake:
		return say(waitNoListener, "")
	case !st.resumable:
		return say(waitUnsupported, m.ClientType)
	case st.occupied:
		return say(waitSessionBusy, "")
	case st.wake.State == wakeRunning:
		return say(waitWaking, "")
	}
	// An attempt older than the notice says nothing about it.
	if recent := matching && (!n.known || st.wake.At.After(n.at)); recent && st.wake.State == wakeFailed {
		detail := st.wake.Err
		if len(detail) > 200 {
			// Cut at a character boundary: wake errors are often Chinese text.
			cut := 200
			for cut > 0 && !utf8.RuneStart(detail[cut]) {
				cut--
			}
			detail = detail[:cut]
		}
		return say(waitWakeFailed, detail)
	} else if recent && st.wake.State == wakeFinished {
		return say(waitWakeSilent, "")
	}
	if st.queued {
		return say(waitWakePending, "")
	}
	return say(waitNoListener, "no_wake_queued")
}

// realSession reports a conversation the Hub may resume; an unbound seat carries a placeholder.
func realSession(ref string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && !strings.HasPrefix(ref, "access_") && !strings.HasPrefix(ref, "-")
}

func waitViewer(ctx context.Context) bool {
	a := domain.Scope(ctx)
	return a == nil || a.Role == "lead"
}

// taskWaits explains every open task of one Work channel that waits for something.
func (s *Service) taskWaits(ctx context.Context, room domain.Room, tb *taskBoard, members []domain.Member) (map[string]*domain.TaskWait, error) {
	if room.Archived || len(tb.Jobs) == 0 {
		return nil, nil
	}
	recorded, err := s.store.TaskNotices(ctx, room.Slug)
	if err != nil {
		return nil, err
	}
	seats := make(map[string]domain.Member, len(members))
	for _, m := range members {
		seats[m.MemberID] = m
	}
	var pending map[string]store.PendingWake
	var wakeErr error
	states := map[string]seatState{}
	state := func(id string) seatState {
		if st, ok := states[id]; ok {
			return st
		}
		m, ok := seats[id]
		if !ok {
			// The owner's seat exists only once the owner has acted in the channel.
			m = domain.Member{MemberID: id, IsHuman: strings.HasPrefix(id, "human_"), Removed: !strings.HasPrefix(id, "human_")}
			if m.IsHuman {
				m.DisplayName = "Owner"
			}
		}
		st := seatState{m: m}
		if !m.IsHuman && !m.Removed {
			s.waiterMu.Lock()
			st.waiting = s.listeners[id] > 0
			for seq := range s.questionWaits[id] {
				st.question = max(st.question, seq)
			}
			s.waiterMu.Unlock()
			_, _, supported := SupportsAutoResume(m.ClientType)
			st.resumable = supported && realSession(m.ConversationRef)
			if !st.waiting && st.question == 0 && m.AutoWake && st.resumable {
				if !m.Status.IsActive() {
					st.occupied, _ = s.isSessionActiveAcrossRooms(ctx, m)
				}
				if pending == nil {
					pending = map[string]store.PendingWake{}
					var notices []store.PendingWake
					notices, wakeErr = s.store.PendingWakes(ctx)
					for _, p := range notices {
						if p.Room == room.Slug {
							pending[p.MemberID] = p
						}
					}
				}
				s.wakeMu.Lock()
				st.wake = s.wakeNotes[id]
				st.queued = s.wakePendingSeq[id] > m.LastReadSeq
				s.wakeMu.Unlock()
				p := pending[id]
				if st.wake.Seq != 0 && (p.Seq != st.wake.Seq || p.State == "") {
					st.wake = wakeNote{}
				}
				if p.Seq > m.LastReadSeq {
					if p.State == "" {
						st.queued = true
					} else if st.wake.Seq != p.Seq && !st.wake.At.After(p.RecordedAt) {
						st.wake = wakeNote{State: p.State, At: p.RecordedAt, Seq: p.Seq}
						if p.State == wakeRunning {
							st.wake.State = wakeUnknown
						}
					}
				}
			}
		}
		states[id] = st
		return st
	}
	held := ""
	if room.Paused {
		held = waitPaused
	} else if room.MaxAutoTurns > 0 && room.AutoTurnsUsed >= room.MaxAutoTurns {
		held = waitTurnLimit
	}
	occupied := map[string]bool{}
	for _, j := range tb.Jobs {
		if closedTask(j.State) {
			continue
		}
		occupied[j.Worker] = true
		if j.Replacement != nil {
			occupied[j.Replacement.Worker] = true
		}
	}
	holds := tb.queueStatus()
	out := map[string]*domain.TaskWait{}
	for i, j := range tb.Jobs {
		if closedTask(j.State) {
			continue
		}
		n := taskNotice{}
		if r, ok := recorded[j.ID]; ok {
			n = taskNotice{seq: r.Seq, at: r.At, known: true}
		}
		var w *domain.TaskWait
		switch j.State {
		case "assigned":
			w = seatWait("start", state(j.Worker), n)
		case "working":
			w = seatWait("submit", state(j.Worker), n)
		case "stopping":
			w = seatWait("stop", state(j.Worker), n)
		case "review":
			if j.ReviewPolicy.PeerSignoff(j.Reviewer, room.Slug) {
				w = newWait("review", waitPeerReview, "", n)
			} else {
				w = seatWait("review", state(j.Reviewer), n)
			}
		case "queued":
			w = queueWait(i, tb, holds[j.ID], occupied, state, n)
		}
		if w == nil {
			continue
		}
		// The owner can act in a held channel; nobody else is woken or may act there.
		if held != "" && w.Reason != waitOwner {
			on, name := w.On, w.OnName
			w = newWait(w.For, held, "", n)
			w.On, w.OnName = on, name
		}
		out[j.ID] = w
	}
	if wakeErr != nil {
		return nil, wakeErr
	}
	return out, nil
}

// queueWait explains a queued task: what holds it in the queue, or why nobody has taken it.
func queueWait(i int, tb *taskBoard, hold taskHold, occupied map[string]bool, state func(string) seatState, n taskNotice) *domain.TaskWait {
	j := tb.Jobs[i]
	switch {
	case hold.DuplicateOf != "":
		return newWait("claim", waitDuplicate, hold.DuplicateOf, n)
	case len(hold.WaitingFor) > 0:
		return newWait("claim", waitInputs, strings.Join(hold.WaitingFor, ","), n)
	case hold.BlockedBy != "":
		return newWait("claim", waitWriteConflict, hold.BlockedBy, n)
	}
	lead, staff, found := tb.department(j.Department)
	if !found {
		return newWait("claim", waitNoStaff, "", n)
	}
	if j.From != "" && j.HandoffOffer == nil {
		// A handoff is the receiving Lead's to place before the team may claim it.
		return seatWait("lead", state(lead), n)
	}
	var eligible []string
	for _, seat := range append([]string{lead}, staff...) {
		reviews := j.ReviewPolicy != nil && slices.Contains(j.ReviewPolicy.Reviewers, seat)
		if seat != "" && !reviews && !slices.Contains(eligible, seat) && !strings.HasPrefix(seat, "human_") {
			eligible = append(eligible, seat)
		}
	}
	if len(eligible) == 0 {
		return newWait("claim", waitNoStaff, "", n)
	}
	var blocked []string
	free := 0
	for _, seat := range eligible {
		if occupied[seat] {
			continue
		}
		free++
		w := seatWait("claim", state(seat), n)
		if w == nil || w.Reason == waitRead || w.Reason == waitDelivered || w.Reason == waitListening || w.Reason == waitBusy {
			// Someone who may take the task has a client that received the offer or will.
			told := newWait("claim", waitUnclaimed, "", n)
			if w != nil {
				told.Notice, told.NoticeSeq = w.Notice, w.NoticeSeq
			}
			return told
		}
		if len(blocked) < 3 {
			blocked = append(blocked, w.OnName+": "+w.Reason)
		}
	}
	if free == 0 {
		return newWait("claim", waitStaffBusy, "", n)
	}
	return newWait("claim", waitUnreachable, strings.Join(blocked, "; "), n)
}

// waitingWork lists the waiting tasks a Lead answers for: its departments', or every task
// for the project's director. A step that is the Lead's own stays an inbox item. The waits
// stay out of the stored board, which a reader may keep by revision.
func (s *Service) waitingWork(ctx context.Context, room domain.Room, raw json.RawMessage, lead string) ([]map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var tb taskBoard
	if err := json.Unmarshal(raw, &tb); err != nil {
		return nil, err
	}
	members, err := s.store.ListMembers(ctx, room.Slug, true)
	if err != nil {
		return nil, err
	}
	waits, err := s.taskWaits(ctx, room, &tb, members)
	if err != nil || len(waits) == 0 {
		return nil, err
	}
	var out []map[string]any
	for _, j := range tb.Jobs {
		w := waits[j.ID]
		if w == nil || w.On == lead {
			continue
		}
		if head, _, _ := tb.department(j.Department); tb.Director == lead || head == lead {
			out = append(out, map[string]any{"id": j.ID, "version": j.Version, "state": j.State, "title": j.Title, "wait": w})
		}
	}
	return out, nil
}

func (tb *taskBoard) department(id string) (lead string, staff []string, found bool) {
	for _, d := range tb.Departments {
		if d.ID == id {
			return d.Lead, d.Staff, true
		}
	}
	return "", nil, false
}
