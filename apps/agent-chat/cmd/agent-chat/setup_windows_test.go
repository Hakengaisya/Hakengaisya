package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/bridge"
	"github.com/agent-chat/agent-chat/internal/installer"
)

func isolatedSetup(t *testing.T) (*desktopSetup, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("HAKENGAISYA_DB", "")
	t.Setenv("HAKENGAISYA_TOKEN", "")
	root, err := installer.InstallRoot()
	if err != nil || !strings.HasPrefix(root, home+string(os.PathSeparator)) {
		t.Fatalf("fixture root not isolated: %v", err)
	}
	db := bridge.DefaultDBPath()
	if !strings.HasPrefix(db, home+string(os.PathSeparator)) {
		t.Fatal("fixture db not isolated")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if addr == bridge.DefaultAddr {
		ln.Close()
		t.Fatal("fixture must not use the desktop port")
	}
	ln.Close()
	return newDesktopSetup(root, addr, db), home
}

func TestSetupRejectsOtherServicesAndWrongInstallations(t *testing.T) {
	s, home := isolatedSetup(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"service":"unrelated","status":"ok","pid":9090}`))
	}))
	defer ts.Close()
	s.addr = strings.TrimPrefix(ts.URL, "http://")
	if _, err := s.install("missing.exe", "none", nil); err == nil || !strings.Contains(err.Error(), "another service") {
		t.Fatalf("unexpected probe: %v", err)
	}
	if err := s.verifyTarget(&desktopHub{Exe: filepath.Join(home, "Downloads", "hakengaisya-room.exe")}); err == nil {
		t.Fatal("unmanaged program accepted")
	}
	if active, _ := installer.Selected(); active != "" {
		t.Fatal("selected a version on conflict")
	}
	if !ownsDesktopSocket(&desktopHub{PID: os.Getpid(), Addr: s.addr}) || ownsDesktopSocket(&desktopHub{PID: os.Getpid() + 1, Addr: s.addr}) {
		t.Fatal("failed to match the TCP listener by PID")
	}
}

// Set the fixture paths to complete local bundles, each next to its own runtime directory.
func TestSetupReplacesAnActiveDesktop(t *testing.T) {
	t.Run("installed", func(t *testing.T) { testDesktopHandover(t, false) })
	if os.Getenv("HAKENGAISYA_TEST_PRIOR_EXE") != "" {
		t.Run("direct", func(t *testing.T) { testDesktopHandover(t, true) })
	}
}

func testDesktopHandover(t *testing.T, direct bool) {
	candidate := os.Getenv("HAKENGAISYA_TEST_SETUP_EXE")
	if candidate == "" {
		var err error
		candidate, err = filepath.Abs(filepath.Join("..", "..", "..", "..", "dist", "hakengaisya.exe"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = os.Stat(candidate); os.IsNotExist(err) {
			t.Skip("run company:build before checking a desktop upgrade")
		}
	}
	oldBundle := os.Getenv("HAKENGAISYA_TEST_PRIOR_EXE")
	s, home := isolatedSetup(t)
	active := func() *desktopHub {
		t.Helper()
		h, err := s.probe()
		if err != nil || h == nil {
			t.Fatalf("Hub not running: %v", err)
		}
		if !strings.HasPrefix(h.Exe, home+string(os.PathSeparator)) {
			t.Fatal("unexpected fixture process")
		}
		return h
	}
	t.Cleanup(func() {
		h, err := s.probe()
		if err == nil && h != nil && strings.HasPrefix(h.Exe, home+string(os.PathSeparator)) && ownsDesktopSocket(h) {
			proc, err := os.FindProcess(h.PID)
			if err == nil {
				_ = proc.Kill()
				_, _ = proc.Wait()
			}
		}
	})
	if direct {
		program := filepath.Join(home, ".local", "bin", "hakengaisya-room.exe")
		if err := os.MkdirAll(filepath.Dir(program), 0700); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(oldBundle)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(program, data, 0700); err != nil {
			t.Fatal(err)
		}
		if err = s.launch(program, ""); err != nil {
			t.Fatal(err)
		}
	} else if oldBundle != "" {
		if out, err := exec.Command(oldBundle, "install", "--clients", "none").CombinedOutput(); err != nil {
			t.Fatalf("seed earlier package %v %s", err, out)
		}
		id, _ := installer.Selected()
		program, err := installer.VersionProgram(s.root, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.launch(program, id); err != nil {
			t.Fatal(err)
		}
	} else {
		if _, err := s.install(candidate, "none", nil); err != nil {
			t.Fatal(err)
		}
	}
	before := active()
	if direct && before.Build != "" {
		t.Fatal("expected an unpackaged Hub")
	}
	owner, err := s.session(before)
	if err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Posted bool `json:"posted"`
	}
	if err := s.request("POST", "/api/v1/rooms/general/messages", owner, map[string]any{
		"as_human": true, "author_name": "Fixture", "content": "survive setup",
	}, &reply); err != nil || !reply.Posted {
		t.Fatalf("could not seed message: %v", err)
	}
	if oldBundle != "" {
		wrong := *s
		wrong.db = filepath.Join(home, "other.db")
		if _, err := wrong.install(candidate, "none", nil); err == nil || active().PID != before.PID {
			t.Fatal("a mismatched workspace was not left intact")
		}
		s.start = func(string, string) error { return errors.New("simulated startup failure") }
		if _, err := s.install(candidate, "none", nil); err == nil || !strings.Contains(err.Error(), "earlier Hub has been restarted") {
			t.Fatalf("missing automatic rollback: %v", err)
		}
		s.start = s.launch
		recovered := active()
		id, _ := installer.Selected()
		expectedID := before.Build
		if !direct {
			expectedID = filepath.Base(filepath.Dir(before.Exe))
		}
		if id != expectedID || recovered.Build != before.Build || recovered.PID == before.PID {
			t.Fatal("failed build still selected or wrong process after recovery")
		}
		t.Log("failed candidate restored previous selection and restarted prior process")
		before = recovered
	}
	result, err := s.install(candidate, "none", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := active()
	if now.Build != result.VersionID || !now.Handover {
		t.Fatal("new Hub did not take over")
	}
	if oldBundle != "" && (before.PID == now.PID || before.Build == now.Build) {
		t.Fatal("old build still active")
	}
	session, err := s.session(now)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := s.request("GET", "/api/v1/rooms/general/messages?after_seq=0", session, nil, &page); err != nil || len(page.Messages) != 1 || page.Messages[0].Content != "survive setup" {
		t.Fatalf("message did not survive activation: %v", err)
	}
	if _, err = s.install(candidate, "none", nil); err != nil || active().PID != now.PID {
		t.Fatalf("reinstall restarted the same build: %v", err)
	}
	t.Log("active build matched, history intact, identical reinstall preserved PID")
	// A change to the packaged runtime notice yields a second, valid local fixture build.
	next := filepath.Join(home, "second")
	if err := os.MkdirAll(filepath.Join(next, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{filepath.Base(candidate), "runtime/node.exe", "runtime/LICENSE"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(candidate), filename))
		if err != nil {
			t.Fatal(err)
		}
		if filename == "runtime/LICENSE" {
			data = append(data, '\n')
		}
		if err = os.WriteFile(filepath.Join(next, filename), data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	result, err = s.install(filepath.Join(next, filepath.Base(candidate)), "none", nil)
	if err != nil {
		t.Fatal(err)
	}
	after := active()
	if after.PID == now.PID || after.Build != result.VersionID || after.Build == now.Build {
		t.Fatal("cooperative handover did not switch processes")
	}
	t.Logf("cooperative handover completed in %v", time.Since(started))
}
