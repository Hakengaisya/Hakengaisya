package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// D50: an unaddressed human message wakes the channel's duty pool (its duty group and priority
// groups), falls back to every AI when nobody on duty is available, and never wakes mentions-only
// seats except by name.
func TestDutyRouting(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "duty.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	names := []string{"Alpha", "Beta", "Gamma", "Delta"}
	access := map[string]string{}
	seat := map[string]string{}
	for _, name := range names {
		key, err := st.SaveAccess(ctx, "", domain.Access{Name: name, Role: "lead", ServerID: "home", Channels: []string{"general"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := st.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		access[name], seat[name] = a.ID, a.Seats["general"]
		if _, _, err := st.SetMemberStatus(ctx, "general", seat[name], domain.StatusListening); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := st.EnsureHumanMember(ctx, "general", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]domain.AccessGroup{}
	saveGroup := func(name, wake string, members ...string) {
		t.Helper()
		g := groups[name]
		g.ServerID, g.Name, g.Wake, g.AccessIDs = "home", name, wake, nil
		for _, m := range members {
			g.AccessIDs = append(g.AccessIDs, access[m])
		}
		saved, err := st.SaveGroup(ctx, g.ID, g, false)
		if err != nil {
			t.Fatalf("save group %s: %v", name, err)
		}
		groups[name] = saved
	}
	setRoom := func(in domain.UpdateRoomInput) error {
		_, _, err := st.UpdateRoom(ctx, "general", in)
		return err
	}
	ptr := func(s string) *string { return &s }
	setStatus := func(name string, status domain.MemberStatus) {
		t.Helper()
		if _, _, err := st.SetMemberStatus(ctx, "general", seat[name], status); err != nil {
			t.Fatal(err)
		}
	}
	// The stored message, read back, decides waking for server wakes, waits and the CLI alike.
	stored := func(seq int64) domain.Message {
		t.Helper()
		res, err := st.ReadMessages(ctx, domain.ReadMessagesInput{Room: "general", AfterSeq: seq - 1, Limit: 1})
		if err != nil || len(res.Messages) != 1 {
			t.Fatalf("read #%d: %+v %v", seq, res, err)
		}
		return res.Messages[0]
	}
	woken := func(m domain.Message) []string {
		var out []string
		for _, name := range names {
			member, err := st.GetMember(ctx, "general", seat[name])
			if err != nil {
				t.Fatal(err)
			}
			if domain.MessageWakesMember(m, member) {
				out = append(out, name)
			}
		}
		return out
	}
	post := func(content string, replyTo *int64) domain.Message {
		t.Helper()
		res, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: owner.MemberID, Content: content, ReplyToSeq: replyTo})
		if err != nil || !res.Posted {
			t.Fatalf("post %q: %+v %v", content, res, err)
		}
		return stored(res.Message.Seq)
	}
	expect := func(step string, m domain.Message, fallback bool, want ...string) {
		t.Helper()
		if got := woken(m); !slices.Equal(got, want) {
			t.Fatalf("%s: woken %v, want %v (routed %v)", step, got, want, m.RoutedTo)
		}
		if m.DutyFallback != fallback {
			t.Fatalf("%s: duty_fallback %v, want %v", step, m.DutyFallback, fallback)
		}
	}

	// Without any group setting, a duty channel keeps the D45 behavior and stores no routing.
	m := post("Plan the release", nil)
	if m.RoutedTo != nil {
		t.Fatalf("unconfigured channel stored routing %v", m.RoutedTo)
	}
	expect("unconfigured", m, false, "Alpha", "Beta", "Gamma", "Delta")

	// A mentions-only group is skipped by the broad wake but still answers its name and @all.
	saveGroup("Quiet", domain.WakeMentions, "Beta")
	expect("mentions-only seat", post("Any blockers?", nil), false, "Alpha", "Gamma", "Delta")
	expect("named", post("@Beta are you there?", nil), false, "Beta")
	expect("@all", post("@all standup", nil), false, "Alpha", "Beta", "Gamma", "Delta")

	// The channel's duty group answers alone.
	saveGroup("Duty", "", "Alpha")
	if err := setRoom(domain.UpdateRoomInput{DutyGroup: ptr(groups["Duty"].ID)}); err != nil {
		t.Fatal(err)
	}
	if room, err := st.GetRoom(ctx, "general"); err != nil || room.DutyGroupName != "Duty" {
		t.Fatalf("duty group name not returned: %+v %v", room, err)
	}
	expect("duty group", post("Who takes the installer?", nil), false, "Alpha")

	// A reply to an agent still reaches only that agent.
	delta, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: seat["Delta"], Content: "I can take it"})
	if err != nil {
		t.Fatal(err)
	}
	expect("reply to Delta", post("Yes, please", &delta.Message.Seq), false, "Delta")

	// Nobody on duty available: every AI except the mentions-only seat, marked as a fallback.
	setStatus("Alpha", domain.StatusOffline)
	fallback := post("Anyone?", nil)
	expect("duty offline", fallback, true, "Alpha", "Gamma", "Delta")

	// A priority group is on duty in every channel it sits in.
	saveGroup("Desk", domain.WakePriority, "Gamma")
	expect("priority", post("Status?", nil), false, "Gamma")

	// The channel's duty group overrides a mentions-only setting on its member.
	saveGroup("Duty", "", "Alpha", "Beta")
	expect("duty overrides mentions", post("Next step?", nil), false, "Beta", "Gamma")

	// Editing recomputes the routing from the current state.
	setStatus("Alpha", domain.StatusListening)
	edited, err := st.EditMessage(ctx, domain.EditMessageInput{Room: "general", Seq: fallback.Seq, MemberID: owner.MemberID, Content: "Anyone around?"})
	if err != nil {
		t.Fatal(err)
	}
	expect("edited", stored(edited.Seq), false, "Alpha", "Beta", "Gamma")

	// Everyone mode ignores duty but still skips mentions-only seats.
	saveGroup("Duty", "", "Alpha")
	if err := setRoom(domain.UpdateRoomInput{ReplyMode: ptr(domain.ReplyModeEveryone)}); err != nil {
		t.Fatal(err)
	}
	expect("everyone", post("Thoughts?", nil), false, "Alpha", "Gamma", "Delta")
	// Levels combine to the most permissive: Gamma is in Quiet and in the priority group Desk.
	saveGroup("Quiet", domain.WakeMentions, "Alpha", "Beta", "Gamma", "Delta")
	expect("priority beats mentions", post("Still there?", nil), false, "Gamma")
	saveGroup("Desk", domain.WakePriority)
	if m := post("Quiet room", nil); !m.MentionsOnly {
		t.Fatalf("all mentions-only seats: stored %+v", m)
	} else {
		expect("all mentions-only", m, false)
	}
	// Duty configured but unavailable, and every other AI mentions-only: a fallback that wakes nobody.
	if err := setRoom(domain.UpdateRoomInput{ReplyMode: ptr(domain.ReplyModeDuty)}); err != nil {
		t.Fatal(err)
	}
	setStatus("Alpha", domain.StatusOffline)
	if m := post("Nobody to wake", nil); !m.MentionsOnly {
		t.Fatalf("fallback with only mentions-only seats: stored %+v", m)
	} else {
		expect("fallback wakes nobody", m, true)
	}
	setStatus("Alpha", domain.StatusListening)

	// Mentions-only channel: nobody.
	if err := setRoom(domain.UpdateRoomInput{ReplyMode: ptr(domain.ReplyModeMentions)}); err != nil {
		t.Fatal(err)
	}
	expect("mentions channel", post("FYI", nil), false)

	// Invalid settings are rejected; deleting the duty group clears the channel setting.
	if err := setRoom(domain.UpdateRoomInput{DutyGroup: ptr("group_unknown")}); err == nil {
		t.Fatal("unknown duty group accepted")
	}
	other, err := st.SaveServer(ctx, "", "Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := st.SaveGroup(ctx, "", domain.AccessGroup{ServerID: other.ID, Tag: domain.Tag{Name: "Foreign"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := setRoom(domain.UpdateRoomInput{DutyGroup: ptr(foreign.ID)}); err == nil {
		t.Fatal("duty group from another server accepted")
	}
	if _, err := st.SaveGroup(ctx, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Loud"}, Wake: "always"}, false); err == nil {
		t.Fatal("invalid wake level accepted")
	}
	if _, err := st.SaveGroup(ctx, groups["Duty"].ID, groups["Duty"], true); err != nil {
		t.Fatal(err)
	}
	room, err := st.GetRoom(ctx, "general")
	if err != nil || room.DutyGroup != "" {
		t.Fatalf("deleted duty group still set: %+v %v", room, err)
	}
}
