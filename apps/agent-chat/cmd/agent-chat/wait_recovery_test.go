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

func TestForegroundWaitWithSavedReadCursor(t *testing.T) {
	for _, tc := range []struct {
		name               string
		standalone, byName bool
	}{
		{"invited-ID", false, false}, {"invited-name", false, true},
		{"standalone-ID", true, false}, {"standalone-name", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			key, joinCtx := "fixture-owner", ctx
			in := domain.JoinRoomInput{Room: "general", AgentName: "Watcher", ClientType: "cli", ConversationRef: "cli:watcher"}
			if !tc.standalone {
				key, err = svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: in.AgentName, Role: "worker", Channels: []string{"general"}}, false)
				if err != nil {
					t.Fatal(err)
				}
				a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
				if err != nil {
					t.Fatal(err)
				}
				joinCtx = domain.WithAccess(ctx, a)
				in.ClientType, in.ConversationRef, in.MCPSessionID = "fixture", "local-fixture", "editor"
			}
			joined, err := svc.JoinRoom(joinCtx, in)
			if err != nil {
				t.Fatal(err)
			}
			id := joined.Member.MemberID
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
			if tc.standalone {
				// Put the cutoff after the last heartbeat even on a coarse system clock.
				_, err = st.ReapStaleMembers(ctx, nil, nil, -time.Second, -time.Second)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				svc.DisconnectMCPSession(ctx, "editor")
			}
			before, err := st.GetMember(ctx, "general", id)
			if err != nil || !interruptedWait(before) {
				t.Fatalf("expected interrupted wait, got %s %v", before.Status, err)
			}
			pending := post("Read next")
			var out, notice bytes.Buffer
			opts := streamOptions{HubURL: ts.URL, Token: key, Room: "general", AsName: in.AgentName, MemberID: id, AfterSeq: -1, OnlyWake: true, UntilWake: true, TimeoutSec: 1, Format: "json", Stdout: &out, Stderr: &notice}
			if tc.byName {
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
			all, err := st.ListMembers(ctx, "general", false)
			if err != nil || len(all) != 2 || got.ConversationRef != joined.Member.ConversationRef || got.ClientType != joined.Member.ClientType {
				t.Fatalf("duplicate or changed member: %d %v", len(all), err)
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
