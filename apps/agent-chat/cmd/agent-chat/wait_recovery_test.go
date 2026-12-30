package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestInvitedForegroundWaitWithSavedReadCursor(t *testing.T) {
	for _, byName := range []bool{false, true} {
		name := "member"
		if byName {
			name = "name"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			st, err := store.OpenWorkspace(ctx, ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			svc := hub.NewService(st)
			defer svc.CloseWakeWorkers()
			ts := httptest.NewServer(api.NewRouter(svc, mcpserver.NewServer(svc), api.ServerMeta{TokenRequired: true}, api.SecurityConfig{Token: "fixture-owner"}))
			defer ts.Close()
			key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: "Watcher", Role: "worker", Channels: []string{"general"}}, false)
			if err != nil {
				t.Fatal(err)
			}
			a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
			if err != nil {
				t.Fatal(err)
			}
			id := a.Seats["general"]
			if _, err = svc.JoinRoom(domain.WithAccess(ctx, a), domain.JoinRoomInput{Room: "general", AgentName: a.Name, ClientType: "fixture", ConversationRef: "local-fixture", MCPSessionID: "editor"}); err != nil {
				t.Fatal(err)
			}
			post := func(text string) int64 {
				t.Helper()
				sent, err := svc.PostHumanMessage(ctx, "general", "Editor", text, domain.KindChat, nil, []string{id}, "", "", nil)
				if err != nil || sent.Message == nil {
					t.Fatal(err)
				}
				return sent.Message.Seq
			}
			read := post("Read first")
			if _, err = st.MarkRead(ctx, "general", id, read); err != nil {
				t.Fatal(err)
			}
			svc.DisconnectMCPSession(ctx, "editor")
			pending := post("Read next")
			var out, notice bytes.Buffer
			opts := streamOptions{HubURL: ts.URL, Token: key, Room: "general", AsName: a.Name, MemberID: id, AfterSeq: -1, OnlyWake: true, UntilWake: true, TimeoutSec: 1, Format: "json", Stdout: &out, Stderr: &notice}
			if byName {
				opts.MemberID = ""
			}
			run, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			if err = runWaitStream(run, opts); err != nil {
				t.Fatal(err)
			}
			var result domain.WaitForMessagesResult
			if err = json.Unmarshal(out.Bytes(), &result); err != nil || len(result.Messages) != 1 || result.Messages[0].Seq != pending {
				t.Fatalf("wrong recovered delivery: %v, %d messages", err, len(result.Messages))
			}
			got, err := st.GetMember(ctx, "general", id)
			if err != nil || got.LastReadSeq != read || got.LastDeliveredSeq != pending || got.Status == domain.StatusOffline || got.MCPSessionID != "" {
				t.Fatalf("unexpected cursors or binding: %+v, %v", got, err)
			}
			if _, err = svc.SetStatus(ctx, "general", id, domain.StatusOffline); err != nil {
				t.Fatal(err)
			}
			post("Stay offline")
			out.Reset()
			err = runWaitStream(run, opts)
			if d, ok := domain.AsError(err); !ok || d.Code != domain.ErrMemberOffline || out.Len() != 0 {
				t.Fatalf("manual offline overridden: %v", err)
			}
		})
	}
}
