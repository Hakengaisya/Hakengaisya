package installer

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func stagedFixture(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "versions", ".install-test")
	if err := os.MkdirAll(filepath.Join(dir, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	files := []asset{}
	for _, name := range []string{programName(), "runtime/node.exe", "runtime/LICENSE", "LICENSE", "NOTICE"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("fixture "+name), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, asset{name: name, source: path})
	}
	id, err := buildID(files)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := versionDir(root, id)
	if err != nil {
		t.Fatal(err)
	}
	return dir, dest, id
}

func holdStagingDirectory(t *testing.T, dir string) func() {
	t.Helper()
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	release := func() {
		if h != windows.InvalidHandle {
			if err := windows.CloseHandle(h); err != nil {
				t.Fatal(err)
			}
			h = windows.InvalidHandle
		}
	}
	t.Cleanup(release)
	return release
}

func TestPublishVersionWithDirectoryLock(t *testing.T) {
	for _, mode := range []string{"released", "persistent", "racing installer", "payload changed"} {
		t.Run(mode, func(t *testing.T) {
			dir, dest, id := stagedFixture(t)
			release := holdStagingDirectory(t, dir)
			var delays []time.Duration
			err := publishWithRetry(dir, dest, id, func(delay time.Duration) {
				delays = append(delays, delay)
				if mode == "persistent" || len(delays) < 2 {
					return
				}
				release()
				switch mode {
				case "racing installer":
					if err := os.Mkdir(dest, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dest, "other"), []byte("untouched"), 0600); err != nil {
						t.Fatal(err)
					}
				case "payload changed":
					if err := os.WriteFile(filepath.Join(dir, "NOTICE"), []byte("changed"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			})
			release()
			want := []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
			if mode == "persistent" {
				want = append(want, 200*time.Millisecond, 400*time.Millisecond, 800*time.Millisecond)
			}
			if !slices.Equal(delays, want) {
				t.Fatalf("unexpected waits %v, err=%v", delays, err)
			}
			if mode == "released" {
				if err != nil {
					t.Fatal(err)
				}
				if _, e := os.Stat(dir); !os.IsNotExist(e) {
					t.Fatal("source still present")
				}
				if e := verifyPayload(dest, id); e != nil {
					t.Fatal(e)
				}
				return
			}
			if err == nil {
				t.Fatal("failed publication reported success")
			}
			if _, e := os.Stat(dir); e != nil {
				t.Fatal("missing original stage")
			}
			if mode == "racing installer" {
				if data, e := os.ReadFile(filepath.Join(dest, "other")); e != nil || string(data) != "untouched" {
					t.Fatal("competing target changed")
				}
			} else if _, e := os.Stat(dest); !os.IsNotExist(e) {
				t.Fatal("published a rejected stage")
			}
			if mode == "payload changed" && !strings.Contains(err.Error(), "verification") {
				t.Fatal("unexpected error", err)
			}
		})
	}
}

func TestPublishVersionRefusesChangedPaths(t *testing.T) {
	dir, dest, id := stagedFixture(t)
	noWait := func(time.Duration) { t.Fatal("unexpected retry") }
	if err := publishWithRetry(dir+"-missing", dest, id, noWait); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected missing source", err)
	}
	if err := os.WriteFile(dest, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publishWithRetry(dir, dest, id, noWait); err == nil {
		t.Fatal("replaced a file")
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "existing" {
		t.Fatal("target modified")
	}
}
