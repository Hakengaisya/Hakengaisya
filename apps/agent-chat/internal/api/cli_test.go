package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestTaskUsageSourcesRequireLocalOwner(t *testing.T) {
	const owner = "local-owner"
	ts, svc := newGatewayTestServer(t, owner, false, nil)
	remote, _ := newGatewayTestServer(t, owner, true, nil)
	token, err := svc.SaveAccess(t.Context(), "", domain.Access{ServerID: "home", Role: "lead", Name: "Manager", Channels: []string{"general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	check := func(base, method, key, origin, body string, header bool, want int) {
		t.Helper()
		r, err := http.NewRequest(method, base+"/api/v1/rooms/general/task-usage-sources", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Origin", origin)
		if header {
			r.Header.Set("X-Hakengaisya-Owner", "board")
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s status %d, expected %d", method, res.StatusCode, want)
		}
		if want == 200 && (string(bytes.TrimSpace(data)) != `{"sources":[]}` || res.Header.Get("Cache-Control") != "no-store") {
			t.Fatal("unexpected local source list")
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPatch} {
		check(ts.URL, method, token, ts.URL, "{}", true, 403)
		check(ts.URL, method, owner, ts.URL, "{}", false, 403)
		check(ts.URL, method, owner, "http://localhost:9", "{}", true, 403)
		check(remote.URL, method, owner, remote.URL, "{}", true, 403)
	}
	check(ts.URL, http.MethodGet, owner, ts.URL, "", true, 200)
	for _, body := range []string{`{}`, `{}{}`, `{"enabled":true,"unexpected":1}`, `{"enabled":true,"member_id":"unlinked","client_type":"codex","conversation_ref":"fixture"}`} {
		check(ts.URL, http.MethodPatch, owner, ts.URL, body, true, 400)
	}
}

func TestCLIControlsRequireLocalOwner(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "CODEX_HOME", "PATH"} {
		t.Setenv(key, home)
	}
	exe := "codex"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(filepath.Join(home, exe), []byte("not a program"), 0700); err != nil {
		t.Fatal(err)
	}
	const owner = "local-owner"
	ts, svc := newGatewayTestServer(t, owner, false, nil)
	key, err := svc.SaveAccess(t.Context(), "", domain.Access{ServerID: "home", Role: "lead", Name: "Agent", Channels: []string{"general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	check := func(url, token, origin, body string, header bool, want int) {
		t.Helper()
		method, path := "GET", "/api/v1/cli-clients"
		if body != "" {
			method, path = "POST", "/api/v1/rooms/general/cli-clients"
		}
		req, err := http.NewRequest(method, url+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		if header {
			req.Header.Set("X-Hakengaisya-Owner", "board")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("expected %d got %d", want, resp.StatusCode)
		}
		if bytes.Contains(b, []byte(key)) {
			t.Fatal("exposed a personal key")
		}
		if want != 200 {
			if bytes.Contains(b, []byte("codex")) {
				t.Fatal("disclosed CLI inventory")
			}
			return
		}
		var data struct {
			Clients []struct{ Client, Path string }
		}
		if json.Unmarshal(b, &data) != nil || len(data.Clients) != 4 || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("bad inventory")
		}
		for _, client := range data.Clients {
			if client.Client == "codex" && client.Path == filepath.Join(home, exe) {
				return
			}
		}
		t.Fatal("missing local executable")
	}
	for _, body := range []string{"", `{"action":"inspect","client":"codex"}`} {
		check(ts.URL, "", "", body, true, 401)
		check(ts.URL, key, "", body, true, 403)
		check(ts.URL, owner, "", body, false, 403)
		check(ts.URL, owner, "http://localhost:9", body, true, 403)
		remote, _ := newGatewayTestServer(t, owner, true, nil)
		check(remote.URL, owner, "", body, true, 403)
		open, _ := newGatewayTestServer(t, "", false, nil)
		check(open.URL, "", "", body, true, 403)
	}
	check(ts.URL, owner, ts.URL, "", true, 200)
	check(ts.URL, owner, ts.URL, `{"action":"wake","path":"bad"}`, true, 400)
	check(ts.URL, owner, ts.URL, `{}{}`, true, 400)
}
