package updater

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/installer"
)

// A version whose program is still running stays complete; the other surplus version goes.
func TestPruneLeavesARunningVersion(t *testing.T) {
	if os.Getenv("HK_PRUNE_RUNNING") == "1" {
		time.Sleep(time.Minute)
		return
	}
	root := t.TempDir()
	id := func(c string) string { return strings.Repeat(c, 64) }
	base := time.Now().Add(-time.Hour)
	for i, c := range []string{"1", "2", "3", "4", "5"} {
		program, err := installer.VersionProgram(root, id(c))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(program), 0700); err != nil {
			t.Fatal(err)
		}
		if err := copyFile(program); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Dir(program), base, base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	busy, _ := installer.VersionProgram(root, id("1"))
	cmd := exec.Command(busy, "-test.run=^TestPruneLeavesARunningVersion$")
	cmd.Env = append(os.Environ(), "HK_PRUNE_RUNNING=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	prune(root, id("5"), id("4"))
	entries, err := os.ReadDir(filepath.Join(root, "versions"))
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name()[:1])
	}
	if strings.Join(left, "") != "1345" {
		t.Fatalf("kept %v, want the running version 1 and versions 3, 4 and 5", left)
	}
	if _, err := os.Stat(busy); err != nil {
		t.Fatalf("the running program was removed: %v", err)
	}
}

func copyFile(dst string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	in, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
