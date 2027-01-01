package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/installer"
)

func TestStatusReportsLauncherConflictWithoutPaths(t *testing.T) {
	m := &Manager{state: "idle", installedDir: "fixture-private-path", launcherConflict: true}
	body, err := json.Marshal(m.Status())
	if err != nil || !bytes.Contains(body, []byte(`"launcher_conflict":true`)) || bytes.Contains(body, []byte(m.installedDir)) {
		t.Fatalf("unsafe update status: %s, %v", body, err)
	}
	m.launcherConflict = false
	body, err = json.Marshal(m.Status())
	if err != nil || bytes.Contains(body, []byte("launcher_conflict")) {
		t.Fatal("unexpected launcher warning")
	}
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type feed struct {
	files    map[string][]byte // archive entries
	manifest Manifest
	archive  []byte
}

// newFeed builds a release whose manifest matches its archive; tests then break one part.
func newFeed(t *testing.T, builtAt time.Time) *feed {
	f := &feed{files: map[string][]byte{}}
	for _, name := range bundleFiles {
		f.files[name] = []byte("content of " + name)
	}
	f.archive = zipOf(t, f.files)
	f.manifest = Manifest{Schema: 1, Platform: platform, Version: "test", Commit: "abc", BuiltAt: builtAt.UTC().Format(time.RFC3339),
		BuildID: strings.Repeat("b", 64), Archive: fileEntry{Name: "bundle.zip", Size: int64(len(f.archive)), SHA256: digest(f.archive)}}
	for _, name := range bundleFiles {
		f.manifest.Files = append(f.manifest.Files, fileEntry{Name: name, Size: int64(len(f.files[name])), SHA256: digest(f.files[name])})
	}
	return f
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		e, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = e.Write(data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *feed) serve(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{"html_url": srv.URL, "published_at": "2026-12-14T00:00:00Z", "body": "notes",
				"assets": []map[string]any{
					{"name": manifestAsset, "size": 1, "browser_download_url": srv.URL + "/manifest.json"},
					{"name": "bundle.zip", "size": len(f.archive), "browser_download_url": srv.URL + "/bundle.zip"},
				}})
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(f.manifest)
		case "/bundle.zip":
			_, _ = w.Write(f.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func managerFor(t *testing.T, latest string, builtAt time.Time) *Manager {
	t.Setenv("HAKENGAISYA_UPDATE_SOURCE", latest)
	src, err := newSource()
	if err != nil {
		t.Fatal(err)
	}
	return &Manager{
		opts:    Options{DBPath: filepath.Join(t.TempDir(), "company.db")},
		current: installer.Build{BuildID: strings.Repeat("a", 64), BuiltAt: builtAt.UTC().Format(time.RFC3339), Installed: true},
		src:     src, state: "idle",
	}
}

func TestFailedRetryNeverRestoresTheFailedBuildAsPrevious(t *testing.T) {
	current := strings.Repeat("a", 64)
	candidate := strings.Repeat("b", 64)
	older := strings.Repeat("c", 64)
	for _, previous := range []string{candidate, strings.ToUpper(candidate)} {
		if got := recoveryTarget(current, previous, candidate); got != current {
			t.Fatalf("manual rollback would select failed build %s", got)
		}
	}
	if got := recoveryTarget(current, older, candidate); got != older {
		t.Fatal("lost the previous working version")
	}
}

func TestOnlyANewerReleaseIsOffered(t *testing.T) {
	now := time.Now()
	f := newFeed(t, now.Add(time.Hour))
	srv := f.serve(t)
	m := managerFor(t, srv.URL+"/latest", now)
	status, err := m.Check(context.Background())
	if err != nil || !status.Available || status.Latest.BuildID != f.manifest.BuildID || status.Latest.Size != int64(len(f.archive)) {
		t.Fatalf("newer release not offered: %+v %v", status, err)
	}
	if _, err := m.Apply(strings.Repeat("c", 64)); !errors.Is(err, ErrStale) {
		t.Fatalf("applied a build that was not checked: %v", err)
	}
	// A copy installed after the latest release must not be offered that older build.
	f.manifest.BuiltAt = now.Add(-time.Hour).UTC().Format(time.RFC3339)
	if status, err = m.Check(context.Background()); err != nil || status.Available {
		t.Fatalf("older release offered: %+v %v", status, err)
	}
	if _, err := m.Apply(f.manifest.BuildID); !errors.Is(err, ErrNotNewer) {
		t.Fatalf("installed an older release: %v", err)
	}
}

func TestTamperedDownloadsAreRejected(t *testing.T) {
	now := time.Now()
	// Each case keeps the earlier layers consistent so the named check is the one that fails.
	cases := map[string]func(f *feed){
		"archive digest": func(f *feed) { f.archive[len(f.archive)/2] ^= 1 },
		"file digest": func(f *feed) {
			f.files["runtime/node.exe"] = []byte("replaced runtime")
			f.archive = zipOf(t, f.files)
			f.manifest.Archive.Size, f.manifest.Archive.SHA256 = int64(len(f.archive)), digest(f.archive)
		},
		"extra file": func(f *feed) {
			f.files["payload.exe"] = []byte("x")
			f.archive = zipOf(t, f.files)
			f.manifest.Archive.Size, f.manifest.Archive.SHA256 = int64(len(f.archive)), digest(f.archive)
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFeed(t, now.Add(time.Hour))
			breakIt(f)
			srv := f.serve(t)
			m := managerFor(t, srv.URL+"/latest", now)
			if _, err := m.Check(context.Background()); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			archive := filepath.Join(dir, "bundle.zip")
			err := m.download(context.Background(), *m.latest, archive)
			if name != "archive digest" && err != nil {
				t.Fatalf("download failed before the %s check: %v", name, err)
			}
			if err == nil {
				err = extract(archive, filepath.Join(dir, "bundle"), m.latest.manifest.Files)
			}
			if err == nil {
				t.Fatal("a tampered release passed verification")
			}
		})
	}
}

func TestReleaseDownloadsStayOnTheReleaseHost(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer elsewhere.Close()
	redirect := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/latest", http.StatusFound))
	defer redirect.Close()
	m := managerFor(t, redirect.URL+"/latest", time.Now())
	if _, err := m.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "left the release host") {
		t.Fatalf("followed a redirect to another host: %v", err)
	}
}

// The owner keeps three installed versions: the new build, the one it replaced and the newest
// other one. Leftovers of an earlier interrupted removal are swept as well.
func TestPruneKeepsThreeVersions(t *testing.T) {
	root := t.TempDir()
	versions := filepath.Join(root, "versions")
	id := func(c string) string { return strings.Repeat(c, 64) }
	base := time.Now().Add(-time.Hour)
	for i, c := range []string{"1", "2", "3", "4", "5"} {
		dir := filepath.Join(versions, id(c))
		if err := os.MkdirAll(filepath.Join(dir, "runtime"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, base, base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	leftover := filepath.Join(versions, ".remove-"+id("0"))
	if err := os.MkdirAll(leftover, 0700); err != nil {
		t.Fatal(err)
	}
	// 5 is the new build and 2 the one it replaced; 4 is the newest of the rest.
	prune(root, id("5"), id("2"))
	entries, err := os.ReadDir(versions)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name()[:1])
	}
	if strings.Join(left, "") != "245" {
		t.Fatalf("kept %v, want the new, the replaced and the newest other build", left)
	}
}

func TestRestartResultAppearsWithoutAnotherRestart(t *testing.T) {
	m := managerFor(t, "http://127.0.0.1:1/latest", time.Now())
	if m.Status().LastResult != nil {
		t.Fatal("unexpected result before any update")
	}
	b, _ := json.Marshal(Result{Status: "rolled_back", From: "a", To: "b", Error: "did not answer"})
	if err := os.WriteFile(resultPath(m.opts.DBPath), b, 0600); err != nil {
		t.Fatal(err)
	}
	if r := m.Status().LastResult; r == nil || r.Status != "rolled_back" || r.Error != "did not answer" {
		t.Fatalf("result written by the helper is not reported: %+v", r)
	}
}
