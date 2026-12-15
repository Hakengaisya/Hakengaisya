package hub

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// fakeHarnessDir makes this test binary stand in for a harness CLI: started with the variable
// set, it records its arguments, working directory and stdin there, then exits like omp does
// for a session it cannot find.
const fakeHarnessDir = "HAKENGAISYA_TEST_FAKE_HARNESS"

func init() {
	dir := os.Getenv(fakeHarnessDir)
	if dir == "" {
		return
	}
	prompt, _ := io.ReadAll(os.Stdin)
	cwd, _ := os.Getwd()
	_ = os.WriteFile(filepath.Join(dir, "args"), []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "cwd"), []byte(cwd), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "stdin"), prompt, 0o600)
	if os.Args[len(os.Args)-1] == "missing-session" {
		_, _ = os.Stderr.WriteString(`Error: Session "missing-session" not found.`)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestOMPSeatResumesItsSessionWithThePromptOnStdin(t *testing.T) {
	if _, _, ok := SupportsAutoResume("oh-my-pi"); !ok {
		t.Fatal("an omp seat cannot be woken")
	}
	bin, record, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	name := "omp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(bin, name), self, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv(fakeHarnessDir, record)
	recorded := func(file string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(record, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	wake := func(session, prompt string) error {
		t.Helper()
		member := domain.Member{ClientType: "omp", ConversationRef: session, Workspace: workspace}
		_, wait, err := (&Service{}).defaultResumeRunner(context.Background(), member.ClientType, domain.Room{}, member, prompt)
		if err != nil {
			t.Fatalf("launch: %v", err)
		}
		return wait()
	}

	// A prompt that starts with a dash and spans lines must never reach the command line. The
	// escapes spell a multi-byte line; the release audit admits no CJK literal here.
	prompt := "--not-a-flag\n\u8bfb #backend \u7684\u65b0\u6d88\u606f\n"
	if err := wake("0199aaaa-bbbb-7ccc-8ddd-eeeeeeeeeeee", prompt); err != nil {
		t.Fatalf("wake: %v", err)
	}
	if got := recorded("args"); got != "-p\n--resume\n0199aaaa-bbbb-7ccc-8ddd-eeeeeeeeeeee" {
		t.Fatalf("omp arguments: %q", got)
	}
	if got := recorded("stdin"); got != prompt {
		t.Fatalf("prompt on stdin: %q", got)
	}
	want, _ := filepath.EvalSymlinks(workspace)
	if got, _ := filepath.EvalSymlinks(recorded("cwd")); !strings.EqualFold(got, want) {
		t.Fatalf("omp ran in %q, not the member workspace %q", got, want)
	}

	// omp refuses an unknown session instead of starting a fresh one; that is a failed wake.
	err = wake("missing-session", "anyone there?")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("a missing session counted as woken: %v", err)
	}

	// A reference shaped like an option never starts the harness.
	if err = os.Remove(filepath.Join(record, "args")); err != nil {
		t.Fatal(err)
	}
	member := domain.Member{ClientType: "omp", ConversationRef: " --auto-approve", Workspace: workspace}
	if _, _, err = (&Service{}).defaultResumeRunner(context.Background(), member.ClientType, domain.Room{}, member, "hi"); err == nil {
		t.Fatal("an option was accepted as a session")
	}
	if _, err = os.Stat(filepath.Join(record, "args")); !os.IsNotExist(err) {
		t.Fatalf("the harness ran with an option for a session: %v", err)
	}
}
