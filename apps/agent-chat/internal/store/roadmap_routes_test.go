package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestRoadmapRouteScopeAndRecovery(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "checklists.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	other, err := st.SaveServer(ctx, "", "Another project")
	if err != nil {
		t.Fatal(err)
	}
	for _, room := range []struct{ slug, server string }{{"ideas", "home"}, {"client", "home"}, {"elsewhere", other.ID}} {
		_, err := st.CreateRoom(ctx, domain.CreateRoomInput{Channel: domain.Channel{ChannelType: "roadmap"}, Title: room.slug, Slug: room.slug, ServerID: room.server})
		if err != nil {
			t.Fatal(err)
		}
	}
	items, err := st.UpdateRoadmap(ctx, "ideas", "Owner", []domain.RoadmapChange{{Op: "add", Title: new("Confidential title"), Details: new("Private notebook")}})
	if err != nil {
		t.Fatal(err)
	}
	source := items[0]
	request := domain.RoadmapChange{
		Op: "route", TargetRoom: "client", ID: source.ID, ExpectedUpdatedAt: new(formatTime(source.UpdatedAt)),
		Title: new("Explain recovery"), Details: new("Retain the offset"), Acceptance: "Resume at the saved byte",
	}
	apply := func(ctx context.Context, changes ...domain.RoadmapChange) error {
		_, err := st.UpdateRoadmap(ctx, "ideas", "Owner", changes)
		return err
	}
	invalid := request
	invalid.TargetRoom = "elsewhere"
	if err = apply(ctx, request, invalid); err == nil {
		t.Fatal("accepted a cross-server route")
	}
	if rows, err := st.Roadmap(ctx, "client"); err != nil || len(rows) != 0 {
		t.Fatal("failed batch wrote a delivery", err)
	}
	preview, err := st.DeletionPreview(ctx, "ideas")
	if err != nil {
		t.Fatal(err)
	}
	grant := domain.Access{ServerID: "home", Name: "Planning lead", Role: "lead", Channels: []string{"ideas", "client"}}
	key, err := st.SaveAccess(ctx, "", grant, false)
	if err != nil {
		t.Fatal(err)
	}
	access, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	lead := domain.WithAccess(ctx, access)
	if err = apply(lead, request); err != nil {
		t.Fatal(err)
	}
	after, err := st.DeletionPreview(ctx, "ideas")
	if err != nil || after.Fingerprint == preview.Fingerprint {
		t.Fatal("a new link did not invalidate the old preview", err)
	}
	md, err := st.ExportRoomMarkdown(lead, "client")
	if err != nil || !strings.Contains(md, source.ID) || !strings.Contains(md, request.Acceptance) || strings.Contains(md, "Private notebook") {
		t.Fatal("missing link or copied source notes", md, err)
	}
	grant.Channels = []string{"client"}
	if _, err = st.SaveAccess(ctx, access.ID, grant, false); err != nil {
		t.Fatal(err)
	}
	md, err = st.ExportRoomMarkdown(lead, "client")
	if err != nil || strings.Contains(md, source.ID) || strings.Contains(md, "Confidential") || !strings.Contains(md, request.Acceptance) {
		t.Fatal("bad delivery-only export", md, err)
	}
	if err = apply(lead, request); err == nil {
		t.Fatal("replayed a route after revocation")
	}
	if _, _, err = st.UpdateRoom(ctx, "client", domain.UpdateRoomInput{Archived: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err = apply(ctx, request); err == nil {
		t.Fatal("wrote to archived destination")
	}
}
