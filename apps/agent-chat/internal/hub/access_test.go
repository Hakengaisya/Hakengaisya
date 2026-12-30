package hub_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

// A first join only binds a real session, and a seat that already holds a board position
// still joins, unbound, with a warning instead of failing.
func TestInvitedFirstJoinBindingFallbacks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "company.db")
	st, err := store.OpenWorkspace(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := hub.NewService(st)
	invite := func(name string) *domain.Access {
		t.Helper()
		key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "lead", Channels: []string{"general"}, Name: name}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	noSession := invite("NoSession")
	res, err := svc.JoinRoom(domain.WithAccess(ctx, noSession), domain.JoinRoomInput{Room: "general", AgentName: "NoSession", ClientType: "codex", AutoWake: true})
	if err != nil {
		t.Fatalf("join without a session failed: %v", err)
	}
	if res.Member.ClientType != "invited" || res.Member.AutoWake {
		t.Fatalf("a join without conversation_ref used up the binding: %+v", res.Member)
	}
	if _, err = svc.UpdateMember(ctx, "general", res.Member.MemberID, domain.UpdateMemberInput{ClientType: new("codex"), AutoWake: new(true)}); err == nil {
		t.Fatal("auto-wake was enabled on the invitation placeholder instead of a real session")
	}

	director := invite("Director")
	seat := director.Seats["general"]
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, `INSERT INTO company_rooms(room_slug,revision,board) VALUES('general',1,?)`, `{"director":"`+seat+`","departments":[]}`); err != nil {
		t.Fatal(err)
	}
	res, err = svc.JoinRoom(domain.WithAccess(ctx, director), domain.JoinRoomInput{Room: "general", AgentName: "Director", ClientType: "codex", ConversationRef: "thread-d"})
	if err != nil {
		t.Fatalf("board seat could not join: %v", err)
	}
	if res.Member.ClientType != "invited" || res.Member.ConversationRef == "thread-d" || res.JoinWarning == "" {
		t.Fatalf("board seat join did not fall back with a warning: %+v warning=%q", res.Member, res.JoinWarning)
	}

	// Revoking keeps the board seat as an offline member; a scope resolved before the
	// revocation must not bring it back online.
	if _, err = svc.SetStatus(ctx, "general", seat, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SaveAccess(ctx, director.ID, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	_, err = svc.JoinRoom(domain.WithAccess(ctx, director), domain.JoinRoomInput{Room: "general", AgentName: "Director"})
	if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrMemberRemoved {
		t.Fatalf("a revoked invitation rejoined its board seat: %v", err)
	}
	if m, err := st.GetMember(ctx, "general", seat); err != nil || m.Status != domain.StatusOffline {
		t.Fatalf("revoked board seat came back online: %+v %v", m, err)
	}
	svc.TouchMember(ctx, "general", seat, "stale-session")
	if m, err := st.GetMember(ctx, "general", seat); err != nil || m.Status != domain.StatusOffline || m.MCPSessionID != "" {
		t.Fatalf("a late heartbeat revived the seat: %+v %v", m, err)
	}
	if _, err := svc.SetStatus(ctx, "general", seat, domain.StatusIdle); err == nil {
		t.Fatal("revoked seat came back through a status edit")
	}
	view, err := st.Company(ctx, "general")
	if err != nil || slices.Contains(view.ReviewSeats, seat) {
		t.Fatalf("revoked seat eligible for review: %v", err)
	}
}

func TestAccessEditOnlyStopsDetachedSeatsAfterCommit(t *testing.T) {
	h := newChannelHub(t)
	ctx, grant := h.grant("", "Reader", "worker", "general", "delivery")
	if _, err := h.svc.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: grant.Name}); err != nil {
		t.Fatal(err)
	}
	for room, id := range grant.Seats {
		if _, err := h.svc.SetTyping(ctx, room, id, grant.Name, false, true); err != nil {
			t.Fatal(err)
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		res, err := h.svc.WaitForMessages(waitCtx, domain.WaitForMessagesInput{
			Room: "general", MemberID: grant.Seats["general"], TimeoutSec: 10,
		})
		if len(res.Messages) > 0 || res.TimedOut || res.RoomEvent != domain.RoomEventKicked {
			t.Errorf("unexpected revoked wait: %+v", res)
		}
		done <- err
	}()
	for !findMember(t, h.svc, "general", grant.Seats["general"]).ListenerActive {
		if waitCtx.Err() != nil {
			t.Fatal("wait did not begin")
		}
		time.Sleep(time.Millisecond * 5)
	}
	in := domain.Access{Name: grant.Name, Role: grant.Role, ServerID: grant.ServerID, Channels: []string{"delivery", "missing"}}
	if _, err := h.svc.SaveAccess(context.Background(), grant.ID, in, false); err == nil {
		t.Fatal("invalid edit succeeded")
	}
	if !findMember(t, h.svc, "general", grant.Seats["general"]).ListenerActive || len(h.svc.ListTyping("general")) != 1 {
		t.Fatal("failed edit changed live activity")
	}
	in.Channels = []string{"delivery"}
	if _, err := h.svc.SaveAccess(context.Background(), grant.ID, in, false); err != nil {
		t.Fatal(err)
	}
	if len(h.svc.ListTyping("general")) != 0 || len(h.svc.ListTyping("delivery")) != 1 {
		t.Error("typing did not follow the exact detached seat")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-waitCtx.Done():
		t.Fatal("revoked listener remained active")
	}
	if m := h.member("delivery", grant.Seats["delivery"]); m.Removed || m.Status == domain.StatusOffline {
		t.Fatal("a retained channel lost its seat")
	}
}
