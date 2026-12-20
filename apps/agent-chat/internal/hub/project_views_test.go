package hub_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestProjectViewsPreserveRoomAuthorityAfterEditsAndRestart(t *testing.T) {
	owner := context.Background()
	path := filepath.Join(t.TempDir(), "views.db")
	open := func() (*store.Store, *hub.Service) {
		st, err := store.OpenWorkspace(owner, path)
		if err != nil {
			t.Fatal(err)
		}
		return st, hub.NewService(st)
	}
	st, s := open()
	defer func() { s.CloseWakeWorkers(); _ = st.Close() }()
	server, err := st.SaveServer(owner, "", "Other office")
	if err != nil {
		t.Fatal(err)
	}
	key, err := s.SaveAccess(owner, "", domain.Access{ServerID: "home", Name: "Manager", Role: "lead", Channels: []string{"general", "delivery", "leads"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := s.ResolveAccess(owner, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	before := domain.WithAccess(owner, grant)
	input := domain.ProjectViewInput{ServerID: "home", Name: "Magazine", Rooms: []string{"leads", "delivery", "general"}}
	if _, err = s.SaveProjectView(before, "", input); err == nil {
		t.Fatal("invitation edited the project")
	}
	view, err := s.SaveProjectView(owner, "", input)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"general", server.ID + "-general"}, {"general", "general"}, {"updates"}, {"missing"}, {}} {
		edit := input
		edit.Revision, edit.Rooms = view.Revision, bad
		if _, err = s.SaveProjectView(owner, view.ID, edit); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if _, err = s.SaveProjectView(owner, "", input); err == nil {
		t.Fatal("duplicate view")
	}
	private, err := s.SaveProjectView(owner, "", domain.ProjectViewInput{ServerID: "home", Name: "Budget draft", Rooms: []string{"leads"}})
	if err != nil {
		t.Fatal(err)
	}
	full, err := s.WorkTopology(before, "home")
	if err != nil || len(full.Projects) != 2 {
		t.Fatalf("lead: %+v %v", full.Projects, err)
	}
	if _, err = s.SaveAccess(owner, grant.ID, domain.Access{ServerID: "home", Name: "Manager", Role: "worker", Channels: []string{"general"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.WorkTopology(before, "home"); err == nil {
		t.Fatal("old snapshot leaked after grant change")
	}
	check := func() {
		t.Helper()
		latest, err := s.ResolveAccess(owner, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		topo, err := s.WorkTopology(domain.WithAccess(owner, latest), "home")
		if err != nil || len(topo.Projects) != 1 || topo.Projects[0].ID != view.ID ||
			!slices.Equal(topo.Projects[0].Rooms, []string{"general"}) || topo.Projects[0].Revision != 0 {
			t.Fatalf("worker topology: %+v %v", topo.Projects, err)
		}
		raw, _ := json.Marshal(topo.Projects)
		for _, secret := range []string{"delivery", "leads", private.Name, private.ID, "revision"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("leak: %q", secret)
			}
		}
	}
	check()
	input.Revision = view.Revision
	input.Name = "Magazine edition"
	edited, err := s.SaveProjectView(owner, view.ID, input)
	if err != nil || edited.ID != view.ID || edited.Revision != view.Revision+1 {
		t.Fatal("unstable identity")
	}
	if _, err = s.SaveProjectView(owner, view.ID, input); err == nil {
		t.Fatal("lost update")
	}
	if _, err = s.UpdateRoom(owner, "delivery", domain.UpdateRoomInput{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	full, err = s.WorkTopology(owner, "home")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range full.Projects {
		if slices.Contains(p.Rooms, "delivery") {
			t.Fatal("archived channel returned")
		}
	}
	other, err := s.WorkTopology(owner, server.ID)
	if err != nil || len(other.Projects) > 0 {
		t.Fatal("cross-server view")
	}
	s.CloseWakeWorkers()
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st, s = open()
	check()
}
