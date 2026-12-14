package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/updater"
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
	get := func(url, token string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	for route, status := range map[string]int{"/api/v1/directory": 200, "/mcp": 401} {
		if got := get(server.URL+route, token); got != status {
			t.Fatalf("%s: got %d", route, got)
		}
	}
	// An open tab survives a restart with the same owner key, such as an update, and nothing else.
	restarted, _ := newTestServer(t, key)
	if got := get(restarted.URL+"/api/v1/directory", token); got != 200 {
		t.Fatalf("session lost across a restart: %d", got)
	}
	tampered := token[:len(token)-1] + string("0123456789abcdef"[(strings.IndexByte("0123456789abcdef", token[len(token)-1])+1)%16])
	if got := get(restarted.URL+"/api/v1/directory", tampered); got != 401 {
		t.Fatalf("tampered session accepted: %d", got)
	}
	rekeyed, _ := newTestServer(t, domain.NewKey("hko_"))
	if got := get(rekeyed.URL+"/api/v1/directory", token); got != 401 {
		t.Fatalf("session accepted under another owner key: %d", got)
	}
}

// Updates replace the owner's program: invited members are refused, and a copy that cannot
// update itself says why instead of contacting the release feed.
func TestUpdateRoutesAreOwnerOnly(t *testing.T) {
	const owner = "local-owner"
	manager := updater.New(updater.Options{DBPath: filepath.Join(t.TempDir(), "company.db")})
	server, _ := newTestServer(t, owner, api.WithUpdater(manager))
	apply := `{"build_id":"` + strings.Repeat("a", 64) + `"}`
	call := func(key, method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(r.Body).Decode(&out)
		return r.StatusCode, out
	}
	status, body := call(owner, "GET", "/api/v1/updates", "")
	if status != 200 || body["supported"] != false || body["reason"] == "" {
		t.Fatalf("status of an uninstalled copy: %d %v", status, body)
	}
	for _, path := range []string{"/api/v1/updates/check", "/api/v1/updates/apply"} {
		if status, body := call(owner, "POST", path, apply); status != 409 || body["error"].(map[string]any)["code"] != "UPDATE_UNSUPPORTED" {
			t.Fatalf("%s on an uninstalled copy: %d %v", path, status, body)
		}
	}
	if status, _ := call(owner, "POST", "/api/v1/updates/setup-handover", apply); status != 409 {
		t.Fatalf("unmatched setup handover: %d", status)
	}
	req, _ := http.NewRequest("POST", server.URL+"/api/v1/updates/setup-handover", strings.NewReader(apply))
	req.Header.Set("Origin", server.URL)
	req.Header.Set("Authorization", "Bearer "+owner)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("a browser initiated setup handover: %d", resp.StatusCode)
	}
	status, body = call(owner, "POST", "/api/v1/access", `{"server_id":"home","name":"Lead","role":"lead","channels":["general"]}`)
	lead, _ := body["token"].(string)
	if status != 200 || lead == "" {
		t.Fatalf("invite a lead: %d %v", status, body)
	}
	for _, c := range [][2]string{{"GET", "/api/v1/updates"}, {"POST", "/api/v1/updates/check"}, {"POST", "/api/v1/updates/apply"}, {"POST", "/api/v1/updates/setup-handover"}} {
		if status, _ := call(lead, c[0], c[1], apply); status != 403 {
			t.Fatalf("an invited lead reached %s %s: %d", c[0], c[1], status)
		}
	}
}
