package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

// Clients that validate arguments against the schema must be able to send a claim.
func TestCompanyActionSchemaOffersClaim(t *testing.T) {
	change := companyTool(true).InputSchema["properties"].(map[string]any)["change"].(map[string]any)
	ops := change["properties"].(map[string]any)["op"].(map[string]any)["enum"].([]string)
	if !slices.Contains(ops, "claim") {
		t.Fatalf("company_action does not accept claim: %v", ops)
	}
}

// Work actions check the session's join bindings: a join covers every channel it brought
// online, while an all-channel wait only binds the channels as waits.
func TestInvitationChannelsBindToTheSession(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, filepath.Join(t.TempDir(), "company.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := hub.NewService(st)
	srv := NewServer(svc)
	key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "worker", Channels: []string{"general", "delivery"}, Name: "Coder"}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	scoped := domain.WithAccess(ctx, a)
	call := func(session, tool, args string) {
		t.Helper()
		res, rpcErr := srv.callTool(scoped, session, tool, json.RawMessage(args))
		if rpcErr != nil || res.IsError {
			t.Fatalf("%s failed: %+v %+v", tool, res, rpcErr)
		}
	}

	watcher := srv.createSession()
	call(watcher.ID, "wait_for_messages", `{"all_channels":true,"timeout_sec":1}`)
	if srv.SessionSeat(watcher.ID, "delivery") != "" || !watcher.ownsSeat("delivery", a.Seats["delivery"]) {
		t.Fatal("an all-channel wait must bind the channels as waits only")
	}

	joiner := srv.createSession()
	call(joiner.ID, "join_room", `{"room":"general","agent_name":"Coder"}`)
	if got := srv.SessionSeat(joiner.ID, "delivery"); got != a.Seats["delivery"] {
		t.Fatalf("join did not bind the other channel to the session: %q", got)
	}
}
