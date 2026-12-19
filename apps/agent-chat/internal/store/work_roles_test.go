package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// D50: a seat's work roles are the union of its groups' sets, or its invitation role's defaults when
// none of its groups sets any. They decide roadmap edits, the board's review seats and the
// commit-time recheck of a company change.
func TestGroupWorkRoles(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "work.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	access, digest := map[string]*domain.Access{}, map[string]string{}
	for _, in := range []struct{ name, role string }{{"Lead", "lead"}, {"Narrowed", "lead"}, {"Planner", "worker"}, {"Worker", "worker"}} {
		key, err := st.SaveAccess(ctx, "", domain.Access{Name: in.name, Role: in.role, ServerID: "home", Channels: []string{"general"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		digest[in.name] = domain.KeyHash(key)
		if access[in.name], err = st.ResolveAccess(ctx, digest[in.name]); err != nil {
			t.Fatal(err)
		}
	}
	group := func(name string, work *[]string, members ...string) domain.AccessGroup {
		t.Helper()
		g := domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: name}, Work: work}
		for _, m := range members {
			g.AccessIDs = append(g.AccessIDs, access[m].ID)
		}
		saved, err := st.SaveGroup(ctx, "", g, false)
		if err != nil {
			t.Fatalf("save group %s: %v", name, err)
		}
		return saved
	}
	for _, bad := range [][]string{{"plan", "plan"}, {"approve"}} {
		if _, err := st.SaveGroup(ctx, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Bad"}, Work: &bad}, false); err == nil {
			t.Fatalf("work roles %v were accepted", bad)
		}
	}
	group("Planning", &[]string{"review", "plan"}, "Planner")
	group("Reviewing", &[]string{"review"}, "Planner")
	nothing := group("Nothing", &[]string{}, "Narrowed")
	group("Chat", nil, "Planner", "Worker")

	// Saved groups keep "no roles" apart from "not set".
	groups, err := st.accessGroups(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved := map[string]*[]string{}
	for _, g := range groups {
		saved[g.Name] = g.Work
	}
	if w := saved["Planning"]; w == nil || !slices.Equal(*w, []string{"plan", "review"}) {
		t.Fatalf("Planning work = %v, want [plan review]", w)
	}
	if w := saved["Nothing"]; w == nil || len(*w) != 0 {
		t.Fatalf("Nothing work = %v, want an empty set", w)
	}
	if w := saved["Chat"]; w != nil {
		t.Fatalf("Chat work = %v, want unset", *w)
	}

	roles := map[string][]string{
		"Lead":     {"plan", "execute", "review", "dispatch"}, // no group sets roles: Lead defaults
		"Narrowed": {},                                        // its only group sets no roles
		"Planner":  {"plan", "review"},                        // the union of its groups' sets
		"Worker":   {"execute", "review"},                     // only an unset group: worker defaults
	}
	seats := map[string]string{}
	for name, want := range roles {
		a, err := st.ResolveAccess(ctx, digest[name])
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(a.Work, want) {
			t.Fatalf("%s work = %v, want %v", name, a.Work, want)
		}
		seats[name] = a.Seats["general"]
	}

	// Roadmap edits follow the plan role, not the invitation role.
	roadmap, _, _, err := st.EnsureChannel(ctx, domain.EnsureChannelInput{Channel: domain.Channel{ChannelType: "roadmap"}, ServerID: "home", Key: "roadmap", Title: "Roadmap",
		Members: []string{seats["Lead"], seats["Narrowed"], seats["Planner"], seats["Worker"]}})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"Lead": true, "Narrowed": false, "Planner": true, "Worker": false} {
		a, err := st.ResolveAccess(ctx, digest[name])
		if err != nil {
			t.Fatal(err)
		}
		if a.Seats[roadmap] == "" || a.Writable[roadmap] != want {
			t.Fatalf("%s roadmap seat %q writable %v, want %v", name, a.Seats[roadmap], a.Writable[roadmap], want)
		}
	}

	// The board view carries every invitation seat's roles and the seats that may review: the
	// owner, seats outside an invitation and invitation seats holding the review role.
	owner, err := st.EnsureHumanMember(ctx, "general", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	local, err := st.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Local", ClientType: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	view, err := st.Company(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range roles {
		if got := view.WorkRoles[seats[name]]; !slices.Equal(got, want) {
			t.Fatalf("view roles of %s = %v, want %v", name, got, want)
		}
	}
	review := []string{owner.MemberID, local.Member.MemberID, seats["Lead"], seats["Planner"], seats["Worker"]}
	slices.Sort(review)
	if !slices.Equal(view.ReviewSeats, review) {
		t.Fatalf("review seats = %v, want %v", view.ReviewSeats, review)
	}

	// A change evaluated before a group's roles changed is refused when it commits.
	commit := func(v domain.CompanyView) error {
		c := &domain.CompanyCommit{Revision: 1, Board: json.RawMessage(`{"revision":1,"jobs":[]}`), Action: json.RawMessage(`{"op":"open"}`),
			LeadSeats: v.LeadSeats, InvitedSeats: v.InvitedSeats, WorkRoles: v.WorkRoles}
		_, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: owner.MemberID, Content: "open", Company: c,
			Control: &domain.PostControlOptions{SkipAutoTurnCount: true}})
		return err
	}
	nothing.Work = &[]string{"review"}
	if _, err := st.SaveGroup(ctx, nothing.ID, nothing, false); err != nil {
		t.Fatal(err)
	}
	if de, ok := domain.AsError(commit(view)); !ok || de.Code != domain.ErrRoomMismatch {
		t.Fatalf("stale roles committed: %v", de)
	}
	fresh, err := st.Company(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	if err := commit(fresh); err != nil {
		t.Fatalf("current roles refused: %v", err)
	}
}
