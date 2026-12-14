package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestAnnouncementPublishingAndThreadPermissions(t *testing.T) {
	const owner = "owner-fixture"
	ts, _ := newTestServer(t, owner)
	call := func(token, method, path, body string, want int) string {
		t.Helper()
		r, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, resp.StatusCode, want, data)
		}
		return string(data)
	}
	base := "/api/v1/rooms/notice"
	msgs := base + "/messages"
	comments := base + "/comments"
	call(owner, "POST", "/api/v1/rooms", `{"slug":"notice","title":"Notices","channel_type":"announcement"}`, 201)
	invite := func(role string) string {
		var info struct{ Token string }
		err := json.Unmarshal([]byte(call(owner, "POST", "/api/v1/access", fmt.Sprintf(`{"name":%q,"role":%q,"server_id":"home","channels":["notice","general"]}`, role, role), 200)), &info)
		if err != nil || info.Token == "" {
			t.Fatal("no invitation")
		}
		return info.Token
	}
	lead, worker := invite("lead"), invite("worker")
	publish := `{"kind":"announcement","content":"@all Release window"}`
	comment := `{"content":"@all Comment","reply_to_seq":1}`
	call(worker, "POST", msgs, publish, 403)
	call(worker, "POST", comments, publish, 403)
	call(lead, "POST", msgs, `{"content":"ordinary chat"}`, 400)
	call(owner, "POST", msgs, `{"as_human":true,"author_name":"Owner","content":"ordinary chat"}`, 400)
	call(lead, "POST", base+"/questions", `{"kind":"open","title":"Not allowed","questions":[{"prompt":"When?"}]}`, 400)
	call(lead, "POST", base+"/comments", comment, 403)
	call(lead, "PATCH", base, `{"comments_enabled":true}`, 403)
	call(lead, "POST", msgs, publish, 200)
	call(worker, "POST", comments, comment, 403)
	call(owner, "PATCH", base, `{"comments_enabled":true}`, 200)
	call(worker, "POST", comments, `{"content":"No parent"}`, 400)
	call(worker, "POST", comments, `{"content":"Missing","reply_to_seq":99}`, 400)
	call(worker, "POST", comments, comment, 200)
	call(worker, "POST", comments, `{"content":"No nested replies","reply_to_seq":2}`, 400)
	call(worker, "POST", "/api/v1/rooms/general/comments", comment, 400)
	call(owner, "PATCH", "/api/v1/rooms/general", `{"comments_enabled":true}`, 400)
	var dir domain.Directory
	if err := json.Unmarshal([]byte(call(worker, "GET", "/api/v1/directory", "", 200)), &dir); err != nil || dir.Self == nil {
		t.Fatal("invitation missing")
	}
	member := dir.Self.Seats["notice"]
	mcp := fmt.Sprintf(`{"jsonrpc":"2.0","id":42,"method":"tools/call","params":{"name":"post_message","arguments":{"member_id":%q,"room":"notice","kind":"comment","content":"API reply","reply_to_seq":1}}}`, member)
	if strings.Contains(call(worker, "POST", "/mcp", mcp, 200), `"isError":true`) {
		t.Fatal("permitted MCP comment failed")
	}
	call(owner, "PATCH", base, `{"comments_enabled":false}`, 200)
	call(worker, "POST", comments, comment, 403)
	if !strings.Contains(call(worker, "POST", "/mcp", mcp, 200), `"isError":true`) {
		t.Fatal("closed comments accepted through MCP")
	}
	var page domain.ReadMessagesResult
	if err := json.Unmarshal([]byte(call(worker, "GET", msgs+"?after_seq=0", "", 200)), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 3 || page.Messages[0].Announcement != "announcement" || page.Messages[1].Announcement != "comment" || page.Messages[2].Announcement != "comment" {
		t.Fatalf("incorrect stored entries: %+v", page.Messages)
	}
	for _, m := range page.Messages {
		if domain.MessageWakesMember(m, domain.Member{MemberID: "observer"}) {
			t.Fatal("automatic wake on notice or comment")
		}
	}
	call(owner, "PATCH", base, `{"comments_enabled":true}`, 200)
	call(owner, "POST", msgs+"/1/recall", `{"as_human":true,"author_name":"Owner"}`, 200)
	call(worker, "POST", comments, comment, 400)
}
