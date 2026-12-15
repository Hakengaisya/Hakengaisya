package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompactUpdates(t *testing.T) {
	for _, mode := range []string{"match", "old-release", "malformed", "missing-asset", "bad-size", "unsafe-url", "no-local-node", "different-node", "different-license", "changed-after-check", "missing-download", "bad-digest", "wrong-app", "extra-file", "both-bad", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			full := newFeed(t, now.Add(time.Hour))
			appFiles := map[string][]byte{bundleFiles[0]: full.files[bundleFiles[0]]}
			if mode == "wrong-app" {
				appFiles[bundleFiles[0]] = []byte("unverified program")
			}
			if mode == "extra-file" {
				appFiles["unexpected"] = []byte("no")
			}
			small := zipOf(t, appFiles)
			entry := fileEntry{Name: appArchiveAsset, Size: int64(len(small)), SHA256: digest(small)}
			if mode == "bad-digest" || mode == "both-bad" {
				small[7] ^= 1
			}
			if mode == "both-bad" {
				full.archive[7] ^= 1
			}
			full.manifest.AppArchive, _ = json.Marshal(entry)
			if mode == "old-release" {
				full.manifest.AppArchive = nil
			}
			if mode == "malformed" {
				full.manifest.AppArchive = json.RawMessage(`"unsupported"`)
			}
			var appReads, fullReads atomic.Int32
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/latest":
					a := []map[string]any{
						{"name": manifestAsset, "browser_download_url": srv.URL + "/manifest"},
						{"name": full.manifest.Archive.Name, "size": len(full.archive), "browser_download_url": srv.URL + "/full"},
					}
					if mode != "missing-asset" {
						raw, n := srv.URL+"/app", len(small)
						if mode == "unsafe-url" {
							raw = "http://example.invalid/app"
						}
						if mode == "bad-size" {
							n++
						}
						a = append(a, map[string]any{"name": entry.Name, "size": n, "browser_download_url": raw})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"assets": a})
				case "/manifest":
					_ = json.NewEncoder(w).Encode(full.manifest)
				case "/app":
					appReads.Add(1)
					if mode == "missing-download" {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write(small)
				case "/full":
					fullReads.Add(1)
					_, _ = w.Write(full.archive)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			m := managerFor(t, srv.URL+"/latest", now)
			m.installedDir = t.TempDir()
			if err := os.MkdirAll(filepath.Join(m.installedDir, "runtime"), 0700); err != nil {
				t.Fatal(err)
			}
			write := func(name string, b []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(m.installedDir, filepath.FromSlash(name)), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range bundleFiles[1:] {
				if mode == "no-local-node" && name == "runtime/node.exe" {
					continue
				}
				b := bytes.Clone(full.files[name])
				if mode == "different-node" && name == "runtime/node.exe" || mode == "different-license" && name == "runtime/LICENSE" {
					b[0] ^= 1
				}
				write(name, b)
			}
			status, err := m.Check(context.Background())
			if err != nil || !status.Available || appReads.Load()+fullReads.Load() != 0 {
				t.Fatalf("check %+v %v", status, err)
			}
			compact := mode == "match" || mode == "changed-after-check" || mode == "missing-download" || mode == "bad-digest" || mode == "wrong-app" || mode == "extra-file" || mode == "both-bad" || mode == "cancelled"
			if status.Latest.ReuseRuntime != compact {
				t.Fatalf("unexpected plan %+v", status.Latest)
			}
			if compact && (status.Latest.Size != int64(len(small)) || status.Latest.FullSize != int64(len(full.archive))) {
				t.Fatal("wrong compact size")
			}
			if !compact && status.Latest.Size != int64(len(full.archive)) {
				t.Fatal("wrong full size")
			}
			if mode == "changed-after-check" {
				write("runtime/LICENSE", []byte("changed"))
			}
			m.progress = &Progress{Total: status.Latest.Size}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "cancelled" {
				cancel()
			}
			dir, err := m.prepare(ctx, *status.Latest, t.TempDir())
			if mode == "both-bad" || mode == "cancelled" {
				if err == nil || dir != "" {
					t.Fatal("accepted an invalid transfer")
				}
				if mode == "cancelled" && appReads.Load()+fullReads.Load() != 0 {
					t.Fatal("retried after cancellation")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range full.manifest.Files {
				b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Name)))
				if err != nil || digest(b) != f.SHA256 {
					t.Fatal(f.Name, err)
				}
			}
			after := m.Status()
			if mode == "match" {
				if appReads.Load() != 1 || fullReads.Load() != 0 || !after.Latest.ReuseRuntime {
					t.Fatal("did not skip the full archive")
				}
			} else if fullReads.Load() != 1 || after.Latest.ReuseRuntime || after.Latest.Size != int64(len(full.archive)) {
				t.Fatal("failed to report the full transfer")
			}
			wantApp := int32(0)
			if compact && mode != "changed-after-check" {
				wantApp = 1
			}
			if appReads.Load() != wantApp || after.Progress.Done != after.Latest.Size || after.Progress.Total != after.Latest.Size {
				t.Fatalf("unexpected transfers: app=%d, progress=%+v", appReads.Load(), after.Progress)
			}
			if _, err = os.Stat(filepath.Join(dir, "unexpected")); !os.IsNotExist(err) {
				t.Fatal("unverified entry in bundle")
			}
		})
	}
}
