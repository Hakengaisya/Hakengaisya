package hub

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

// A timed-out channel's cursor moves past messages that do not wake the seat, but never past
// one that would, such as a mention that arrived as the wait timed out.
func TestTimedOutChannelCursorKeepsUnreturnedMessages(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, filepath.Join(t.TempDir(), "company.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := NewService(st)
	grant := func(name string) (context.Context, *domain.Access) {
		key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "worker", Channels: []string{"general"}, Name: name}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		return domain.WithAccess(ctx, a), a
	}
	leadCtx, lead := grant("Lead")
	_, coder := grant("Coder")
	if _, err := svc.JoinRoom(leadCtx, domain.JoinRoomInput{Room: "general", AgentName: "Lead"}); err != nil {
		t.Fatal(err)
	}
	post := func(content string) int64 {
		res, err := svc.PostMessage(leadCtx, domain.PostMessageInput{Room: "general", MemberID: lead.Seats["general"], Content: content})
		if err != nil || res.Message == nil {
			t.Fatalf("post: %+v %v", res, err)
		}
		return res.Message.Seq
	}
	post("status one")
	last := post("status two")
	seat := coder.Seats["general"]

	if got := svc.scannedTo(ctx, "general", seat, 0, true); got != last {
		t.Fatalf("cursor did not move past chatter: got %d, want %d", got, last)
	}
	post("@Coder please review")
	if got := svc.scannedTo(ctx, "general", seat, last, true); got != last {
		t.Fatalf("cursor moved past an unreturned mention: got %d, want %d", got, last)
	}
	if got := svc.scannedTo(ctx, "general", seat, last, false); got != last {
		t.Fatalf("cursor moved past an unreturned message: got %d, want %d", got, last)
	}
}
