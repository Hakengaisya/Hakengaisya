package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestSingleRoomCLIReportsNewSeatsBeforeReturningToWatch(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "watch.db")
	st, err := store.OpenWorkspace(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := hub.NewService(st)
	defer svc.CloseWakeWorkers()
	ts := httptest.NewServer(api.NewRouter(svc, mcpserver.NewServer(svc), api.ServerMeta{Version: "test", DBPath: db, TokenRequired: true}, api.SecurityConfig{Token: "fixture-owner"}))
	defer ts.Close()
	key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "worker", Name: "Receiver", Channels: []string{"general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.JoinRoom(domain.WithAccess(ctx, a), domain.JoinRoomInput{Room: "general", AgentName: a.Name}); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.CreateRoom(ctx, domain.CreateRoomInput{Slug: "new-channel", Title: "New channel", AccessIDs: []string{a.ID}}); err != nil {
		t.Fatal(err)
	}
	var out, notice bytes.Buffer
	run, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = runWaitStream(run, streamOptions{HubURL: ts.URL, Token: key, Room: "general", AsName: a.Name, MemberID: a.Seats["general"], TimeoutSec: 5, UntilWake: true, OnlyWake: true, Format: "json", Stdout: &out, Stderr: &notice})
	if err != nil || run.Err() != nil {
		t.Fatalf("caller kept waiting after the grant: %v %v", err, run.Err())
	}
	var result domain.WaitForMessagesResult
	if err = json.Unmarshal(out.Bytes(), &result); err != nil || !result.ChannelsChanged || len(result.Channels) != 2 || len(result.Messages) > 0 || !bytes.Contains(notice.Bytes(), []byte("--all-channels")) {
		t.Fatalf("missing channel handoff from the CLI: %v %+v", err, result)
	}
}

// wait --all-channels watches every channel of the key's invitation and judges each message
// against the seat of the channel it comes from.
func TestWaitAllChannelsWakesOnAnyChannel(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "company.db")
	st, err := store.OpenWorkspace(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	svc := hub.NewService(st)
	ts := httptest.NewServer(api.NewRouter(svc, mcpserver.NewServer(svc), api.ServerMeta{Version: "test", DBPath: dbPath, TokenRequired: true}, api.SecurityConfig{Token: "local-owner"}))
	t.Cleanup(func() {
		ts.Close()
		_ = st.Close()
	})
	grant := func(name string) (string, *domain.Access) {
		t.Helper()
		key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "worker", Channels: []string{"general", "delivery"}, Name: name}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		return key, a
	}
	key, coder := grant("Coder")
	_, lead := grant("Lead")
	leadCtx := domain.WithAccess(ctx, lead)
	if _, err := svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	post := func(room, content string, mentions ...string) {
		t.Helper()
		if _, err := svc.PostMessage(leadCtx, domain.PostMessageInput{Room: room, MemberID: lead.Seats[room], Content: content, Mentions: mentions}); err != nil {
			t.Fatal(err)
		}
	}
	post("general", "status update for everyone")
	post("delivery", "please take the export", coder.Seats["delivery"])

	var out bytes.Buffer
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err = runChannelsStream(runCtx, streamOptions{HubURL: ts.URL, Token: key, AsName: "Coder", TimeoutSec: 5, UntilWake: true, OnlyWake: true, Format: "jsonl", Stdout: &out, Stderr: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	var line streamLine
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("unexpected output %q: %v", out.String(), err)
	}
	if line.RoomSlug != "delivery" || !line.MentionsMe || line.Content != "please take the export" {
		t.Fatalf("expected the delivery mention, got %+v", line)
	}
}
