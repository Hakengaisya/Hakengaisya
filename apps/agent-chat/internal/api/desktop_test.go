package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestDesktopSessionIsLocalSingleUseAndWebOnly(t *testing.T) {
	key := domain.NewKey("hko_")
	server, _ := newTestServer(t, key)
	link := api.DesktopURL(server.URL, key)
	_, proof, ok := strings.Cut(link, "#launch=")
	if !ok || strings.Contains(link, key) || proof == "" {
		t.Fatal("expected a launch proof without an owner secret")
	}
	post := func(origin, proof string, expected int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"proof": proof})
		req, err := http.NewRequest(http.MethodPost, server.URL+"/desktop-session", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		r, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if r.StatusCode != expected {
			t.Fatalf("redeem status %d, expected %d", r.StatusCode, expected)
		}
		if expected != 200 {
			return ""
		}
		var data struct{ Token string }
		if err = json.NewDecoder(r.Body).Decode(&data); err != nil || !strings.HasPrefix(data.Token, "hkd_") || data.Token == key {
			t.Fatal("expected a desktop session")
		}
		return data.Token
	}
	post("http://127.0.0.1:1", proof, 403)
	post(server.URL, proof+"extra", 403)
	_, wrong, _ := strings.Cut(api.DesktopURL(server.URL, domain.NewKey("hkw_")), "#launch=")
	post(server.URL, wrong, 403)
	token := post(server.URL, proof, 200)
	post(server.URL, proof, 403)
	for route, status := range map[string]int{"/api/v1/directory": 200, "/mcp": 401} {
		req, _ := http.NewRequest(http.MethodGet, server.URL+route, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		r, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != status {
			t.Fatalf("%s: got %d", route, r.StatusCode)
		}
	}
}
