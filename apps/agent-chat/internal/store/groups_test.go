package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestInvitationGroupsAreTransactionalAndServerScoped(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "team.db")
	st, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	other, err := st.SaveServer(ctx, "", "Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	group, err := st.SaveGroup(ctx, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Team"}, GitPush: &domain.PushTarget{Repository: "demo/team", Branch: "main"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	change := domain.GroupChange{ID: group.ID, Revision: group.Revision, Assign: true}
	outside := domain.Access{ServerID: other.ID, Name: "Scout", Role: "worker", Channels: []string{other.ID + "-general"}, GroupChanges: []domain.GroupChange{change}}
	if _, err = st.SaveAccess(ctx, "", outside, false); err == nil {
		t.Fatal("group crossed servers")
	}
	outside.GroupChanges = nil
	otherKey, err := st.SaveAccess(ctx, "", outside, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.ResolveAccess(ctx, domain.KeyHash(otherKey))
	if err != nil {
		t.Fatal(err)
	}
	invite := domain.Access{Name: "Scout", Role: "worker", ServerID: "home", Channels: []string{"general", "delivery"}, GroupChanges: []domain.GroupChange{change}}
	key, err := st.SaveAccess(ctx, "", invite, false)
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.SaveGroup(ctx, group.ID, group, false); err == nil {
		t.Fatal("stale write replaced invitation grants")
	}
	if _, err = st.SaveAccess(ctx, "", invite, false); err == nil {
		t.Fatal("stale grant created an invitation")
	}
	for _, slug := range invite.Channels {
		actor, err := st.GetMember(ctx, slug, first.Seats[slug])
		if err != nil || len(actor.Tags) != 1 || actor.Tags[0] != group.Tag {
			t.Fatalf("missing seat tag on %s: %+v %v", slug, actor.Tags, err)
		}
	}
	group.Revision++
	group.Name = "Changed"
	group.AccessIDs = []string{first.ID, second.ID}
	if _, err = st.SaveGroup(ctx, group.ID, group, false); err == nil {
		t.Fatal("other server accepted")
	}
	group.AccessIDs = []string{first.ID}
	if _, err = st.SaveGroup(domain.WithAccess(ctx, first), group.ID, group, false); err == nil {
		t.Fatal("self grant accepted")
	}
	if _, err = st.SaveAccess(domain.WithAccess(ctx, first), first.ID, invite, false); err == nil {
		t.Fatal("member edited invitation")
	}
	invite.GroupChanges = nil
	invite.Name = "Maintainer"
	invite.Role = "lead"
	if _, err = st.SaveAccess(ctx, first.ID, invite, false); err != nil {
		t.Fatal(err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	st = reopened
	d, err := st.Directory(ctx)
	if err != nil || len(d.People) != 2 || len(d.Groups) != 1 || len(d.Groups[0].AccessIDs) != 1 || d.Groups[0].AccessIDs[0] != first.ID || d.Groups[0].Name != "Team" || d.Groups[0].Revision != 2 {
		t.Fatalf("unexpected directory after restart: %+v %v", d, err)
	}
	if _, err = st.SaveAccess(ctx, first.ID, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	d, err = st.Directory(ctx)
	if err != nil || len(d.Groups) != 1 || len(d.Groups[0].AccessIDs) != 0 || d.Groups[0].Revision != 3 {
		t.Fatalf("dangling grant: %+v %v", d, err)
	}
	if _, err = st.ResolveAccess(ctx, domain.KeyHash(key)); err == nil {
		t.Fatal("revoked key survived")
	}
	if _, err = st.SaveGroup(ctx, group.ID, group, true); err == nil {
		t.Fatal("stale deletion accepted")
	}
}
