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
	ownerURL := "http://127.0.0.1/api/v1/rooms/general/upcoming-work/owner"
	call := func(handler http.Handler, token, method, header, body string) *httptest.ResponseRecorder {
		t.Helper()
		url := ownerURL
		if method == "compare" || method == "todo" {
			url = strings.TrimSuffix(url, "/owner") + "/" + method
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:38412"
		req.Header.Set("Authorization", "Bearer "+token)
		if header != "" {
			req.Header.Set(header, "board")
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		return resp
	}
	header := "X-Hakengaisya-Owner"
	ownerList := func() domain.OwnerUpcoming {
		t.Helper()
		r := call(secure, owner, "GET", header, "")
		var reply struct{ Items []domain.OwnerUpcoming }
		if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(r.Body.Bytes(), &reply) != nil || len(reply.Items) != 1 {
			t.Fatalf("owner tools unavailable: %d", r.Code)
		}
		for _, hidden := range []string{"plan_id", "source_room", "todo_room", brief.Details, brief.Acceptance} {
			if strings.Contains(r.Body.String(), hidden) {
				t.Fatalf("unexpected field: %s", hidden)
			}
		}
		return reply.Items[0]
	}
	target := ownerList()
	if target.SourceTitle != "Source notes" || target.TodoTitle != "todo" || len(target.Reference) != 64 {
		t.Fatal("missing plan identity")
	}
	view, err := st.Company(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(map[string]any{"reference": target.Reference, "revision": view.Revision})
	for _, key := range []string{planner, peer, worker, ""} {
		if r := call(secure, key, "compare", header, string(request)); r.Code < 400 {
			t.Fatal("non-owner comparison succeeded")
		}
	}
	shared := router(api.SecurityConfig{Token: owner, AllowNonLoopback: true})
	if call(shared, owner, "compare", header, string(request)).Code < 400 ||
		call(embedded, "fixture-extension", "compare", header, string(request)).Code < 400 ||
		call(secure, owner, "compare", "", string(request)).Code < 400 {
		t.Fatal("comparison must require a local owner board")
	}
	for _, bad := range []string{string(request) + "{}", strings.TrimSuffix(string(request), "}") + `,"worker":"other"}`, `{"reference":"` + target.Reference + `"}`} {
		if r := call(secure, owner, "compare", header, bad); r.Code != 400 {
			t.Fatalf("malformed comparison: %d", r.Code)
		}
	}
	r := call(secure, owner, "compare", header, string(request))
	var evidence domain.PlanEvidence
	if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(r.Body.Bytes(), &evidence) != nil ||
		evidence.Reference != target.Reference || evidence.Worker != member || evidence.Revision != view.Revision || len(evidence.Members) != 1 {
		t.Fatalf("invalid owner comparison: %d, %v", r.Code, evidence)
	}
	for _, hidden := range []string{"plan_id", "source_room", "todo_room", brief.Details, brief.Acceptance, brief.Title, "writes", "mcp_session_id", "conversation_ref"} {
		if strings.Contains(r.Body.String(), hidden) {
			t.Fatalf("owner comparison exposed %q", hidden)
		}
	}
	if res := call(secure, owner, "todo", header, string(request)); res.Code < 400 {
		t.Fatal("resolved empty Todo list")
	}
	entries, err := svc.UpdateRoadmap(viewer, todo, []domain.RoadmapChange{
		{Op: "add", Title: new("Closed"), Status: new(domain.RoadmapDone)},
		{Op: "add", Title: new("Same title")}, {Op: "add", Title: new("Same title")},
	})
	if err != nil || len(entries) != 3 {
		t.Fatalf("pending Todo: %+v %v", entries, err)
	}
	for _, key := range []string{planner, peer, worker, ""} {
		if res := call(secure, key, "todo", header, string(request)); res.Code < 400 {
			t.Fatal("non-owner read pending item")
		}
	}
	if call(shared, owner, "todo", header, string(request)).Code < 400 ||
		call(secure, owner, "todo", "", string(request)).Code < 400 ||
		call(embedded, "fixture-extension", "todo", header, string(request)).Code < 400 ||
		call(secure, owner, "todo", header, string(request)+"{}").Code != 400 {
		t.Fatal("unsafe Todo lookup")
	}
	verify := func(id string) {
		t.Helper()
		res := call(secure, owner, "todo", header, string(request))
		want := domain.OwnerTodo{Project: "general", Reference: target.Reference, Revision: view.Revision, Room: todo, Item: id}
		var got domain.OwnerTodo
		var fields map[string]any
		if res.Code != 200 || res.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(res.Body.Bytes(), &got) != nil ||
			json.Unmarshal(res.Body.Bytes(), &fields) != nil || len(fields) != 5 || got != want {
			t.Fatalf("wrong Todo: %d %+v", res.Code, got)
		}
		if raw, _ := json.Marshal(ownerList()); strings.Contains(string(raw), id) {
			t.Fatal("owner preview included Todo IDs")
		}
	}
	verify(entries[1].ID)
	for _, path := range []string{"rooms/general/upcoming-work", "work-topology?server_id=home"} {
		for _, key := range []string{owner, planner} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/"+path, nil)
			req.Header.Set("Authorization", "Bearer "+key)
			res := httptest.NewRecorder()
			secure.ServeHTTP(res, req)
			if res.Code != 200 || !strings.Contains(res.Body.String(), "todo_pending") ||
				strings.Contains(res.Body.String(), entries[1].ID) || strings.Contains(res.Body.String(), entries[1].Title) {
				t.Fatal("shared preview did not keep the pending item private")
			}
		}
	}
	if _, err := svc.UpdateRoom(ctx, todo, domain.UpdateRoomInput{Paused: new(true)}); err != nil {
		t.Fatal(err)
	}
	if res := call(secure, owner, "todo", header, string(request)); res.Code < 400 {
		t.Fatal("paused list exposed a pending item")
	}
	if _, err := svc.UpdateRoom(ctx, todo, domain.UpdateRoomInput{Paused: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateRoadmap(viewer, todo, []domain.RoadmapChange{{Op: "update", ID: entries[1].ID, Status: new(domain.RoadmapDone)}}); err != nil {
		t.Fatal(err)
	}
	verify(entries[2].ID)
	if _, err = svc.CurrentOwnerTodo(viewer, "general", target.Reference, view.Revision); err == nil {
		t.Fatal("planner used local owner lookup")
	}
	if _, err = svc.CurrentOwnerTodo(ctx, "general", target.Reference, view.Revision+1); err == nil {
		t.Fatal("stale board returned a Todo")
	}
	edit := `{"reference":"` + target.Reference + `","hold":true}`
	for _, verb := range []string{"GET", "POST"} {
		for _, key := range []string{planner, peer, worker} {
			if r := call(secure, key, verb, header, edit); r.Code < 400 {
				t.Fatalf("member %s succeeded", verb)
			}
		}
		if r := call(embedded, "fixture-extension", verb, header, edit); r.Code < 400 {
			t.Fatal("no viewer accepted")
		}
		if r := call(secure, owner, verb, "", edit); r.Code < 400 {
			t.Fatal("missing board header accepted")
		}
	}
	for _, body := range []string{edit + "{}", strings.Replace(edit, "true", "null", 1), strings.Replace(edit, "true", "true, \"worker\":\"other\"", 1)} {
		if r := call(secure, owner, "POST", header, body); r.Code != 400 {
			t.Fatalf("invalid change: %d", r.Code)
		}
	}
	if r := call(secure, owner, "POST", header, edit); r.Code != 200 {
		t.Fatalf("hold failed: %d", r.Code)
	}
	if r := call(secure, owner, "POST", header, edit); r.Code < 400 {
		t.Fatal("stale owner control succeeded")
	}
	if r := call(secure, owner, "compare", header, string(request)); r.Code < 400 {
		t.Fatal("stale reference read succeeded after pause")
	}
	if res := call(secure, owner, "todo", header, string(request)); res.Code < 400 {
		t.Fatal("stale reference returned a Todo")
	}
	updated := ownerList()
	if !updated.OwnerHeld || updated.Reference == target.Reference || updated.Reason != "owner_held" {
		t.Fatal("owner hold missing")
	}
	for _, route := range []string{"rooms/general/upcoming-work", "work-topology?server_id=home"} {
		for _, key := range []string{owner, planner} {
			req := httptest.NewRequest("GET", "http://127.0.0.1/api/v1/"+route, nil)
			req.Header.Set("Authorization", "Bearer "+key)
			resp := httptest.NewRecorder()
			secure.ServeHTTP(resp, req)
			if resp.Code != 200 || !strings.Contains(resp.Body.String(), "owner_held") || strings.Contains(resp.Body.String(), updated.Reference) || strings.Contains(resp.Body.String(), target.SourceTitle) {
				t.Fatalf("unexpected public view: %s", route)
			}
		}
	}
}
