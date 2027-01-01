package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLauncherConflictOnlyChecksFirstLocalMatch(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "stable path")
	old := filepath.Join(home, "older")
	absent := filepath.Join(home, "absent")
	for _, dir := range []string{root, old} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	exe := programName()
	target := filepath.Join(root, exe)
	alternate := filepath.Join(old, exe)
	if err := os.WriteFile(alternate, []byte("inert placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	list := func(entries ...string) string { return strings.Join(entries, string(os.PathListSeparator)) }
	for _, installed := range []bool{false, true} {
		if installed {
			if err := os.WriteFile(target, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, tc := range []struct {
			path string
			warn bool
		}{
			{list(old, root), true}, {list(root, old), false}, {list(absent, old), true},
			{list("", ".", "relative", absent), false}, {list(old), true}, {"", false},
		} {
			if got := launcherConflict(target, tc.path); got != tc.warn {
				t.Errorf("installed=%v, PATH=%q: got %v", installed, tc.path, got)
			}
		}
	}
	if runtime.GOOS == "windows" && launcherConflict(target, list(strings.ToUpper(root), old)) {
		t.Fatal("same Windows launcher reported as a conflict")
	}
	alias := filepath.Join(home, "alias")
	if err := os.Mkdir(alias, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, filepath.Join(alias, exe)); err == nil && launcherConflict(target, list(alias, old)) {
		t.Fatal("same file reported as a conflict")
	}
	if data, err := os.ReadFile(alternate); err != nil || string(data) != "inert placeholder" {
		t.Fatal("candidate was modified")
	}
}

func TestLauncherConflictPreviewIsReadOnly(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows installation layout")
	}
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	t.Setenv("PATH", home)
	if err := os.WriteFile(filepath.Join(home, programName()), []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := Install("unused", "none", true, nil)
	if err != nil || len(preview.Warnings) != 1 || !strings.Contains(preview.Warnings[0], "PATH") || strings.Contains(preview.Warnings[0], home) {
		t.Fatalf("unexpected preview: %+v, %v", preview, err)
	}
	if _, err = os.Stat(preview.BinaryPath); !os.IsNotExist(err) {
		t.Fatal("preview changed the installed launcher")
	}
	t.Setenv("PATH", filepath.Dir(preview.BinaryPath))
	clean, err := Install("unused", "none", true, nil)
	if err != nil || len(clean.Warnings) > 0 {
		t.Fatalf("false warning: %v, %v", clean.Warnings, err)
	}
}
