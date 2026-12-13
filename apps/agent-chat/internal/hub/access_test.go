package hub_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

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
}
