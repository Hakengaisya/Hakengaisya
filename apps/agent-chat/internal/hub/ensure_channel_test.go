package hub_test

import (
	"context"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestLeadEnsuresAKeyedChannelForColleagues(t *testing.T) {
	h := newChannelHub(t)
	leadCtx, lead := h.grant("", "Lead", "lead", "general", "delivery")
	_, coder := h.grant("", "Coder", "worker", "general")
	_, stranger := h.grant("", "Stranger", "worker", "review")
	spec := domain.EnsureChannelInput{
		Channel: domain.Channel{Category: "Projects", ChannelType: "work"},
		Key:     "project-x:progress", Title: "Project X progress",
		Members: []string{coder.Seats["general"]},
	}

	res, err := h.svc.EnsureChannel(leadCtx, spec)
	if err != nil || !res.Created || res.Seat == "" || res.Room.ChannelType != "work" {
		t.Fatalf("lead could not create the channel: %+v %v", res, err)
	}
	// The lead sees the channel as a member: no join code, its own read position.
	if res.Room.JoinCode != "" || res.Room.MyLastReadSeq == nil {
		t.Fatalf("lead got the owner's view of the channel: %+v", res.Room)
	}
	slug := res.Room.Slug
	for name, a := range map[string]*domain.Access{"lead": lead, "coder": coder} {
		fresh, err := h.svc.ResolveAccess(context.Background(), a.Digest)
		if err != nil || fresh.Seats[slug] == "" {
			t.Fatalf("%s has no seat in %s: %+v %v", name, slug, fresh, err)
		}
	}

	// The same key returns the same channel, whatever the title says now.
	spec.Title = "Renamed elsewhere"
	again, err := h.svc.EnsureChannel(leadCtx, spec)
	if err != nil || again.Created || again.Room.Slug != slug || again.Seat != res.Seat {
		t.Fatalf("the key did not reuse the channel: %+v %v", again, err)
	}

	// Members must come from channels the lead shares.
	spec.Members = []string{stranger.Seats["review"]}
	if _, err := h.svc.EnsureChannel(leadCtx, spec); err == nil {
		t.Fatal("a colleague from an unshared channel was seated")
	}

	// A seat the owner removed from a channel counts for nothing: neither as the lead's way
	// back into it nor as a colleague to name.
	if _, err := h.svc.RemoveMember(context.Background(), "general", coder.Seats["general"]); err != nil {
		t.Fatal(err)
	}
	spec.Key, spec.Members = "project-y:progress", []string{coder.Seats["general"]}
	if _, err := h.svc.EnsureChannel(leadCtx, spec); err == nil {
		t.Fatal("a colleague removed from the shared channel was seated")
	}
	if _, err := h.svc.RemoveMember(context.Background(), slug, res.Seat); err != nil {
		t.Fatal(err)
	}
	spec.Key, spec.Members = "project-x:progress", nil
	if _, err := h.svc.EnsureChannel(leadCtx, spec); err == nil {
		t.Fatal("a lead removed from the channel reused it by key")
	}
}

// A lead whose channels are all gone holds no shared channel to seat colleagues from.
func TestEnsureChannelWithoutSharedChannelsSeatsNobody(t *testing.T) {
	h := newChannelHub(t)
	leadCtx, lead := h.grant("", "Lead", "lead", "general", "delivery")
	_, coder := h.grant("", "Coder", "worker", "review")
	for _, room := range []string{"general", "delivery"} {
		if _, err := h.svc.UpdateRoom(context.Background(), room, domain.UpdateRoomInput{Channel: &domain.Channel{ChannelType: "management", MinRole: "owner"}}); err != nil {
			t.Fatal(err)
		}
	}
	if fresh, err := h.svc.ResolveAccess(context.Background(), lead.Digest); err != nil || len(fresh.Seats) != 0 {
		t.Fatalf("the lead still holds channels: %+v %v", fresh, err)
	}
	_, err := h.svc.EnsureChannel(leadCtx, domain.EnsureChannelInput{Key: "solo", Title: "Solo", Members: []string{coder.Seats["review"]}})
	if err == nil {
		t.Fatal("a lead without channels seated a colleague")
	}
}

func TestEnsureChannelRefusals(t *testing.T) {
	h := newChannelHub(t)
	leadCtx, _ := h.grant("", "Lead", "lead", "general")
	otherCtx, _ := h.grant("", "Other lead", "lead", "general")
	workerCtx, worker := h.grant("", "Coder", "worker", "general")
	key := domain.EnsureChannelInput{Key: "leads:planning", Title: "Planning", Channel: domain.Channel{ChannelType: "management"}}

	_, err := h.svc.EnsureChannel(workerCtx, domain.EnsureChannelInput{Key: "mine", Title: "Mine"})
	if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrPermissionDenied {
		t.Fatalf("a worker created a channel: %v", err)
	}
	if _, err := h.svc.EnsureChannel(leadCtx, domain.EnsureChannelInput{Key: "work-feed:x", Title: "Feed"}); err == nil {
		t.Fatal("a client claimed a Work feed key")
	}
	withWorker := key
	withWorker.Members = []string{worker.Seats["general"]}
	if _, err := h.svc.EnsureChannel(leadCtx, withWorker); err == nil {
		t.Fatal("a worker was seated in a management channel")
	}
	if _, err := h.svc.EnsureChannel(leadCtx, key); err != nil {
		t.Fatal(err)
	}
	// Another lead cannot enter the channel by guessing its key.
	if _, err := h.svc.EnsureChannel(otherCtx, key); err == nil {
		t.Fatal("an outsider joined a keyed channel by its key")
	}
	// The owner can, and seats the other lead.
	_, other := h.grant("", "Third lead", "lead", "general")
	owned, err := h.svc.EnsureChannel(context.Background(), domain.EnsureChannelInput{Key: key.Key, Title: "x", Members: []string{other.Seats["general"]}})
	if err != nil || owned.Created {
		t.Fatalf("the owner could not reuse the channel: %+v %v", owned, err)
	}
	fresh, err := h.svc.ResolveAccess(context.Background(), other.Digest)
	if err != nil || fresh.Seats[owned.Room.Slug] == "" {
		t.Fatalf("the owner's grant is missing: %+v %v", fresh, err)
	}
}
