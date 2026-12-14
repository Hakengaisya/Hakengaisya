package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestGroupAdministrationRequiresAuthenticatedOwner(t *testing.T) {
	st, err := store.OpenWorkspace(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := hub.NewService(st)
	mcp := mcpserver.NewServer(svc)
	router := func(token string) http.Handler {
		return api.NewRouter(svc, mcp, api.ServerMeta{}, api.SecurityConfig{Token: token, AccessPolicy: api.AccessPolicyFunc(func(*http.Request, string) api.AccessResult {
			return api.AccessResult{Decision: api.AuthAllowed}
		})})
	}
	const body = `{"server_id":"home","name":"Build"}`
	check := func(handler http.Handler, key, method, route, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:47292/api/v1/"+route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, route, resp.Code, want, resp.Body.String())
		}
	}
	check(router(""), "", "POST", "groups", body, 403)
	secure := router("test-owner")
	check(secure, "extension", "GET", "directory", "", 403)
	check(secure, "extension", "POST", "access", `{"role":"lead","server_id":"home","channels":["general"]}`, 403)
	check(secure, "extension", "POST", "groups", body, 403)
	check(secure, "test-owner", "POST", "groups", body+"{}", 400)
	check(secure, "test-owner", "POST", "groups", `{"server_id":"home","name":"Build","git_push":{"repository":"a/b","branch":"main","force":true}}`, 400)
	check(secure, "test-owner", "POST", "groups", body, 200)
	check(secure, "test-owner", "POST", "groups", `{"server_id":"home","name":"build"}`, 400)
}
