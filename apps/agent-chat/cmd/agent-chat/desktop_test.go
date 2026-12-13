package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/bridge"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/installer"
	"github.com/agent-chat/agent-chat/internal/profile"
)

func TestExistingHubUsesOnlyItsSavedOwnerCredential(t *testing.T) {
	t.Setenv(profile.Current.TokenEnvVar(), "")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected probe")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": profile.Current.ServiceName})
	}))
	defer s.Close()
	db := filepath.Join(t.TempDir(), "test.db")
	open := func(path string) string {
		t.Helper()
		var url string
		if err := serveWithBrowser([]string{"--addr", s.Listener.Addr().String(), "--db", path, "--open"}, func(value string) { url = value }); err != nil {
			t.Fatal(err)
		}
		return url
	}
	if open(db) != s.URL {
		t.Fatal("missing credential should open manual sign-in")
	}
	if _, err := os.Stat(db + ".owner"); !os.IsNotExist(err) {
		t.Fatal("unexpected owner key created")
	}
	key, err := ownerToken(db)
	if err != nil {
		t.Fatal(err)
	}
	first, second := open(db), open(db)
	if !strings.HasPrefix(first, s.URL+"/#launch=") || strings.Contains(first, key) || first == second {
		t.Fatal("expected distinct temporary proofs")
	}
	if open(db+"-other") != s.URL {
		t.Fatal("inherited a different database credential")
	}
}

func TestPairedStdioUsesPerClientInvitation(t *testing.T) {
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv(profile.Current.TokenEnvVar(), domain.NewKey("hko_"))
	keys := map[string]string{"codex": domain.NewKey("hkw_"), "omp": domain.NewKey("hkw_")}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/mcp" {
			w.WriteHeader(404)
			return
		}
		matched := ""
		for client, key := range keys {
			if r.Header.Get("Authorization") == "Bearer "+key {
				matched = client
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]string{"client": matched}})
	}))
	defer server.Close()
	original := bridge.DefaultHubURL
	bridge.DefaultHubURL = server.URL
	defer func() { bridge.DefaultHubURL = original }()
	t.Setenv(profile.Current.EnvKey("HUB"), server.URL)
	for name, key := range keys {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.WriteString(w, key+"\n")
		w.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := installer.Pair(name, r); err != nil {
			t.Fatal(err)
		}
		r.Close()
	}
	for name := range keys {
		t.Run(name, func(t *testing.T) {
			in, writer := io.Pipe()
			reader, out := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			done := make(chan error, 1)
			go func() {
				done <- runClientBridge([]string{"--client", name}, in, out, io.Discard)
				out.Close()
			}()
			replies := make(chan string, 1)
			go func() {
				_, _ = io.WriteString(writer, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`+"\n")
				row, _ := bufio.NewReader(reader).ReadString('\n')
				replies <- row
				writer.Close()
			}()
			select {
			case reply := <-replies:
				var result struct{ Result struct{ Client string } }
				if json.Unmarshal([]byte(reply), &result) != nil || result.Result.Client != name {
					t.Fatal("client identity mismatch")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("pairing timed out")
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("stdio did not stop")
			}
		})
	}
	if err := runClientBridge([]string{"--client", "cursor"}, strings.NewReader(""), io.Discard, io.Discard); err == nil {
		t.Fatal("unpaired client used ambient owner key")
	}
	if err := runClientBridge([]string{"--client", "codex", "--hub", "http://127.0.0.1:1"}, strings.NewReader(""), io.Discard, io.Discard); err == nil {
		t.Fatal("paired key allowed for another endpoint")
	}
}
