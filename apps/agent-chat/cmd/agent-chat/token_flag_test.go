package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/profile"
)

const syntheticToken = "synthetic-private-flag-marker"

func isolateFlagEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range profile.Current.EnvKeys("TOKEN") {
		t.Setenv(key, syntheticToken)
	}
	for _, suffix := range []string{"HUB", "DB", "ADDR", "ALLOWED_ORIGINS"} {
		for _, key := range profile.Current.EnvKeys(suffix) {
			t.Setenv(key, "")
		}
	}
}

func TestPrivateTokenFlagPrecedence(t *testing.T) {
	current := profile.Current
	t.Cleanup(func() { profile.Current = current })
	profile.Current.EnvPrefix = "ROOM_FIXTURE"
	profile.Current.LegacyEnvPrefix = "ROOM_COMPAT"
	for _, tc := range []struct {
		primary, legacy string
		args            []string
		want            string
	}{
		{"", "", nil, ""},
		{"  ", " backup ", nil, "backup"},
		{" primary ", "backup", nil, "primary"},
		{"primary", "backup", []string{"--token=override"}, "override"},
		{"primary", "backup", []string{"--token", "first", "-token", "second"}, "second"},
		{"primary", "backup", []string{"--token="}, ""},
	} {
		t.Setenv("ROOM_FIXTURE_TOKEN", tc.primary)
		t.Setenv("ROOM_COMPAT_TOKEN", tc.legacy)
		fs := flag.NewFlagSet("fixture", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var target string
		ptr := tokenFlag(fs, &target, "Bearer token")
		if err := fs.Parse(tc.args); err != nil || ptr != &target || target != tc.want {
			t.Fatal("unexpected private flag precedence")
		}
		f := fs.Lookup("token")
		if f.DefValue != "" || f.Value.String() != "" {
			t.Fatal("token was stored in printable flag metadata")
		}
	}
}

func captureFlagHelp(t *testing.T, run func([]string) error, args []string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var buf bytes.Buffer
	copied := make(chan error, 1)
	go func() { _, err := io.Copy(&buf, r); copied <- err }()
	previous := os.Stderr
	var parseErr error
	func() {
		os.Stderr = w
		defer func() { os.Stderr = previous; w.Close() }()
		parseErr = run(args)
	}()
	if err := <-copied; err != nil {
		t.Fatal(err)
	}
	if parseErr == nil || (args[len(args)-1] == "--help" && !errors.Is(parseErr, flag.ErrHelp)) {
		t.Fatal("expected flag parsing to stop before execution")
	}
	if !strings.Contains(buf.String(), "-token") {
		t.Fatal("expected token usage to be present")
	}
	for _, marker := range []string{syntheticToken, "explicit-private-marker"} {
		if strings.Contains(buf.String(), marker) || strings.Contains(parseErr.Error(), marker) {
			t.Fatal("private value in flag diagnostics")
		}
	}
}

func TestPrivateTokenHelpAndErrors(t *testing.T) {
	isolateFlagEnvironment(t)
	commands := map[string]func([]string) error{
		"serve": runServe, "mcp-stdio": runMCPStdio, "rooms": runRooms,
		"join": runJoin, "wake": runWake, "set-status": runSetStatus,
		"invite": runInvite, "send": runSend, "ask": runAsk,
		"wait": runWait, "listen": runListen, "read": runRead, "search": runSearch,
		"who": runWho, "gc-attachments": runGCAttachments,
		"roadmap read":   func(args []string) error { return runRoadmap(append([]string{"read"}, args...)) },
		"roadmap update": func(args []string) error { return runRoadmap(append([]string{"update"}, args...)) },
	}
	for name, run := range commands {
		t.Run(name, func(t *testing.T) {
			captureFlagHelp(t, run, []string{"--help"})
			captureFlagHelp(t, run, []string{"--token", "explicit-private-marker", "--unknown-fixture-flag"})
		})
	}
	for _, interval := range []string{"0s", "invalid"} {
		captureFlagHelp(t, runWait, []string{"--wake-summary", interval})
	}
}
