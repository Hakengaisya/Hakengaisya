package hub_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// D50: the roles an access group sets decide Work actions and the inbox, through the Hub's policy.
func TestWorkRolesReachThePolicy(t *testing.T) {
	h := newChannelHub(t)
	owner := context.Background()
	_, narrowed := h.grant("", "Narrowed", "lead", "delivery")
	_, planner := h.grant("", "Planner", "worker", "delivery")
	_, coder := h.grant("", "Coder", "worker", "delivery")
	group := func(name string, work []string, member *domain.Access) domain.AccessGroup {
		t.Helper()
		g, err := h.svc.SaveGroup(owner, "", domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: name}, Work: &work, AccessIDs: []string{member.ID}}, false)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	group("Hands", []string{"execute", "review"}, narrowed)
	group("Planning", []string{"plan", "dispatch", "execute"}, planner)
	reviewers := group("Reviewers", []string{"review"}, coder)

	ctxs, seat := map[string]context.Context{}, map[string]string{}
	for name, a := range map[string]*domain.Access{"Narrowed": narrowed, "Planner": planner, "Coder": coder} {
		fresh, err := h.svc.ResolveAccess(owner, a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		ctxs[name], seat[name] = domain.WithAccess(owner, fresh), a.Seats["delivery"]
		if _, err := h.svc.JoinRoom(ctxs[name], domain.JoinRoomInput{Room: "delivery", AgentName: name, MCPSessionID: "s-" + name}); err != nil {
			t.Fatal(err)
		}
	}
	act := func(name string, change map[string]any) error {
		body, _ := json.Marshal(change)
		_, err := h.svc.CompanyAction(ctxs[name], "delivery", seat[name], "s-"+name, false, body)
		return err
	}

	// A Lead whose group took planning away cannot open the project; a worker granted it can.
	if err := act("Narrowed", map[string]any{"op": "open", "title": "Product"}); err == nil || !strings.Contains(err.Error(), "allow planning work") {
		t.Fatalf("narrowed Lead opened the project: %v", err)
	}
	for _, change := range []map[string]any{
		{"op": "open", "title": "Product"},
		{"op": "department", "title": "Build", "member": seat["Planner"], "capacity": 1},
		{"op": "staff", "department": "D2", "member": seat["Coder"]},
		{"op": "create", "department": "D2", "title": "Export", "acceptance": "Totals match", "writes": []string{"src/export"}},
	} {
		if err := act("Planner", change); err != nil {
			t.Fatalf("%v: %v", change["op"], err)
		}
	}

	// The inbox follows the employee's roles: a reviewer-only member is offered no claim.
	claims := func() int {
		t.Helper()
		raw, err := h.svc.CompanyInbox(ctxs["Coder"], "delivery", seat["Coder"], "s-Coder")
		if err != nil {
			t.Fatal(err)
		}
		var inbox struct {
			Items []struct {
				Action string `json:"action"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &inbox); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, item := range inbox.Items {
			if item.Action == "claim" {
				n++
			}
		}
		return n
	}
	if n := claims(); n != 0 {
		t.Fatalf("reviewer-only member offered %d claims", n)
	}
	reviewers.Work = &[]string{"review", "execute"}
	if _, err := h.svc.SaveGroup(owner, reviewers.ID, reviewers, false); err != nil {
		t.Fatal(err)
	}
	if n := claims(); n != 1 {
		t.Fatalf("member granted execute offered %d claims, want 1", n)
	}
}
