package hub_test

import (
	"context"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/client"
	"github.com/agent-chat/agent-chat/internal/domain"
)

// invite creates an unnamed invitation and returns its key and scope.
func (h *channelHub) invite(server string, channels ...string) (string, *domain.Access) {
	h.t.Helper()
	ctx := context.Background()
	key, err := h.svc.SaveAccess(ctx, "", domain.Access{ServerID: server, Role: "lead", Channels: channels}, false)
	if err != nil {
		h.t.Fatal(err)
	}
	return key, h.scope(key)
}

func (h *channelHub) scope(key string) *domain.Access {
	h.t.Helper()
	a, err := h.svc.ResolveAccess(context.Background(), domain.KeyHash(key))
	if err != nil {
		h.t.Fatal(err)
	}
	return a
}

func TestRefusedFirstJoinLeavesTheInvitationUnnamed(t *testing.T) {
	h := newChannelHub(t)
	ctx := context.Background()
	other, err := h.st.SaveServer(ctx, "", "Elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := other.ID + "-general"
	homeKey, home := h.invite("home", "general", "delivery")
	otherKey, away := h.invite(other.ID, elsewhere)

	// One CLI name holds an invitation on each server; its default conversation differs per
	// invitation, while a key that is not an invitation keeps the bare form.
	homeRef := client.New("", homeKey).CLIConversationRef("Gemini QA")
	awayRef := client.New("", otherKey).CLIConversationRef("Gemini QA")
	bare := client.New("", "hko_owner").CLIConversationRef("Gemini QA")
	if homeRef == awayRef || !strings.HasPrefix(homeRef, bare+":") || !strings.HasPrefix(awayRef, bare+":") ||
		client.New("", homeKey).CLIConversationRef("Gemini QA") != homeRef || client.New("", "").CLIConversationRef("Gemini QA") != bare {
		t.Fatalf("default CLI conversations: home=%q away=%q bare=%q", homeRef, awayRef, bare)
	}

	joined, err := h.svc.JoinRoom(domain.WithAccess(ctx, home), domain.JoinRoomInput{Room: "general", AgentName: "Gemini-QA", ClientType: "cli", ConversationRef: homeRef})
	if err != nil {
		t.Fatal(err)
	}
	if joined.Member.DisplayName != "Gemini-QA" || joined.Member.ConversationRef != homeRef || h.member("delivery", home.Seats["delivery"]).DisplayName != "Gemini-QA" {
		t.Fatalf("first join did not name and bind every seat: %+v", joined.Member)
	}

	sub, events := h.svc.Broker().SubscribeEvents()
	defer h.svc.Broker().UnsubscribeEvents(sub)
	seat := away.Seats[elsewhere]
	pending := h.member(elsewhere, seat)
	// The other invitation reports the conversation the first one holds.
	_, err = h.svc.JoinRoom(domain.WithAccess(ctx, away), domain.JoinRoomInput{Room: elsewhere, AgentName: "Gemini-QA", ClientType: "cli", ConversationRef: homeRef})
	if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrInvalidArgument {
		t.Fatalf("a taken conversation was accepted: %v", err)
	}
	if after := h.member(elsewhere, seat); h.scope(otherKey).Name != "" || after.DisplayName != pending.DisplayName || after.Status != pending.Status || after.ClientType != "invited" {
		t.Fatalf("a refused join changed the invitation: name=%q seat=%+v", h.scope(otherKey).Name, after)
	}
	select {
	case ev := <-events:
		t.Fatalf("a refused join announced %s", ev.Type)
	default:
	}

	// A stale scope still sees the invitation unnamed and joins with its own conversation.
	joined, err = h.svc.JoinRoom(domain.WithAccess(ctx, away), domain.JoinRoomInput{Room: elsewhere, AgentName: "Gemini-QA", ClientType: "cli", ConversationRef: awayRef})
	if err != nil {
		t.Fatalf("same name on another server: %v", err)
	}
	if joined.Member.DisplayName != "Gemini-QA" || joined.Member.ConversationRef != awayRef || h.scope(otherKey).Name != "Gemini-QA" {
		t.Fatalf("second server join: %+v name=%q", joined.Member, h.scope(otherKey).Name)
	}
	renamed := false
	for len(events) > 0 {
		if ev := <-events; ev.Type == "member.updated" && ev.RoomSlug == elsewhere {
			renamed = true
		}
	}
	if !renamed {
		t.Fatal("the committed name claim was not announced")
	}

	// Two sessions race for an unnamed invitation: the first name stands for both.
	lateKey, late := h.invite("home", "general")
	if _, err = h.svc.JoinRoom(domain.WithAccess(ctx, late), domain.JoinRoomInput{Room: "general", AgentName: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	joined, err = h.svc.JoinRoom(domain.WithAccess(ctx, late), domain.JoinRoomInput{Room: "general", AgentName: "Beta"})
	if err != nil || joined.Member.DisplayName != "Alpha" || h.scope(lateKey).Name != "Alpha" {
		t.Fatalf("a later session replaced the claimed name: %+v name=%q %v", joined.Member, h.scope(lateKey).Name, err)
	}
}
