package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestDeleteChannelWithAlternateCaseRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "MixedCaseWorkspace")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	alternate := filepath.Join(filepath.Dir(root), "MIXEDCASEWORKSPACE")
	actual, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	alias, err := os.Stat(alternate)
	if err != nil || !os.SameFile(actual, alias) {
		t.Skip("test requires case-insensitive paths")
	}
	testAttachmentPath(t, alternate)
}

func TestDeleteChannelWithShortPathRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "WorkspaceWithLongDirectoryName")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	src, err := windows.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) >= len(buf) {
		t.Skip("no short path available on this host")
	}
	alias := windows.UTF16ToString(buf[:n])
	if strings.EqualFold(root, alias) {
		t.Skip("8.3 path creation is disabled on this volume")
	}
	testAttachmentPath(t, alias)
}

func testAttachmentPath(t *testing.T, alternate string) {
	t.Helper()
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(alternate, "room.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, err = st.CreateRoom(ctx, domain.CreateRoomInput{Slug: "case-check", Title: "Case check"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := st.SaveAttachment(ctx, "case-check", "sample.txt", "text/plain", strings.NewReader("owned"))
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(file.LocalPath), "unrelated.txt")
	if err = os.WriteFile(other, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = st.DeleteRoom(ctx, "case-check"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(file.LocalPath); !os.IsNotExist(err) {
		t.Fatalf("attachment remains: %v", err)
	}
	if data, err := os.ReadFile(other); err != nil || string(data) != "unchanged" {
		t.Fatal("unrelated file affected")
	}
}
