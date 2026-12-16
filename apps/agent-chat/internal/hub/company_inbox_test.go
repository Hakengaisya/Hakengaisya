package hub

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestInboxRefreshRechecksTheSameSeatAndRejectsUnstableReads(t *testing.T) {
	for _, mode := range []string{"pause", "busy", "offline", "revoke", "rejoin"} {
		t.Run(mode, func(t *testing.T) {
			owner := context.Background()
			st, err := store.OpenWorkspace(owner, filepath.Join(t.TempDir(), "room.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			svc := NewService(st)
			grant := domain.Access{ServerID: "home", Role: "worker", Channels: []string{"general"}, Name: "Alice"}
			key, err := svc.SaveAccess(owner, "", grant, false)
			if err != nil {
				t.Fatal(err)
			}
			a, err := svc.ResolveAccess(owner, domain.KeyHash(key))
			if err != nil {
				t.Fatal(err)
			}
			ctx := domain.WithAccess(owner, a)
			join := domain.JoinRoomInput{Room: "general", AgentName: grant.Name, MCPSessionID: "original"}
			if _, err = svc.JoinRoom(ctx, join); err != nil {
				t.Fatal(err)
			}
			calls := 0
			evaluate := func(_ context.Context, input any) (companyChange, error) {
				calls++
				held := input.(map[string]any)["held"].(bool)
				if mode == "busy" || mode == "pause" && calls == 1 {
					paused := !held
					_, err = svc.UpdateRoom(owner, "general", domain.UpdateRoomInput{Paused: &paused})
				} else if mode == "offline" {
					_, err = svc.SetStatus(ctx, "general", a.Seats["general"], domain.StatusOffline)
				} else if mode == "revoke" {
					_, err = svc.SaveAccess(owner, a.ID, grant, true)
				} else if mode == "rejoin" {
					join.MCPSessionID = "another"
					_, err = svc.JoinRoom(ctx, join)
				}
				if err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(map[string]any{"held": held, "items": []string{}})
				return companyChange{Inbox: data}, nil
			}
			body, err := svc.readCompanyInbox(ctx, "general", a.Seats["general"], "original", evaluate, 2)
			if mode == "pause" {
				var result struct {
					Held bool `json:"held"`
				}
				if err != nil || calls != 2 || json.Unmarshal(body, &result) != nil || !result.Held {
					t.Fatalf("expected a fresh held inbox, got %s, calls=%d, err=%v", body, calls, err)
				}
				return
			}
			want := 1
			if mode == "busy" {
				want = 3
			}
			if err == nil || body != nil || calls != want {
				t.Fatalf("unexpected retry or stale data, calls=%d, err=%v, bytes=%d", calls, err, len(body))
			}
		})
	}
}
