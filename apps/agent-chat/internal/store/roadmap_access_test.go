package store

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Keep the resolved invitation between operations: the owner may change the
// grant after the caller has checked it but before the store transaction.
func TestRoadmapPlanningAccess(t *testing.T) {
	for _, role := range []string{"worker", "lead"} {
		t.Run(role, func(t *testing.T) {
			owner := context.Background()
			st, err := OpenWorkspace(owner, filepath.Join(t.TempDir(), "planning.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			_, err = st.CreateRoom(owner, domain.CreateRoomInput{ServerID: "home", Slug: "plan", Title: "Plan", Channel: domain.Channel{ChannelType: "roadmap"}})
			if err != nil {
				t.Fatal(err)
			}
			invite := func(name, rank string) *domain.Access {
				t.Helper()
				key, err := st.SaveAccess(owner, "", domain.Access{ServerID: "home", Name: name, Role: rank, Channels: []string{"general", "plan"}}, false)
				if err != nil {
					t.Fatal(err)
				}
				a, err := st.ResolveAccess(owner, domain.KeyHash(key))
				if err != nil {
					t.Fatal(err)
				}
				return a
			}
			planner := invite("Planner", role)
			other := domain.WithAccess(owner, invite("Other department", "lead"))
			group := domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Planning"}, AccessIDs: []string{planner.ID}}
			grant := func(roles []string) {
				t.Helper()
				group.Work = &roles
				group, err = st.SaveGroup(owner, group.ID, group, false)
				if err != nil {
					t.Fatal(err)
				}
			}
			grant([]string{domain.WorkPlan})
			planner, err = st.ResolveAccess(owner, planner.Digest)
			if err != nil {
				t.Fatal(err)
			}
			ctx := domain.WithAccess(owner, planner)
			mid := planner.Seats["general"]
			if _, _, err := st.SetMemberStatus(owner, "general", mid, domain.StatusListening); err != nil {
				t.Fatal(err)
			}
			add := []domain.RoadmapChange{{Op: "add", Title: new("Link accepted work")}, {Op: "add", Title: new("Convert this item")}}
			items, err := st.UpdateRoadmap(ctx, "plan", "Owner", add)
			if err != nil || len(items) != 2 || items[0].UpdatedBy != "Planner" {
				t.Fatalf("planning edit: %+v, %v", items, err)
			}
			link := domain.ChecklistSource{Room: "plan", Item: items[0].ID}
			convert := domain.ChecklistSource{Room: "plan", Item: items[1].ID}
			// Post through the real board transaction, including optimistic seat
			// checks and the history and notification writes that must roll back.
			post := func(source *domain.ChecklistSource) (domain.PostMessageResult, error) {
				t.Helper()
				view, err := st.Company(owner, "general")
				if err != nil {
					t.Fatal(err)
				}
				jobs := `{"id":"T1","version":4,"department":"D1","state":"accepted"}`
				id := "T1"
				if source != nil {
					id = "T2"
					jobs += `,{"id":"T2","version":1,"department":"D1","state":"queued"}`
				}
				commit := &domain.CompanyCommit{
					ID: id, Revision: view.Revision + 1, MemberBoard: true, Source: source,
					Board:     json.RawMessage(fmt.Sprintf(`{"departments":[{"id":"D1","lead":%q}],"jobs":[%s]}`, mid, jobs)),
					Action:    json.RawMessage(`{"op":"create","department":"D1"}`),
					LeadSeats: view.LeadSeats, InvitedSeats: view.InvitedSeats, WorkRoles: view.WorkRoles,
				}
				posted, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: mid, Content: "Task " + id, Company: commit})
				return posted, err
			}
			opened, err := post(nil)
			if err != nil || !opened.Posted {
				t.Fatal("open project", err)
			}
			ref := domain.RoadmapLinkInput{
				RoadmapLinkCandidate: domain.RoadmapLinkCandidate{ID: "T1", Version: 4, ProjectOpening: opened.Message.ID},
				ExpectedUpdatedAt:    formatTime(items[0].UpdatedAt),
			}
			hints := func(who context.Context, want int) {
				t.Helper()
				got, err := st.LinkableTasks(who, "general")
				if err != nil || len(got) != want || (want == 1 && (got[0].Task != ref.RoadmapLinkCandidate || got[0].State != "accepted")) {
					t.Fatalf("hints: %+v, %v, want %d", got, err, want)
				}
			}
			hints(ctx, 1)
			hints(other, 0)
			if _, err := st.LinkExistingTask(other, link, "general", ref); err == nil {
				t.Fatal("another department linked the task")
			}
			denied := func() {
				t.Helper()
				hints(ctx, 0)
				if _, err := st.LinkExistingTask(ctx, link, "general", ref); err == nil {
					t.Fatal("linked without current access to both channels")
				}
				if _, err := post(&convert); err == nil {
					t.Fatal("converted without current access to both channels")
				}
				view, err := st.Company(owner, "general")
				if err != nil || view.Revision != 1 {
					t.Fatal("failed conversion changed the board", view.Revision, err)
				}
				links, err := st.RoadmapTaskLinks(owner, "plan")
				if err != nil || len(links) != 0 {
					t.Fatal("failed change left a link", links, err)
				}
			}
			grant([]string{domain.WorkDispatch})
			denied()
			if _, err := st.UpdateRoadmap(ctx, "plan", "Planner", add); err == nil {
				t.Fatal("stale planning grant edited the checklist")
			}
			grant([]string{domain.WorkPlan})
			for _, room := range []string{"plan", "general"} {
				if role == "worker" {
					// Change the floor without removing the seat, as in a stale grant.
					if _, err := st.writer.ExecContext(owner, `UPDATE rooms SET min_role='lead' WHERE slug=?`, room); err != nil {
						t.Fatal(err)
					}
					denied()
					if _, err := st.writer.ExecContext(owner, `UPDATE rooms SET min_role='worker' WHERE slug=?`, room); err != nil {
						t.Fatal(err)
					}
				}
				mute := func(value bool) {
					t.Helper()
					if _, _, err := st.UpdateMember(owner, room, planner.Seats[room], domain.UpdateMemberInput{Muted: &value}); err != nil {
						t.Fatal(err)
					}
				}
				mute(true)
				denied()
				mute(false)
			}
			hints(ctx, 1)
			stale := ref
			stale.Version--
			if _, err := st.LinkExistingTask(ctx, link, "general", stale); err == nil {
				t.Fatal("stale version linked")
			}
			if changed, err := st.LinkExistingTask(ctx, link, "general", ref); err != nil || !changed {
				t.Fatal("current task refused", err)
			}
			if changed, err := st.LinkExistingTask(ctx, link, "general", ref); err != nil || changed {
				t.Fatal("replay was not idempotent", err)
			}
			if _, err := post(&convert); err != nil {
				t.Fatal("conversion after restored access", err)
			}
			hints(ctx, 0)
			final, err := st.Roadmap(owner, "plan")
			if err != nil || len(final) != 2 || final[0].Status != domain.RoadmapDone || final[1].Status != domain.RoadmapPending {
				t.Fatalf("unexpected checklist after linking: %+v, %v", final, err)
			}
			links, err := st.RoadmapTaskLinks(owner, "plan")
			if err != nil || len(links) != 2 || links[0].TaskID != "T1" || links[1].TaskID != "T2" {
				t.Fatalf("unexpected links: %+v, %v", links, err)
			}
		})
	}
}
