package store

import (
	"context"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func dismissalFixture(t *testing.T) (*Store, *domain.Access, string) {
	t.Helper()
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	key, err := st.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: "Partner", Role: "lead", Channels: []string{"general", "delivery"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	digest := domain.KeyHash(key)
	access, err := st.ResolveAccess(ctx, digest)
	if err != nil {
		t.Fatal(err)
	}
	return st, access, digest
}

func TestDismissalFormerInvitationRequiresEvidenceAndSelection(t *testing.T) {
	ctx := context.Background()
	st, a, digest := dismissalFixture(t)
	room, err := st.GetRoom(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	ordinary, err := st.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Offline", ClientType: "fixture", ConversationRef: "ordinary"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = st.SetMemberStatus(ctx, "general", ordinary.Member.MemberID, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	local, err := st.NewLocalAgent(ctx, room, "Local", "codex-worker", t.TempDir(), "local-worker", AgentOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.writer.ExecContext(ctx, "UPDATE members SET status='offline',auto_wake=0,status_reason='access_revoked' WHERE member_id=?", local.MemberID); err != nil {
		t.Fatal(err)
	}

	// Simulate a pre-marker invitation that lost one channel while another remains usable.
	orphan := a.Seats["general"]
	if _, err = st.writer.ExecContext(ctx, "DELETE FROM workspace_seats WHERE member_id=?", orphan); err != nil {
		t.Fatal(err)
	}
	if _, _, err = st.PreviewDismissal(domain.WithAccess(ctx, a), "home", ""); err == nil {
		t.Fatal("member previewed owner data")
	}
	if _, _, err = st.PreviewDismissal(ctx, "other", a.ID); err == nil {
		t.Fatal("invitation crossed servers")
	}
	p, _, err := st.PreviewDismissal(ctx, "home", "")
	if err != nil || len(p.Seats) != 1 || p.Seats[0].Member != orphan {
		t.Fatalf("former seats = %#v, %v", p.Seats, err)
	}
	c := DismissalChange{Member: orphan, Stamp: p.Seats[0].Stamp}
	for _, changes := range [][]DismissalChange{nil, {c, c}, {{Member: ordinary.Member.MemberID, Stamp: c.Stamp}}, {{Member: orphan, Stamp: "stale"}}} {
		if _, err = st.ApplyDismissal(ctx, "home", "", changes); err == nil {
			t.Fatal("invalid selection released seats")
		}
	}
	if _, err = st.ApplyDismissal(domain.WithAccess(ctx, a), "home", "", []DismissalChange{c}); err == nil {
		t.Fatal("member released seats")
	}
	if _, err = st.writer.ExecContext(ctx, "UPDATE members SET mcp_session_id='reconnected' WHERE member_id=?", orphan); err != nil {
		t.Fatal(err)
	}
	if _, err = st.ApplyDismissal(ctx, "home", "", []DismissalChange{c}); err == nil {
		t.Fatal("connected member released from stale preview")
	}
	if _, err = st.writer.ExecContext(ctx, "UPDATE members SET mcp_session_id='' WHERE member_id=?", orphan); err != nil {
		t.Fatal(err)
	}
	out, err := st.ApplyDismissal(ctx, "home", "", []DismissalChange{c})
	if err != nil || len(out.Detached) != 1 || out.Detached[0].MemberID != orphan {
		t.Fatalf("release = %#v, %v", out, err)
	}
	p, _, err = st.PreviewDismissal(ctx, "home", "")
	if err != nil || len(p.Seats) != 0 {
		t.Fatal("released former seat offered twice")
	}
	live, err := st.ResolveAccess(ctx, digest)
	if err != nil || live.Seats["delivery"] != a.Seats["delivery"] || live.Seats["general"] != "" {
		t.Fatal("changed a live grant")
	}
}

func TestDismissalMatchesDetachedSeatsByInvitationAndRechecksAllActiveSeats(t *testing.T) {
	ctx := context.Background()
	st, a, digest := dismissalFixture(t)
	old := a.Seats["general"]
	if _, err := st.writer.ExecContext(ctx, "DELETE FROM workspace_seats WHERE member_id=?", old); err != nil {
		t.Fatal(err)
	}
	preview, _, err := st.PreviewDismissal(ctx, "home", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	var active []DismissalChange
	var former DismissalChange
	for _, p := range preview.Seats {
		c := DismissalChange{Member: p.Member, Stamp: p.Stamp}
		if p.Former {
			former = c
		} else {
			active = append(active, c)
		}
	}
	if former.Member != old || len(active) == 0 {
		t.Fatal("incomplete invitation preview")
	}
	if _, err := st.ApplyDismissal(ctx, "home", a.ID, []DismissalChange{former}); err == nil {
		t.Fatal("former seat substituted for active seats")
	}
	// Another grant can have the same name. Its old seat must stay out of this invitation.
	if _, err := st.writer.ExecContext(ctx, "UPDATE members SET agent_id=? WHERE member_id=?", domain.NewID("access"), old); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyDismissal(ctx, "home", a.ID, append(active, former)); err == nil {
		t.Fatal("stale link released an unrelated seat")
	}
	if _, err := st.ResolveAccess(ctx, digest); err != nil {
		t.Fatal("stale link revoked the grant")
	}
	refreshed, _, err := st.PreviewDismissal(ctx, "home", a.ID)
	if err != nil || len(refreshed.Seats) != len(active) {
		t.Fatal("unrelated former seat offered")
	}
	if _, err := st.writer.ExecContext(ctx, "UPDATE members SET agent_id=? WHERE member_id=?", a.ID, old); err != nil {
		t.Fatal(err)
	}
	if _, err := st.writer.ExecContext(ctx, "INSERT INTO workspace_seats(access_id,room_slug,member_id) VALUES(?,'general',?)", a.ID, old); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyDismissal(ctx, "home", a.ID, active); err == nil {
		t.Fatal("unselected seat became active during confirmation")
	}
	if _, err := st.ApplyDismissal(ctx, "home", a.ID, append(active, former)); err == nil {
		t.Fatal("former seat stamp authorized a current grant")
	}
	if _, err := st.ResolveAccess(ctx, digest); err != nil {
		t.Fatal("grant changed despite failed revalidation")
	}
}

func TestDismissalAllChannelsCommitOrRollBackTogether(t *testing.T) {
	ctx := context.Background()
	st, a, digest := dismissalFixture(t)
	preview, _, err := st.PreviewDismissal(ctx, "home", a.ID)
	if err != nil || len(preview.Seats) < 2 {
		t.Fatalf("preview = %#v, %v", preview, err)
	}
	var changes []DismissalChange
	for _, p := range preview.Seats {
		changes = append(changes, DismissalChange{Member: p.Member, Stamp: p.Stamp})
	}
	if _, err = st.ApplyDismissal(ctx, "home", a.ID, changes[:1]); err == nil {
		t.Fatal("partial dismissal succeeded")
	}
	if _, err = st.writer.ExecContext(ctx, "CREATE TRIGGER late_failure BEFORE DELETE ON workspace_access BEGIN SELECT RAISE(ABORT,'fixture failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.ApplyDismissal(ctx, "home", a.ID, changes); err == nil || !strings.Contains(err.Error(), "fixture failure") {
		t.Fatalf("late failure = %v", err)
	}
	live, err := st.ResolveAccess(ctx, digest)
	if err != nil || len(live.Seats) != len(a.Seats) {
		t.Fatal("grant did not roll back")
	}
	for room, id := range a.Seats {
		if live.Seats[room] != id {
			t.Fatal("seat changed on rollback")
		}
		if _, err = st.GetMember(ctx, room, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = st.writer.ExecContext(ctx, "DROP TRIGGER late_failure"); err != nil {
		t.Fatal(err)
	}
	result, err := st.ApplyDismissal(ctx, "home", a.ID, changes)
	if err != nil || len(result.Detached) != len(changes) {
		t.Fatalf("all seats = %#v, %v", result, err)
	}
	if _, err = st.ResolveAccess(ctx, digest); err == nil {
		t.Fatal("dismissed invitation remained active")
	}
}
