package hub_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
)

// ompCall appends one assistant call to a synthetic omp session log below home.
func ompCall(t *testing.T, home, project, session, id string, at time.Time) {
	t.Helper()
	dir := filepath.Join(home, ".omp", "agent", "sessions", project)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "2026-12-01T09-00-00-000Z_"+session+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, `{"type":"message","id":%q,"timestamp":%q,"message":{"role":"assistant","usage":{"input":2,"output":100,"cacheRead":5000,"cacheWrite":300,"cost":{"total":0.05}}}}`+"\n", id, at.UTC().Format("2006-01-02T15:04:05.000Z"))
}

func TestRevokedBoardSeatStopsUsageWithoutDroppingHistory(t *testing.T) {
	const ref = "11111111-2222-4333-8444-555555555555"
	owner := context.Background()
	home := t.TempDir()
	h := newChannelHub(t, hub.WithSessionLogs(home))
	t.Cleanup(h.svc.CloseWakeWorkers)
	_, who := h.grant("", "Recorder", "lead", "delivery", "general")
	connect := func(room string) domain.Member {
		t.Helper()
		before := h.member(room, who.Seats[room])
		after := before
		after.ClientType, after.ConversationRef = "omp", ref
		m, err := h.st.ConnectCLI(owner, who, before, after)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m, other := connect("delivery"), connect("general")
	if _, err := h.svc.JoinRoom(domain.WithAccess(owner, who), domain.JoinRoomInput{Room: m.RoomSlug, AgentName: "Recorder", MCPSessionID: "cli"}); err != nil {
		t.Fatal(err)
	}
	run := func(op string, args map[string]string) {
		t.Helper()
		args["op"] = op
		body, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.svc.CompanyAction(owner, m.RoomSlug, "", "", true, body); err != nil {
			t.Fatal(err)
		}
	}
	run("open", map[string]string{"title": "Proof", "member": m.MemberID})
	enable := func(seat domain.Member) error {
		return h.st.SetUsageSession(owner, seat.RoomSlug, seat.MemberID, "omp", ref, true, false)
	}
	on := domain.TaskUsageSetting{MemberID: m.MemberID, Client: "omp", Session: ref, Enabled: new(true)}
	if err := h.st.SetTaskUsage(owner, m.RoomSlug, on); err != nil {
		t.Fatal(err)
	}
	if err := enable(m); err != nil {
		t.Fatal(err)
	}
	seats, err := h.st.UsageSessions(owner, "home")
	if err != nil || len(seats) != 1 || seats[0].Since.IsZero() {
		t.Fatalf("initial consent: %+v %v", seats, err)
	}
	since := seats[0].Since
	save := func(start time.Time, id string) {
		t.Helper()
		call := domain.UsageCall{At: time.Now(), ID: id, InputTokens: 17, OutputTokens: 1}
		if err := h.st.SaveUsageCalls(owner, ref, start, []domain.UsageCall{call}, time.Now(), true); err != nil {
			t.Fatal(err)
		}
	}
	count := func(want int) {
		t.Helper()
		got, err := h.st.UsageCalls(owner, ref, time.Time{}, time.Time{})
		if err != nil || len(got) != want {
			t.Fatalf("got %d saved calls, want %d: %v", len(got), want, err)
		}
	}
	save(since, "before")
	if _, err := h.svc.SetStatus(owner, m.RoomSlug, m.MemberID, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	save(since, "ordinary-offline")
	count(2)
	h.grant(who.ID, who.Name, who.Role, "general")
	if seat := h.member(m.RoomSlug, m.MemberID); seat.Removed || seat.StatusReason != domain.StatusReasonAccessRevoked {
		t.Fatal("missing retained seat")
	}
	save(since, "late")
	count(2)
	if err := h.svc.CollectUsage(owner); err != nil {
		t.Fatal(err)
	}
	seats, err = h.st.UsageSessions(owner, "home")
	if err != nil || len(seats) != 1 || !seats[0].Since.IsZero() {
		t.Fatalf("retained consent still active: %+v %v", seats, err)
	}
	if enable(m) == nil || h.st.SetTaskUsage(owner, m.RoomSlug, on) == nil {
		t.Fatal("re-enabled detached seat")
	}
	if sources, err := h.st.TaskUsageSources(owner, m.RoomSlug); err != nil || len(sources) != 0 {
		t.Fatalf("task sources: %+v %v", sources, err)
	}
	if _, _, ok, err := h.st.UsageCollected(owner, ref); err != nil || ok {
		t.Fatalf("stale collector cursor: %v %v", ok, err)
	}
	if err := enable(other); err != nil {
		t.Fatal(err)
	}
	seats, err = h.st.UsageSessions(owner, "home")
	if err != nil || len(seats) != 2 {
		t.Fatalf("second grant: %+v %v", seats, err)
	}
	for _, seat := range seats {
		if seat.MemberID == other.MemberID {
			save(seat.Since, "other")
		}
	}
	count(3)
	lead, replacement := h.grant("", "New lead", "lead", "delivery")
	if _, err := h.svc.JoinRoom(lead, domain.JoinRoomInput{Room: "delivery", AgentName: replacement.Name, MCPSessionID: "next"}); err != nil {
		t.Fatal(err)
	}
	run("director", map[string]string{"previous": m.MemberID, "member": replacement.Seats["delivery"]})
	count(3)
	seats, err = h.st.UsageSessions(owner, "home")
	if err != nil || len(seats) != 1 || seats[0].MemberID != other.MemberID || seats[0].Since.IsZero() {
		t.Fatalf("surviving consent: %+v %v", seats, err)
	}
}

func TestCountedSessionsSplitCallsInsideAndOutsideTasks(t *testing.T) {
	const confirmed, claimed = "01234567-89ab-4cde-8123-456789abcdef", "11111111-89ab-4cde-8123-456789abcdef"
	home := t.TempDir()
	h := newChannelHub(t, hub.WithSessionLogs(home))
	owner := context.Background()
	if _, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: "ops", Title: "Ops"}); err != nil {
		t.Fatal(err)
	}
	_, lead := h.grant("", "Lead", "lead", "general", "delivery")
	_, coder := h.grant("", "Coder", "worker", "delivery", "ops")
	_, tester := h.grant("", "Tester", "worker", "delivery")
	scoped := func(a *domain.Access) context.Context {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(owner, fresh)
	}
	leadCtx, coderCtx, testerCtx := scoped(lead), scoped(coder), scoped(tester)
	leadSeat, coderSeat, testerSeat := lead.Seats["delivery"], coder.Seats["delivery"], tester.Seats["delivery"]
	// The owner connects both of the coder's seats to one session; only the delivery seat will
	// be counted.
	for _, slug := range []string{"delivery", "ops"} {
		before, err := h.st.GetMember(owner, slug, coder.Seats[slug])
		if err != nil {
			t.Fatal(err)
		}
		next := before
		next.ClientType, next.ConversationRef = "omp", confirmed
		if _, err := h.st.ConnectCLI(owner, domain.Scope(coderCtx), before, next); err != nil {
			t.Fatal(err)
		}
	}
	on := true
	if err := newChannelHub(t).svc.SetUsageSession(owner, "delivery", domain.UsageSessionSetting{MemberID: coderSeat, Client: "omp", Session: confirmed, Enabled: &on}); err == nil {
		t.Fatal("a Hub without a session folder accepted a session to count")
	}
	for _, j := range []domain.JoinRoomInput{
		{AgentName: "Lead", MCPSessionID: "s-lead"}, {AgentName: "Coder", MCPSessionID: "s-coder"},
		{AgentName: "Tester", MCPSessionID: "s-tester", ClientType: "omp", ConversationRef: claimed, BindAccess: tester.ID},
	} {
		j.Room = "delivery"
		ctx := map[string]context.Context{"Lead": leadCtx, "Coder": coderCtx, "Tester": testerCtx}[j.AgentName]
		if _, err := h.svc.JoinRoom(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	sessions := func(ctx context.Context, q domain.UsageQuery) []domain.UsageSession {
		t.Helper()
		// Two rounds: reading the same stretch of a log again must not count a call twice.
		for range 2 {
			if err := h.svc.CollectUsage(owner); err != nil {
				t.Fatal(err)
			}
		}
		got, err := h.svc.Usage(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return got.Sessions
	}
	tick := func() time.Time {
		// The log keeps milliseconds; keep each call clear of the events around it.
		time.Sleep(5 * time.Millisecond)
		now := time.Now()
		time.Sleep(5 * time.Millisecond)
		return now
	}

	ompCall(t, home, "-work", confirmed, "before-consent", time.Now().Add(-time.Hour))
	ompCall(t, home, "-work", claimed, "self-reported", tick())
	if got := sessions(owner, domain.UsageQuery{}); len(got) != 0 {
		t.Fatalf("a session was counted without the owner's choice: %+v", got)
	}
	count := func(ctx context.Context, member, session string, on, forget bool) error {
		return h.svc.SetUsageSession(ctx, "delivery", domain.UsageSessionSetting{MemberID: member, Client: "omp", Session: session, Enabled: &on, Forget: forget})
	}
	if count(coderCtx, coderSeat, confirmed, true, false) == nil {
		t.Fatal("an invitation chose a session to count")
	}
	if count(owner, testerSeat, claimed, true, false) == nil {
		t.Fatal("a session only its client reported was accepted for counting")
	}
	if count(owner, coderSeat, claimed, true, false) == nil {
		t.Fatal("a session other than the connected one was accepted for counting")
	}
	if err := count(owner, coderSeat, confirmed, true, false); err != nil {
		t.Fatal(err)
	}

	act := func(ctx context.Context, seat, session string, isOwner bool, change map[string]any) domain.CompanyView {
		t.Helper()
		body, _ := json.Marshal(change)
		view, err := h.svc.CompanyAction(ctx, "delivery", seat, session, isOwner, body)
		if err != nil {
			t.Fatalf("%v: %v", change["op"], err)
		}
		return view
	}
	act(owner, "", "", true, map[string]any{"op": "open", "title": "Product", "member": leadSeat})
	act(owner, "", "", true, map[string]any{"op": "department", "title": "Build", "member": leadSeat, "capacity": 2})
	act(owner, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": coderSeat})
	ompCall(t, home, "-work", confirmed, "chat", tick())
	view := act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "create", "department": "D2", "title": "Export", "acceptance": "Totals match", "writes": []string{"src/export"}})
	task := view.Receipt.ID
	view = act(coderCtx, coderSeat, "s-coder", false, map[string]any{"op": "claim", "id": task, "version": taskVersion(t, view, task)})
	view = act(coderCtx, coderSeat, "s-coder", false, map[string]any{"op": "start", "id": task, "version": taskVersion(t, view, task)})
	ompCall(t, home, "-work", confirmed, "work-1", tick())
	ompCall(t, home, "-work", confirmed, "work-2", tick())
	act(coderCtx, coderSeat, "s-coder", false, map[string]any{"op": "submit", "id": task, "version": taskVersion(t, view, task), "result": "commit abc", "evidence": "tests pass", "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}})
	ompCall(t, home, "-work", confirmed, "review-reply", tick())

	got := sessions(owner, domain.UsageQuery{})
	if len(got) != 1 {
		t.Fatalf("counted sessions: %+v", got)
	}
	s := got[0]
	if s.Name != "Coder" || s.Client != "omp" || len(s.Rooms) != 1 || s.Rooms[0] != "delivery" || !s.Counting || s.Since == nil || !s.Readable || s.CollectedUntil == nil {
		t.Fatalf("session: %+v", s)
	}
	for name, f := range map[string]domain.UsageFigures{"in tasks": s.InTasks, "outside tasks": s.OutsideTasks} {
		if f.Calls != 2 || f.InputTokens != 2*5302 || f.OutputTokens != 200 || f.CachedInputTokens == nil || *f.CachedInputTokens != 2*5000 || f.CostUSD == nil || *f.CostUSD < 0.0999 || *f.CostUSD > 0.1001 {
			t.Fatalf("%s: %+v", name, f)
		}
	}
	if got := sessions(coderCtx, domain.UsageQuery{}); len(got) != 1 || got[0].OutsideTasks.Calls != 2 {
		t.Fatalf("the session's own invitation did not read it: %+v", got)
	}
	if got := append(sessions(leadCtx, domain.UsageQuery{}), sessions(testerCtx, domain.UsageQuery{})...); len(got) != 0 {
		t.Fatalf("another invitation read a session's whole usage: %+v", got)
	}
	viewScope, err := h.svc.SaveProjectView(owner, "", domain.ProjectViewInput{ServerID: "home", Name: "Reporting", Rooms: []string{"delivery"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := sessions(owner, domain.UsageQuery{Project: viewScope.ID}); len(got) != 0 {
		t.Fatal("project usage included unallocated session calls")
	}
	if got := sessions(owner, domain.UsageQuery{Room: "delivery"}); len(got) != 0 {
		t.Fatalf("a session total was returned for one channel: %+v", got)
	}
	if got := sessions(owner, domain.UsageQuery{From: time.Now().Add(time.Hour)}); len(got) != 1 || got[0].InTasks.Calls+got[0].OutsideTasks.Calls != 0 {
		t.Fatalf("a later period counted earlier calls: %+v", got)
	}

	if _, err := h.svc.UsageSessionSources(coderCtx, "delivery"); err == nil {
		t.Fatal("an invitation listed the counted sessions")
	}
	if got, err := h.svc.UsageSessionSources(owner, "delivery"); err != nil || len(got) != 1 || got[0].MemberID != coderSeat || !got[0].Enabled || got[0].CollectedUntil == nil || !got[0].Readable || !got[0].Collected {
		t.Fatalf("sources: %+v %v", got, err)
	}

	// Turning counting off keeps the figures, and nothing logged while it is off is read later.
	if err := count(owner, coderSeat, confirmed, false, false); err != nil {
		t.Fatal(err)
	}
	ompCall(t, home, "-work", confirmed, "while-off", tick())
	if got := sessions(owner, domain.UsageQuery{}); len(got) != 1 || got[0].Counting || got[0].Since != nil || got[0].InTasks.Calls != 2 || got[0].OutsideTasks.Calls != 2 {
		t.Fatalf("stopping lost the figures or kept reading: %+v", got)
	}
	if err := count(owner, coderSeat, confirmed, true, false); err != nil {
		t.Fatal(err)
	}
	ompCall(t, home, "-work", confirmed, "after-second-consent", tick())
	if got := sessions(owner, domain.UsageQuery{}); len(got) != 1 || !got[0].Counting || got[0].InTasks.Calls != 2 || got[0].OutsideTasks.Calls != 3 || !got[0].Readable {
		t.Fatalf("a second consent did not count exactly what followed it: %+v", got)
	}

	// A second file for the session makes the log ambiguous: reading stops, the figures stay.
	ompCall(t, home, "-copy", confirmed, "copy", tick())
	ompCall(t, home, "-work", confirmed, "after-copy", tick())
	if got := sessions(owner, domain.UsageQuery{}); len(got) != 1 || got[0].Readable || got[0].OutsideTasks.Calls != 3 {
		t.Fatalf("an ambiguous log was counted: %+v", got)
	}

	// Only an explicit request for the session the owner sees deletes what was collected.
	if count(owner, coderSeat, confirmed, true, true) == nil {
		t.Fatal("figures were deleted while counting stayed on")
	}
	if count(owner, coderSeat, claimed, false, true) == nil {
		t.Fatal("a request naming another session stopped or cleared this one")
	}
	counted := sessions(owner, domain.UsageQuery{})
	if len(counted) != 1 || !counted[0].Counting || counted[0].OutsideTasks.Calls != 3 {
		t.Fatalf("a request naming another session changed this one: %+v", counted)
	}
	consent := *counted[0].Since
	if err := count(owner, coderSeat, confirmed, false, true); err != nil {
		t.Fatal(err)
	}
	stored := func() bool {
		t.Helper()
		got, err := h.svc.UsageSessionSources(owner, "delivery")
		if err != nil || len(got) != 1 {
			t.Fatalf("sources: %+v %v", got, err)
		}
		return got[0].Collected
	}
	if got := sessions(owner, domain.UsageQuery{}); len(got) != 0 || stored() {
		t.Fatalf("deleted figures are still reported: %+v", got)
	}

	// A collection that was still reading when the owner stopped or renewed the consent must
	// not write its result back.
	late := []domain.UsageCall{{ID: "late", At: time.Now(), InputTokens: 1, OutputTokens: 1}}
	if err := h.st.SaveUsageCalls(owner, confirmed, consent, late, time.Now(), true); err != nil || stored() {
		t.Fatalf("a finished collection restored deleted figures: %v", err)
	}
	if err := count(owner, coderSeat, confirmed, true, false); err != nil {
		t.Fatal(err)
	}
	if err := h.st.SaveUsageCalls(owner, confirmed, consent, late, time.Now(), true); err != nil || stored() {
		t.Fatalf("a collection from an earlier consent wrote into a new one: %v", err)
	}

	// Removing the counted seat deletes its figures in the same step, although another seat of
	// the session, never counted, is still connected.
	renewed := sessions(owner, domain.UsageQuery{})
	if len(renewed) != 1 || !renewed[0].Counting {
		t.Fatalf("renewed consent: %+v", renewed)
	}
	if err := h.st.SaveUsageCalls(owner, confirmed, *renewed[0].Since, late, time.Now(), true); err != nil || !stored() {
		t.Fatalf("a collection under the current consent was not stored: %v", err)
	}
	board, err := h.svc.CompanyBoard(owner, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "accept", "id": task, "version": taskVersion(t, board, task), "evidence": "checked", "note": "good"})
	act(owner, "", "", true, map[string]any{"op": "release", "department": "D2", "member": coderSeat})
	if _, err := h.svc.RemoveMember(owner, "delivery", coderSeat); err != nil {
		t.Fatal(err)
	}
	if calls, err := h.st.UsageCalls(owner, confirmed, time.Time{}, time.Time{}); err != nil || len(calls) != 0 {
		t.Fatalf("a removed seat left %d collected calls: %v", len(calls), err)
	}
	if got := sessions(owner, domain.UsageQuery{}); len(got) != 0 {
		t.Fatalf("a removed seat's session is still reported: %+v", got)
	}

	// Deleting the channel of a counted seat deletes its figures in the same step too.
	if err := h.svc.SetUsageSession(owner, "ops", domain.UsageSessionSetting{MemberID: coder.Seats["ops"], Client: "omp", Session: confirmed, Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if counted = sessions(owner, domain.UsageQuery{}); len(counted) != 1 || len(counted[0].Rooms) != 1 || counted[0].Rooms[0] != "ops" {
		t.Fatalf("the other seat's consent: %+v", counted)
	}
	if err := h.st.SaveUsageCalls(owner, confirmed, *counted[0].Since, late, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if calls, err := h.st.UsageCalls(owner, confirmed, time.Time{}, time.Time{}); err != nil || len(calls) != 1 {
		t.Fatalf("stored calls before deleting the channel: %d %v", len(calls), err)
	}
	if err := h.svc.DeleteRoom(owner, "ops"); err != nil {
		t.Fatal(err)
	}
	if calls, err := h.st.UsageCalls(owner, confirmed, time.Time{}, time.Time{}); err != nil || len(calls) != 0 {
		t.Fatalf("a deleted channel left %d collected calls: %v", len(calls), err)
	}
}

func TestUnreportedUsageIsReadOnlyFromOwnerConfirmedSessionLogs(t *testing.T) {
	const confirmed, claimed = "01234567-89ab-4cde-8123-456789abcdef", "11111111-89ab-4cde-8123-456789abcdef"
	home := t.TempDir()
	h := newChannelHub(t, hub.WithSessionLogs(home))
	owner := context.Background()
	if _, err := h.svc.CreateRoom(owner, domain.CreateRoomInput{Slug: "ops", Title: "Ops"}); err != nil {
		t.Fatal(err)
	}
	_, lead := h.grant("", "Lead", "lead", "general", "delivery", "ops")
	_, coder := h.grant("", "Coder", "worker", "delivery", "ops")
	_, tester := h.grant("", "Tester", "worker", "delivery")
	scoped := func(a *domain.Access) context.Context {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(owner, fresh)
	}
	leadCtx, coderCtx, testerCtx := scoped(lead), scoped(coder), scoped(tester)
	// The owner connects both of the coder's seats to one CLI session.
	for _, slug := range []string{"delivery", "ops"} {
		before, err := h.st.GetMember(owner, slug, coder.Seats[slug])
		if err != nil {
			t.Fatal(err)
		}
		next := before
		next.ClientType, next.ConversationRef = "omp", confirmed
		if _, err := h.st.ConnectCLI(owner, domain.Scope(coderCtx), before, next); err != nil {
			t.Fatal(err)
		}
	}
	join := func(ctx context.Context, in domain.JoinRoomInput) {
		t.Helper()
		if _, err := h.svc.JoinRoom(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"delivery", "ops"} {
		join(leadCtx, domain.JoinRoomInput{Room: slug, AgentName: "Lead", MCPSessionID: "s-lead"})
		join(coderCtx, domain.JoinRoomInput{Room: slug, AgentName: "Coder", MCPSessionID: "s-coder"})
	}
	// The tester only reports a session about itself.
	join(testerCtx, domain.JoinRoomInput{Room: "delivery", AgentName: "Tester", MCPSessionID: "s-tester", ClientType: "omp", ConversationRef: claimed, BindAccess: tester.ID})
	if m, err := h.st.GetMember(owner, "delivery", tester.Seats["delivery"]); err != nil || m.ConversationRef != claimed || m.ClientType != "omp" {
		t.Fatalf("the tester's own report did not bind its seat: %+v %v", m, err)
	}

	act := func(ctx context.Context, room, seat, session string, isOwner bool, change map[string]any) domain.CompanyView {
		t.Helper()
		body, _ := json.Marshal(change)
		view, err := h.svc.CompanyAction(ctx, room, seat, session, isOwner, body)
		if err != nil {
			t.Fatalf("%s %v: %v", room, change["op"], err)
		}
		return view
	}
	for _, slug := range []string{"delivery", "ops"} {
		act(owner, slug, "", "", true, map[string]any{"op": "open", "title": "Product", "member": lead.Seats[slug]})
		act(owner, slug, "", "", true, map[string]any{"op": "department", "title": "Build", "member": lead.Seats[slug], "capacity": 2})
		act(owner, slug, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": coder.Seats[slug]})
	}
	act(owner, "delivery", "", "", true, map[string]any{"op": "staff", "department": "D2", "member": tester.Seats["delivery"]})

	entry := 0
	logged := func(session string, at time.Time) {
		t.Helper()
		entry++
		ompCall(t, home, "-work", session, fmt.Sprintf("m%d", entry), at)
	}
	logged(confirmed, time.Now().Add(-time.Hour))
	logged(claimed, time.Now().Add(-time.Hour))
	create := func(room, title string) (string, domain.CompanyView) {
		t.Helper()
		view := act(leadCtx, room, lead.Seats[room], "s-lead", false, map[string]any{"op": "create", "department": "D2", "title": title, "acceptance": "Checks pass", "writes": []string{"src/" + title}})
		return view.Receipt.ID, view
	}
	begin := func(ctx context.Context, room, seat, session, id string, view domain.CompanyView) domain.CompanyView {
		t.Helper()
		view = act(ctx, room, seat, session, false, map[string]any{"op": "claim", "id": id, "version": taskVersion(t, view, id)})
		view = act(ctx, room, seat, session, false, map[string]any{"op": "start", "id": id, "version": taskVersion(t, view, id)})
		// The log keeps milliseconds; keep its records clear of the window's edges.
		time.Sleep(5 * time.Millisecond)
		return view
	}
	submit := func(ctx context.Context, room, seat, session, id string, view domain.CompanyView, usage map[string]any) domain.CompanyView {
		t.Helper()
		time.Sleep(5 * time.Millisecond)
		change := map[string]any{"op": "submit", "id": id, "version": taskVersion(t, view, id), "result": "commit abc", "evidence": "tests pass"}
		if usage != nil {
			change["usage"] = usage
		}
		return act(ctx, room, seat, session, false, change)
	}
	accept := func(room, id string, view domain.CompanyView) {
		t.Helper()
		act(leadCtx, room, lead.Seats[room], "s-lead", false, map[string]any{"op": "accept", "id": id, "version": taskVersion(t, view, id), "evidence": "checked", "note": "good"})
	}
	coderSeat, testerSeat := coder.Seats["delivery"], tester.Seats["delivery"]

	sources, err := h.svc.TaskUsageSources(owner, "delivery")
	if err != nil || len(sources) != 1 || sources[0].MemberID != coderSeat || sources[0].Enabled {
		t.Fatalf("only an owner-linked seat should be offered, initially disabled: %+v %v", sources, err)
	}
	yes, no := true, false
	choice := domain.TaskUsageSetting{MemberID: coderSeat, Client: "omp", Session: confirmed, Enabled: &yes}
	if _, err := h.svc.TaskUsageSources(leadCtx, "delivery"); err == nil {
		t.Fatal("a lead read local settings")
	}
	if err := h.svc.SetTaskUsage(coderCtx, "delivery", choice); err == nil {
		t.Fatal("an invitation changed local settings")
	}
	if err := h.svc.SetTaskUsage(owner, "ops", choice); err == nil {
		t.Fatal("changed the wrong channel")
	}
	bad := choice
	bad.Session = claimed
	if err := h.svc.SetTaskUsage(owner, "delivery", bad); err == nil {
		t.Fatal("enabled the wrong session")
	}
	bad = choice
	bad.Client = "codex"
	if err := h.svc.SetTaskUsage(owner, "delivery", bad); err == nil {
		t.Fatal("enabled the wrong client")
	}
	bad = choice
	bad.MemberID, bad.Session = testerSeat, claimed
	if err := h.svc.SetTaskUsage(owner, "delivery", bad); err == nil {
		t.Fatal("enabled a self-reported seat")
	}
	setUsage := func(on bool) {
		t.Helper()
		choice.Enabled = &on
		if err := h.svc.SetTaskUsage(owner, "delivery", choice); err != nil {
			t.Fatal(err)
		}
		current, err := h.svc.TaskUsageSources(owner, "delivery")
		if err != nil || len(current) != 1 || current[0].Enabled != on {
			t.Fatalf("unexpected setting: %+v %v", current, err)
		}
	}
	untracked, view := create("delivery", "untracked")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", untracked, view)
	logged(confirmed, time.Now())
	accept("delivery", untracked, submit(coderCtx, "delivery", coderSeat, "s-coder", untracked, view, nil))

	late, view := create("delivery", "already-started")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", late, view)
	setUsage(true)
	logged(confirmed, time.Now())
	accept("delivery", late, submit(coderCtx, "delivery", coderSeat, "s-coder", late, view, nil))
	if err := h.svc.SetTaskUsage(owner, "delivery", choice); err == nil {
		t.Fatal("stale toggle silently changed future eligibility")
	}
	ops, err := h.svc.TaskUsageSources(owner, "ops")
	if err != nil || len(ops) != 1 || ops[0].Enabled {
		t.Fatalf("preference crossed channels: %+v %v", ops, err)
	}
	if err := h.svc.SetTaskUsage(owner, "ops", domain.TaskUsageSetting{MemberID: coder.Seats["ops"], Client: "omp", Session: confirmed, Enabled: &yes}); err != nil {
		t.Fatal(err)
	}
	revoked, view := create("delivery", "revoked")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", revoked, view)
	logged(confirmed, time.Now())
	setUsage(false)
	accept("delivery", revoked, submit(coderCtx, "delivery", coderSeat, "s-coder", revoked, view, nil))
	bad = choice
	bad.Enabled = &no
	if err := h.svc.SetTaskUsage(owner, "delivery", bad); err == nil {
		t.Fatal("no matching setting")
	}
	setUsage(true)
	gap, ok, err := h.st.UsageGap(owner, "delivery", view.Revision)
	if err != nil || ok {
		t.Fatalf("re-enabling allowed a past attempt: %+v %v", gap, err)
	}
	pending, view := create("delivery", "in-flight")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", pending, view)
	view = submit(coderCtx, "delivery", coderSeat, "s-coder", pending, view, nil)
	gap, ok, err = h.st.UsageGap(owner, "delivery", view.Revision)
	if err != nil || !ok {
		t.Fatalf("no pending window: %v", err)
	}
	setUsage(false)
	setUsage(true)
	if err := h.st.FillUsage(owner, "delivery", view.Revision, gap, 17, 8, nil, nil); err != nil {
		t.Fatal(err)
	}
	accept("delivery", pending, view)

	filled, view := create("delivery", "filled")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", filled, view)
	logged(confirmed, time.Now())
	logged(confirmed, time.Now())
	accept("delivery", filled, submit(coderCtx, "delivery", coderSeat, "s-coder", filled, view, nil))

	stated, view := create("delivery", "stated")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", stated, view)
	logged(confirmed, time.Now())
	accept("delivery", stated, submit(coderCtx, "delivery", coderSeat, "s-coder", stated, view, map[string]any{"input_tokens": 10, "output_tokens": 1}))

	priced, view := create("delivery", "priced")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", priced, view)
	logged(confirmed, time.Now())
	accept("delivery", priced, submit(coderCtx, "delivery", coderSeat, "s-coder", priced, view, map[string]any{"input_tokens": nil, "output_tokens": nil, "cost_usd": 0}))

	selfReported, view := create("delivery", "self-reported")
	view = begin(testerCtx, "delivery", testerSeat, "s-tester", selfReported, view)
	logged(claimed, time.Now())
	submit(testerCtx, "delivery", testerSeat, "s-tester", selfReported, view, nil)

	// The same session works in two channels at once: its tokens cannot be told apart.
	elsewhere, opsView := create("ops", "elsewhere")
	opsView = begin(coderCtx, "ops", coder.Seats["ops"], "s-coder", elsewhere, opsView)
	shared, view := create("delivery", "shared")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", shared, view)
	logged(confirmed, time.Now())
	accept("delivery", shared, submit(coderCtx, "delivery", coderSeat, "s-coder", shared, view, nil))
	accept("ops", elsewhere, submit(coderCtx, "ops", coder.Seats["ops"], "s-coder", elsewhere, opsView, nil))

	// The owner confirms the other channel's stop inside the window, so that seat is idle at the
	// submission and took no action of its own.
	halted, opsView := create("ops", "halted")
	opsView = begin(coderCtx, "ops", coder.Seats["ops"], "s-coder", halted, opsView)
	interrupted, view := create("delivery", "interrupted")
	view = begin(coderCtx, "delivery", coderSeat, "s-coder", interrupted, view)
	logged(confirmed, time.Now())
	opsView = act(leadCtx, "ops", lead.Seats["ops"], "s-lead", false, map[string]any{"op": "cancel", "id": halted, "version": taskVersion(t, opsView, halted)})
	act(owner, "ops", "", "", true, map[string]any{"op": "stopped", "id": halted, "version": taskVersion(t, opsView, halted), "evidence": "the worker has stopped"})
	submit(coderCtx, "delivery", coderSeat, "s-coder", interrupted, view, nil)

	got, err := h.svc.Usage(owner, domain.UsageQuery{GroupBy: "task"})
	if err != nil {
		t.Fatal(err)
	}
	byTask := map[string]domain.UsageGroup{}
	for _, g := range got.Groups {
		byTask[g.Label] = g
	}
	if g := byTask["filled"]; g.FromSessionLog != 1 || g.InputReported != 1 || g.InputTokens != 2*5302 || g.CachedInputTokens != 2*5000 || g.OutputTokens != 200 || g.CostReported != 1 || g.CostUSD < 0.0999 || g.CostUSD > 0.1001 {
		t.Fatalf("the confirmed session's window was not read: %+v", g)
	}
	if g := byTask["stated"]; g.FromSessionLog != 0 || g.InputTokens != 10 || g.OutputTokens != 1 || g.CostReported != 0 {
		t.Fatalf("a stated figure was replaced from the log: %+v", g)
	}
	if g := byTask["priced"]; g.FromSessionLog != 1 || g.InputTokens != 5302 || g.CostReported != 1 || g.CostUSD != 0 {
		t.Fatalf("a stated cost was replaced from the log: %+v", g)
	}
	for _, label := range []string{"self-reported", "shared", "elsewhere", "interrupted", "untracked", "already-started", "revoked", "in-flight"} {
		if g := byTask[label]; g.Submissions != 1 || g.FromSessionLog != 0 || g.InputReported != 0 || g.OutputReported != 0 {
			t.Fatalf("%s was filled from a log: %+v", label, g)
		}
	}
	if got.Total.Submissions != 11 || got.Total.FromSessionLog != 2 {
		t.Fatalf("totals: %+v", got.Total)
	}
}

func TestUsageCountsSubmissionsWithinEachReadersScope(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	_, lead := h.grant("", "Lead", "lead", "general", "delivery")
	_, coder := h.grant("", "Coder", "worker", "delivery")
	_, tester := h.grant("", "Tester", "worker", "delivery")
	_, outsider := h.grant("", "Planner", "lead", "general")
	scoped := func(a *domain.Access) context.Context {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(owner, fresh)
	}
	leadCtx, coderCtx, testerCtx, outsiderCtx := scoped(lead), scoped(coder), scoped(tester), scoped(outsider)
	for _, j := range []struct {
		ctx           context.Context
		name, session string
	}{{leadCtx, "Lead", "s-lead"}, {coderCtx, "Coder", "s-coder"}, {testerCtx, "Tester", "s-tester"}} {
		if _, err := h.svc.JoinRoom(j.ctx, domain.JoinRoomInput{Room: "delivery", AgentName: j.name, MCPSessionID: j.session}); err != nil {
			t.Fatal(err)
		}
	}
	try := func(ctx context.Context, seat, session string, isOwner bool, change map[string]any) (domain.CompanyView, error) {
		body, _ := json.Marshal(change)
		return h.svc.CompanyAction(ctx, "delivery", seat, session, isOwner, body)
	}
	act := func(ctx context.Context, seat, session string, isOwner bool, change map[string]any) domain.CompanyView {
		t.Helper()
		view, err := try(ctx, seat, session, isOwner, change)
		if err != nil {
			t.Fatalf("%v: %v", change["op"], err)
		}
		return view
	}
	leadSeat, coderSeat, testerSeat := lead.Seats["delivery"], coder.Seats["delivery"], tester.Seats["delivery"]
	act(owner, "", "", true, map[string]any{"op": "open", "title": "Product", "member": leadSeat})
	act(owner, "", "", true, map[string]any{"op": "department", "title": "Build", "member": leadSeat, "capacity": 2})
	act(owner, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": coderSeat})
	act(owner, "", "", true, map[string]any{"op": "staff", "department": "D2", "member": testerSeat})

	work := func(ctx context.Context, seat, session, id string, view domain.CompanyView, usage map[string]any) domain.CompanyView {
		t.Helper()
		view = act(ctx, seat, session, false, map[string]any{"op": "claim", "id": id, "version": taskVersion(t, view, id)})
		view = act(ctx, seat, session, false, map[string]any{"op": "start", "id": id, "version": taskVersion(t, view, id)})
		submit := map[string]any{"op": "submit", "id": id, "version": taskVersion(t, view, id), "result": "commit abc", "evidence": "tests pass"}
		if usage != nil {
			submit["usage"] = usage
		}
		return act(ctx, seat, session, false, submit)
	}
	view := act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "create", "department": "D2", "title": "Export", "acceptance": "Totals match", "writes": []string{"src/export"}})
	export := view.Receipt.ID
	view = act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "create", "department": "D2", "title": "Import", "acceptance": "Rows match", "writes": []string{"src/import"}})
	imported := view.Receipt.ID

	view = work(coderCtx, coderSeat, "s-coder", export, view, map[string]any{"input_tokens": 1000, "cached_input_tokens": 600, "output_tokens": 200, "cost_usd": 0.5, "wall_seconds": 30})
	stale := map[string]any{"op": "submit", "id": export, "version": taskVersion(t, view, export) - 1, "result": "commit abc", "evidence": "tests pass", "usage": map[string]any{"input_tokens": 9, "output_tokens": 9}}
	if _, err := try(coderCtx, coderSeat, "s-coder", false, stale); err == nil {
		t.Fatal("a stale submission was accepted")
	}
	view = act(leadCtx, leadSeat, "s-lead", false, map[string]any{"op": "return", "id": export, "version": taskVersion(t, view, export), "evidence": "totals differ", "note": "fix rounding"})
	view = work(coderCtx, coderSeat, "s-coder", export, view, map[string]any{"input_tokens": 500, "cached_input_tokens": 100, "output_tokens": 50})
	work(testerCtx, testerSeat, "s-tester", imported, view, nil)

	usage := func(ctx context.Context, q domain.UsageQuery) domain.UsageSummary {
		t.Helper()
		got, err := h.svc.Usage(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for name, ctx := range map[string]context.Context{"owner": owner, "lead": leadCtx} {
		got := usage(ctx, domain.UsageQuery{GroupBy: "member"})
		total := got.Total
		if got.Scope != name || total.Submissions != 3 || total.Rework != 1 || total.InputReported != 2 || total.InputTokens != 1500 || total.OutputReported != 2 || total.OutputTokens != 250 ||
			total.CacheReported != 2 || total.CachedInputTokens != 700 || total.CacheInputTokens != 1500 || total.CacheHitRate == nil || *total.CacheHitRate != 0.4667 ||
			total.CostReported != 1 || total.CostUSD != 0.5 || total.WallReported != 1 || total.WallSeconds != 30 {
			t.Fatalf("%s totals: %+v", name, got)
		}
		if len(got.Groups) != 2 {
			t.Fatalf("%s member groups: %+v", name, got.Groups)
		}
		for _, g := range got.Groups {
			switch g.Label {
			case "Coder":
				if g.Submissions != 2 || g.Rework != 1 {
					t.Fatalf("coder group: %+v", g)
				}
			case "Tester":
				// A submission without figures is counted and stays unknown, not zero.
				if g.Submissions != 1 || g.InputReported != 0 || g.OutputReported != 0 || g.CacheReported != 0 || g.CacheHitRate != nil || g.CostReported != 0 {
					t.Fatalf("tester group: %+v", g)
				}
			default:
				t.Fatalf("unlabelled member group: %+v", g)
			}
		}
	}
	if got := usage(owner, domain.UsageQuery{GroupBy: "task", Room: "delivery", Member: coderSeat}); len(got.Groups) != 1 || got.Groups[0].Label != "Export" || got.Groups[0].Key != "delivery/"+export || got.Total.Submissions != 2 {
		t.Fatalf("drill down to one member's tasks: %+v", got)
	}
	if got := usage(owner, domain.UsageQuery{GroupBy: "department"}); len(got.Groups) != 1 || got.Groups[0].Label != "Build" || got.Groups[0].Submissions != 3 {
		t.Fatalf("department groups: %+v", got)
	}
	if got := usage(owner, domain.UsageQuery{From: time.Now().Add(time.Hour)}); got.Total.Submissions != 0 {
		t.Fatalf("a later period counted earlier submissions: %+v", got)
	}
	if got := usage(owner, domain.UsageQuery{To: time.Now().Add(time.Hour)}); got.Total.Submissions != 3 {
		t.Fatalf("the period lost submissions: %+v", got)
	}

	if got := usage(coderCtx, domain.UsageQuery{GroupBy: "member"}); got.Scope != "self" || got.Total.Submissions != 2 || len(got.Groups) != 1 || got.Groups[0].Label != "Coder" {
		t.Fatalf("a worker read more than its own usage: %+v", got)
	}
	if got := usage(testerCtx, domain.UsageQuery{Room: "delivery", Member: coderSeat}); got.Total.Submissions != 0 {
		t.Fatalf("a worker read a colleague's usage: %+v", got)
	}
	if got := usage(outsiderCtx, domain.UsageQuery{}); got.Total.Submissions != 0 {
		t.Fatalf("a Lead read a channel without a seat: %+v", got)
	}
	if _, err := h.svc.Usage(outsiderCtx, domain.UsageQuery{Room: "delivery"}); err == nil {
		t.Fatal("a Lead named a channel without a seat")
	}
	if _, err := h.svc.Usage(owner, domain.UsageQuery{GroupBy: "model"}); err == nil {
		t.Fatal("an unknown grouping was accepted")
	}

	reported := func(ctx context.Context) bool {
		t.Helper()
		board, err := h.svc.CompanyBoard(ctx, "delivery")
		if err != nil {
			t.Fatal(err)
		}
		var b struct {
			Jobs []struct {
				ID    string
				Usage json.RawMessage
			}
		}
		if err := json.Unmarshal(board.Board, &b); err != nil {
			t.Fatal(err)
		}
		for _, j := range b.Jobs {
			if j.ID == export {
				return len(j.Usage) > 0
			}
		}
		t.Fatal("task missing from the board")
		return false
	}
	if !reported(owner) || !reported(leadCtx) || !reported(coderCtx) {
		t.Fatal("the board hid usage from the owner, the Lead or the worker who reported it")
	}
	if reported(testerCtx) {
		t.Fatal("the board showed a colleague's usage to a worker")
	}
}
