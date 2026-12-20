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

func TestModelDirectoryKeepsConnectionsAndServerRolesSeparate(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "inventory.db")
	open := func() (*store.Store, *hub.Service) {
		st, err := store.OpenWorkspace(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return st, hub.NewService(st)
	}
	st, s := open()
	defer func() { s.CloseWakeWorkers(); _ = st.Close() }()
	server, err := st.SaveServer(ctx, "", "Print")
	if err != nil {
		t.Fatal(err)
	}
	invite := func(server, role string, slugs ...string) *domain.Access {
		token, err := s.SaveAccess(ctx, "", domain.Access{ServerID: server, Name: "Designer", Role: role, Channels: slugs}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.ResolveAccess(ctx, domain.KeyHash(token))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	home := invite("home", "lead", "general", "delivery")
	other := invite(server.ID, "worker", server.ID+"-general")
	restricted := domain.WithAccess(ctx, home)
	if _, err := s.ModelDirectory(restricted); err == nil {
		t.Fatal("invitation read the owner inventory")
	}
	if _, err := st.InventorySeats(restricted); err == nil {
		t.Fatal("invitation read seats across servers")
	}
	roles := []string{domain.WorkReview}
	if _, err := s.SaveGroup(ctx, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: "Reviewers"},
		Work: &roles, Speech: domain.SpeechSilent, Wake: domain.WakeMentions, AccessIDs: []string{home.ID}}, false); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.ResolveAccess(ctx, home.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.JoinRoom(domain.WithAccess(ctx, fresh), domain.JoinRoomInput{Room: "general", AgentName: "Designer",
		ClientType: "codex", MCPSessionID: "private-session", ConversationRef: "private-conversation"}); err != nil {
		t.Fatal(err)
	}
	room, err := st.GetRoom(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ name, model string }{{"Local proof", "demo-model"}, {"Local alternate", "demo-model"}, {"Unknown", ""}} {
		_, err = st.NewLocalAgent(ctx, room, v.name, "codex-worker", "private-workspace", "private-ref-"+v.name, store.AgentOptions{Model: v.model, Effort: "high"})
		if err != nil {
			t.Fatal(err)
		}
	}
	inventory := func(n int) domain.ModelDirectory {
		t.Helper()
		out, err := s.ModelDirectory(ctx)
		if err != nil || len(out.Entries) != n {
			t.Fatalf("expected %d connections, got %d (%v)", n, len(out.Entries), err)
		}
		raw, _ := json.Marshal(out)
		for _, hidden := range []string{home.ID, other.ID, home.Digest, home.Seats["general"], "private-", "workspace", "conversation_ref", "join_code", "agent_id", "token", "mcp_session"} {
			if strings.Contains(string(raw), hidden) {
				t.Fatalf("leaked %s", hidden)
			}
		}
		return out
	}
	seen := map[string]bool{}
	known := 0
	for _, e := range inventory(5).Entries {
		if e.ID == "" || seen[e.ID] {
			t.Fatal("identity collision")
		}
		seen[e.ID] = true
		if e.Kind == "local" {
			if len(e.Seats) != 1 || e.Seats[0].WorkChannel || len(e.Work) > 0 || e.Seats[0].Effort != "high" {
				t.Fatalf("wrong local entry: %+v", e)
			}
			if e.Seats[0].Model == "demo-model" {
				known++
			}
			continue
		}
		for _, seat := range e.Seats {
			if seat.Model != "" {
				t.Fatal("client labels cannot prove model identity")
			}
		}
		if e.ServerID == "home" {
			if len(e.Seats) != 2 || !slices.Equal(e.Work, roles) || e.Speech != "silent" || e.Wake != "mentions" || !slices.Contains(e.Groups, "Reviewers") {
				t.Fatalf("wrong group projection: %+v", e)
			}
		} else if e.Server != "Print" || len(e.Seats) != 1 || !slices.Contains(e.Work, "execute") || e.Seats[0].Bound {
			t.Fatalf("scope bleed: %+v", e)
		}
	}
	if known != 2 {
		t.Fatalf("expected two separate configured model connections, got %d", known)
	}
	if _, err = s.SaveAccess(ctx, home.ID, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	inventory(4)
	s.CloseWakeWorkers()
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st, s = open()
	for _, e := range inventory(4).Entries {
		if !seen[e.ID] || e.Kind == "invitation" && e.ServerID == "home" {
			t.Fatalf("unexpected grant after restart: %+v", e)
		}
	}
}
