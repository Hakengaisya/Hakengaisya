package hub_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestDismissalOfFormerDirectorAndLead(t *testing.T) {
	ctx := context.Background()
	h := newChannelHub(t)
	t.Cleanup(h.svc.CloseWakeWorkers)
	join := func(name, ref string) (context.Context, *domain.Access) {
		t.Helper()
		scoped, access := h.grant("", name, "lead", "general")
		if _, err := h.svc.JoinRoom(scoped, domain.JoinRoomInput{Room: "general", AgentName: name, ClientType: "codex", MCPSessionID: name, ConversationRef: ref}); err != nil {
			t.Fatal(err)
		}
		return scoped, access
	}
	const original = "11111111-1111-1111-1111-111111111111"
	prior, a := join("Former", original)
	_, b := join("Next", "22222222-2222-2222-2222-222222222222")
	old, next := a.Seats["general"], b.Seats["general"]
	owner := func(change string) domain.CompanyView {
		t.Helper()
		v, err := h.svc.CompanyAction(ctx, "general", "", "", true, json.RawMessage(change))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	owner(`{"op":"open","title":"Delivery","member":"` + old + `"}`)
	v := owner(`{"op":"department","title":"Production","capacity":1,"member":"` + old + `"}`)
	var board struct {
		Director    string
		Departments []struct {
			ID, Lead string
			Staff    []string
		}
	}
	if err := json.Unmarshal(v.Board, &board); err != nil || len(board.Departments) != 1 {
		t.Fatal("missing department", err)
	}
	team := board.Departments[0].ID
	owner(`{"op":"staff","department":"` + team + `","member":"` + next + `"}`)
	// Reproduce the offline positions retained by the previous grant-only path.
	if _, err := h.st.SaveAccess(ctx, a.ID, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	p, err := h.svc.PreviewDismissal(ctx, "home", "")
	if err != nil || len(p.Seats) != 1 || p.Seats[0].Member != old || len(p.Seats[0].Positions) != 2 {
		t.Fatalf("preview = %+v, %v", p, err)
	}
	selected := domain.DismissalSelection{Member: old, Stamp: p.Seats[0].Stamp, Successors: map[string]string{"director": next, team: next}}
	req := domain.DismissalRequest{Server: "home", Selected: []domain.DismissalSelection{selected}}
	if err := h.svc.Dismiss(prior, req); err == nil {
		t.Fatal("former member dismissed a seat")
	}
	if err := h.svc.Dismiss(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Dismiss(ctx, req); err == nil {
		t.Fatal("same selection applied twice")
	}
	if _, err := h.svc.JoinRoom(prior, domain.JoinRoomInput{Room: "general", AgentName: "Former", MCPSessionID: "Former"}); err == nil {
		t.Fatal("retired seat rejoined")
	}
	_, fresh := join("Former", original)
	if fresh.Seats["general"] == old {
		t.Fatal("new grant reused the retired seat")
	}
	after, err := h.st.Company(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after.Board, &board); err != nil || board.Director != next || board.Departments[0].Lead != next || len(board.Departments[0].Staff) != 0 {
		t.Fatalf("handoff = %+v, %v", board, err)
	}
}
