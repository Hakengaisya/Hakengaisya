package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestPreparedWorkViewerAcrossBoardAndTopology(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := hub.NewService(st)
	defer svc.CloseWakeWorkers()
	mcp := mcpserver.NewServer(svc)
	invite := func(name, role string) string {
		t.Helper()
		key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: name, Role: role, Channels: []string{"general"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	planner := invite("Editor", "lead")
	worker := invite("Employee", "worker")
	peer := invite("Another lead", "lead")
	grant := func() *domain.Access {
		t.Helper()
		a, err := svc.ResolveAccess(ctx, domain.KeyHash(planner))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	member := grant().Seats["general"]
	list := func(name string) string {
		t.Helper()
		r, err := svc.EnsureChannel(ctx, domain.EnsureChannelInput{Channel: domain.Channel{ChannelType: "roadmap"}, Key: name, Title: name, Members: []string{member}})
		if err != nil {
			t.Fatal(err)
		}
		return r.Room.Slug
	}
	source, todo := list("ideas"), list("todo")
	viewer := domain.WithAccess(ctx, grant())
	if _, err := svc.JoinRoom(viewer, domain.JoinRoomInput{Room: "general", AgentName: "Editor", MCPSessionID: "fixture"}); err != nil {
		t.Fatal(err)
	}
	for _, change := range []map[string]any{
		{"op": "open", "title": "Catalog"},
		{"op": "department", "member": member, "title": "Editorial", "capacity": 1},
	} {
		body, err := json.Marshal(change)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = svc.CompanyAction(viewer, "general", member, "fixture", false, body); err != nil {
			t.Fatal(err)
		}
	}
	viewer = domain.WithAccess(ctx, grant())
	items, err := svc.UpdateRoadmap(viewer, source, []domain.RoadmapChange{{Op: "add", Title: new("Source notes")}})
	if err != nil {
		t.Fatal(err)
	}
	brief := domain.WorkBrief{Room: "general", MemberID: member, Worker: member, Department: "D2", SourceRoom: source, TodoRoom: todo, Item: items[0].ID,
		ExpectedUpdatedAt: items[0].UpdatedAt.Format(time.RFC3339Nano), Title: "Review layout", Details: "Private instructions", Acceptance: "Both proofs", Writes: []string{}}
	if _, err = svc.PrepareWork(viewer, brief, "fixture"); err != nil {
		t.Fatal(err)
	}
	const owner = "fixture-owner"
	router := func(cfg api.SecurityConfig) http.Handler { return api.NewRouter(svc, mcp, api.ServerMeta{}, cfg) }
	secure := router(api.SecurityConfig{Token: owner})
	embedded := router(api.SecurityConfig{Token: owner, AccessPolicy: api.AccessPolicyFunc(func(*http.Request, string) api.AccessResult {
		return api.AccessResult{Decision: api.AuthAllowed}
	})})
	for _, tt := range []struct {
		name        string
		handler     http.Handler
		key         string
		boardStatus int
		show        bool
	}{
		{"owner", secure, owner, 200, true},
		{"planner", secure, planner, 200, true},
		{"other lead", secure, peer, 200, false},
		{"employee", secure, worker, 403, false},
		{"embedded owner", embedded, owner, 200, true},
		{"no viewer", embedded, "fixture-extension", 403, false},
		{"no authentication", router(api.SecurityConfig{}), "", 403, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			read := func(route string, status int) string {
				t.Helper()
				req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/"+route, nil)
				if tt.key != "" {
					req.Header.Set("Authorization", "Bearer "+tt.key)
				}
				resp := httptest.NewRecorder()
				tt.handler.ServeHTTP(resp, req)
				if resp.Code != status {
					t.Fatalf("%s returned %d, want %d", route, resp.Code, status)
				}
				body := resp.Body.String()
				if strings.Contains(body, brief.Title) != tt.show || strings.Contains(body, brief.Details) {
					t.Fatalf("wrong brief visibility for %s", route)
				}
				return body
			}
			read("rooms/general/upcoming-work", tt.boardStatus)
			graph := read("work-topology?server_id=home", 200)
			if !strings.Contains(graph, "Editorial") || strings.Contains(graph, "\"upcoming\"") != tt.show {
				t.Fatal("wrong reporting tree projection")
			}
		})
	}
}
