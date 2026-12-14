package installer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// company:test builds the actual executable and private runtime before the Go tests.
func TestRestoreKeepsLastKnownGoodRollbackTarget(t *testing.T) {
	home := mockHome(t)
	source, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "dist", "hakengaisya.exe"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{source, filepath.Join(filepath.Dir(source), "runtime", privateNode)} {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Skip("Run company:build first to test version recovery with real Windows binaries")
		}
	}
	root, err := installRoot(home)
	if err != nil || !strings.HasPrefix(root, home+string(filepath.Separator)) {
		t.Fatal("expected an isolated installation")
	}
	notice, err := os.ReadFile(filepath.Join(filepath.Dir(source), "runtime", "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(home, "test-bundle")
	if err := os.MkdirAll(filepath.Join(staging, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"hakengaisya.exe", filepath.Join("runtime", privateNode)} {
		if err := os.Link(filepath.Join(filepath.Dir(source), f), filepath.Join(staging, f)); err != nil {
			data, err := os.ReadFile(filepath.Join(filepath.Dir(source), f))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(staging, f), data, 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	install := func(extraLines int) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(staging, "runtime", "LICENSE"), append(notice, strings.Repeat("\n", extraLines)...), 0600); err != nil {
			t.Fatal(err)
		}
		result, err := Install(filepath.Join(staging, "hakengaisya.exe"), "none", false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result.VersionID
	}
	a, b, c := install(0), install(1), install(2)
	if a == b || b == c || a == c {
		t.Fatal("expected three distinct version directories")
	}
	check := func(want, prior string) {
		t.Helper()
		if got, prev := Selected(); got != want || prev != prior {
			t.Fatalf("selected %s / %s, want %s / %s", got, prev, want, prior)
		}
	}
	check(c, b)
	if err := os.WriteFile(filepath.Join(staging, "runtime", "LICENSE"), notice, 0600); err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("fixture rejected activation")
	_, err = InstallWithActivation(filepath.Join(staging, "hakengaisya.exe"), "none", false, nil, func(r InstallResult) error {
		if r.VersionID != a {
			t.Fatal("unexpected staged build")
		}
		check(a, c)
		return rejected
	})
	if !errors.Is(err, rejected) {
		t.Fatalf("missing failure: %v", err)
	}
	check(c, b)
	if err := Restore(b, a); err != nil {
		t.Fatal(err)
	}
	check(b, a)
	if _, err := Rollback(); err != nil {
		t.Fatal(err)
	}
	check(a, b)
	if err := Restore(b, ""); err != nil {
		t.Fatal(err)
	}
	check(b, b)
	if _, err := Rollback(); err != nil {
		t.Fatal(err)
	}
	check(b, b)
}
