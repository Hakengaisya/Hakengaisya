package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestSwitchAntigravityKeepsSeatAndRejectsStaleChanges(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "switch.db")
	st, err := OpenWorkspace(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	key, err := st.SaveAccess(ctx, "", domain.Access{Name: "Avery", ServerID: "home", Role: "lead", Channels: []string{"general", "delivery"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	const original = "11111111-2222-4333-8444-555555555555"
	const target = "22222222-2222-4333-8444-555555555555"
	id := a.Seats["general"]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.writer.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE members SET client_type='antigravity',conversation_ref=?,workspace=?,status='idle',last_read_seq=7,last_delivered_seq=9 WHERE member_id=?`, original, t.TempDir(), id)
	before, err := st.GetMember(ctx, "general", id)
	if err != nil {
		t.Fatal(err)
	}
	fail := func() {
		t.Helper()
		if _, err := st.SwitchAntigravityCLI(ctx, a, before, target); err == nil {
			t.Fatal("unsafe switch was applied")
		}
		if ok, _ := st.HasAntigravityCLI(ctx, before); ok {
			t.Fatal("failed switch persisted a CLI marker")
		}
	}
	if _, err = st.SwitchAntigravityCLI(domain.WithAccess(ctx, a), a, before, target); err == nil {
		t.Fatal("invited client changed binding")
	}
	exec("UPDATE members SET muted=1 WHERE member_id=?", id)
	fail()
	exec("UPDATE members SET muted=0,status='working' WHERE member_id=?", id)
	fail()
	exec("UPDATE members SET status='idle',mcp_session_id='changed' WHERE member_id=?", id)
	fail()
	exec("UPDATE members SET mcp_session_id='' WHERE member_id=?", id)
	exec("INSERT INTO member_wakes(member_id,pending_seq) VALUES(?,11)", id)
	fail()
	exec("UPDATE member_wakes SET pending_seq=0 WHERE member_id=?", id)
	exec("INSERT INTO member_wakes(member_id,worker_thread) VALUES(?,?)", a.Seats["delivery"], target)
	fail()
	exec("UPDATE member_wakes SET worker_thread='' WHERE member_id=?", a.Seats["delivery"])
	exec("INSERT INTO company_rooms(room_slug,revision,board) VALUES('general',1,json_object('director',?))", id)
	fail()
	exec("UPDATE company_rooms SET board='{}' WHERE room_slug='general'")
	exec("UPDATE rooms SET paused=1 WHERE slug='general'")
	fail()
	exec("UPDATE rooms SET paused=0 WHERE slug='general'")
	other, err := st.GetMember(ctx, "delivery", a.Seats["delivery"])
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, err := st.SwitchAntigravityCLI(ctx, a, before, target); results <- err }()
	}
	left, right := <-results, <-results
	if (left == nil) == (right == nil) {
		t.Fatalf("concurrent commits: %v, %v", left, right)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = OpenWorkspace(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	now, err := st.GetMember(ctx, "general", id)
	if err != nil || now.ConversationRef != target || now.Workspace != before.Workspace || now.AutoWake != before.AutoWake || now.LastReadSeq != 7 || now.LastDeliveredSeq != 9 || now.Role != before.Role || now.DisplayName != before.DisplayName {
		t.Fatal("identity or cursor changed")
	}
	if ok, err := st.HasAntigravityCLI(ctx, now); err != nil || !ok {
		t.Fatal("switch was lost")
	}
	if _, err := st.SwitchAntigravityCLI(ctx, a, now, original); err == nil {
		t.Fatal("reverse switch succeeded")
	}
	sibling, err := st.GetMember(ctx, "delivery", a.Seats["delivery"])
	if err != nil || sibling.ConversationRef != other.ConversationRef || sibling.ClientType != other.ClientType {
		t.Fatal("another channel changed")
	}
}
