package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestOwnerPreviewAndDeleteOneChannel(t *testing.T) {
	const owner = "fixture-owner"
	ts, svc := newTestServer(t, owner)
	ctx := context.Background()
	room, err := svc.CreateRoom(ctx, domain.CreateRoomInput{Slug: "disposable", Title: "Disposable"})
	if err != nil {
		t.Fatal(err)
	}
	lead, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Role: "lead", Name: "Engineer", Channels: []string{room.Slug}}, false)
	if err != nil {
		t.Fatal(err)
	}
	call := func(token, method, slug, expected string, want int) domain.DeletionPreview {
		t.Helper()
		url := ts.URL + "/api/v1/rooms/" + slug
		if method == "GET" {
			url += "/deletion"
		}
		req, err := http.NewRequest(method, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Origin", ts.URL)
		req.Header.Set("X-Hakengaisya-Owner", "board")
		if expected != "" {
			req.Header.Set("If-Match", expected)
		}
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d %s", method, slug, res.StatusCode, want, data)
		}
		var p domain.DeletionPreview
		if method == "GET" && want == 200 {
			if err = json.Unmarshal(data, &p); err != nil || len(p.Fingerprint) != 64 {
				t.Fatal("missing preview")
			}
		}
		return p
	}
	old := call(owner, "GET", room.Slug, "", 200)
	call(lead, "GET", room.Slug, "", 403)
	call(lead, "DELETE", room.Slug, old.Fingerprint, 403)
	call(owner, "DELETE", room.Slug, "", 403)
	main := call(owner, "GET", "general", "", 200)
	call(owner, "DELETE", "general", main.Fingerprint, 400)
	if main.Blocked == "" {
		t.Fatal("default channel not protected")
	}
	name := "Other team"
	server, err := svc.ConfigureServer(ctx, "", domain.ServerSettings{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	other := call(owner, "GET", server.ID+"-general", "", 200)
	if other.Blocked == "" {
		t.Fatal("other server default not protected")
	}
	call(owner, "DELETE", other.Slug, other.Fingerprint, 400)
	file, err := svc.UploadAttachment(ctx, room.Slug, "note.txt", "text/plain", strings.NewReader("disposable"))
	if err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(filepath.Dir(file.LocalPath), "unrelated.txt")
	if err = os.WriteFile(unrelated, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	call(owner, "DELETE", room.Slug, old.Fingerprint, 409)
	current := call(owner, "GET", room.Slug, "", 200)
	if current.Attachments != 1 || current.Messages != 0 {
		t.Fatal("wrong preview")
	}
	_, err = svc.PostHumanMessage(ctx, room.Slug, "Owner", "New message", domain.KindChat, nil, nil, "", domain.ReviewNone, nil)
	if err != nil {
		t.Fatal(err)
	}
	call(owner, "DELETE", room.Slug, current.Fingerprint, 409)
	final := call(owner, "GET", room.Slug, "", 200)
	if final.Messages != 1 {
		t.Fatal("missing new message")
	}
	call(owner, "DELETE", room.Slug, final.Fingerprint, 204)
	if _, err = svc.GetRoom(ctx, room.Slug); err == nil {
		t.Fatal("deleted channel found")
	}
	if _, err = os.Stat(file.LocalPath); !os.IsNotExist(err) {
		t.Fatal("registered attachment remains")
	}
	if content, err := os.ReadFile(unrelated); err != nil || string(content) != "keep" {
		t.Fatal("unrelated file changed")
	}
	if _, err = svc.CreateRoom(ctx, domain.CreateRoomInput{Slug: room.Slug, Title: room.Title}); err != nil {
		t.Fatal(err)
	}
	call(owner, "DELETE", room.Slug, old.Fingerprint, 409)
}
