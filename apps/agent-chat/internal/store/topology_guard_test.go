package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestTopologyHoldAtCommitRollsBackTheEntireAction(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "held.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	owner, err := st.EnsureHumanMember(ctx, "general", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.GetRoom(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	view, err := st.Company(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	commit := &domain.CompanyCommit{RequireActiveChannel: true, Revision: view.Revision + 1, ID: "T1",
		Action:    json.RawMessage(`{"op":"assign","id":"T1","worker":"writer"}`),
		Board:     json.RawMessage(`{"revision":1,"jobs":[{"id":"T1","state":"assigned","worker":"writer"}]}`),
		LeadSeats: view.LeadSeats, InvitedSeats: view.InvitedSeats, WorkRoles: view.WorkRoles}
	for _, paused := range []bool{true, false} {
		if _, err = st.writer.ExecContext(ctx, "UPDATE rooms SET paused=?,max_auto_turns=1,auto_turns_used=? WHERE slug='general'", paused, !paused); err != nil {
			t.Fatal(err)
		}
		_, _, _, err = st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: owner.MemberID, Content: "Assignment", Company: commit,
			Control: &domain.PostControlOptions{SkipAutoTurnCount: true, SuppressWakeWhenPaused: true}})
		if err == nil || !strings.Contains(err.Error(), "channel is on hold") {
			t.Fatalf("paused=%t: %v", paused, err)
		}
		now, err := st.GetRoom(ctx, "general")
		if err != nil || now.LatestSeq != before.LatestSeq {
			t.Fatalf("unexpected room change: %v", err)
		}
		var writes int
		err = st.reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM company_rooms)+(SELECT count(*) FROM company_events)+(SELECT count(*) FROM messages WHERE content='Assignment')`).Scan(&writes)
		if err != nil || writes != 0 {
			t.Fatalf("unexpected writes: %d %v", writes, err)
		}
	}
}
