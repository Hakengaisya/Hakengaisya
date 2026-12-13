package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/coder/websocket"
)

func TestWorkspaceInvitationEnforcedAcrossTransports(t *testing.T) {
	const owner = "local-owner"
	ts, svc := newTestServer(t, owner)
	call := func(key, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: wanted %d, got %d, %s (%v)", method, path, want, resp.StatusCode, b, err)
		}
		return string(b)
	}
	var server domain.Server
	data := call(owner, "POST", "/api/v1/servers", `{"name":"Product"}`, 200)
	if err := json.Unmarshal([]byte(data), &server); err != nil {
		t.Fatal(err)
	}
	if server.ID == "" {
		t.Fatal("missing server")
	}
	const access = "/api/v1/access"
	const rooms = "/api/v1/rooms"
	const directory = "/api/v1/directory"
	const guest = `{"server_id":"home","name":"Builder","role":"worker","channels":["general","news"]}`
	call(owner, "POST", rooms, `{"slug":"news","title":"Announcements","channel_type":"announcement"}`, 201)
	call(owner, "POST", rooms, `{"slug":"managers","title":"Private reports","channel_type":"management"}`, 201)
	call(owner, "POST", rooms, `{"slug":"wrong","title":"Insecure","channel_type":"management","min_role":"worker"}`, 400)
	for _, bad := range []string{strings.Replace(guest, "worker", "owner", 1), strings.Replace(guest, "news", "managers", 1), strings.Replace(guest, "news", server.ID+"-review", 1)} {
		call(owner, "POST", access, bad, 400)
	}
	if strings.Contains(call(owner, "GET", directory, "", 200), "Builder") {
		t.Fatal("partial invitation committed")
	}
	var issued struct{ Token string }
	if err := json.Unmarshal([]byte(call(owner, "POST", access, guest, 200)), &issued); err != nil {
		t.Fatal(err)
	}
	worker := issued.Token
	if !strings.HasPrefix(worker, "hkw_") {
		t.Fatal("missing member key")
	}
	data = call(worker, "GET", directory, "", 200)
	var d domain.Directory
	if err := json.Unmarshal([]byte(data), &d); err != nil || d.Self == nil || len(d.People) != 0 || len(d.Servers) != 1 || len(d.Self.Channels) != 2 || !d.Self.Writable["general"] || d.Self.Writable["news"] {
		t.Fatalf("invalid directory: %s", data)
	}
	if strings.Contains(call(owner, "GET", directory, "", 200), worker) {
		t.Fatal("key disclosed again")
	}
	id := d.Self.Seats["general"]
	call("", "GET", rooms, "", 401)
	call("unknown", "GET", rooms, "", 401)
	call(worker, "GET", rooms+"/managers/messages", "", 403)
	call(worker, "GET", rooms+"/general/wait?member_id=other", "", 403)
	call(worker, "GET", rooms+"/"+server.ID+"-review/company", "", 403)
	call(worker, "GET", "/api/v1/messages/search?q=Private", "", 403)
	call(worker, "GET", rooms+"/general/messages?member_id=other&mark_read=1", "", 403)
	call(worker, "POST", rooms+"/news/messages", `{"as_human":true,"content":"forbidden"}`, 403)
	call(worker, "POST", rooms+"/general/messages", `{"member_id":"other","content":"forbidden"}`, 403)
	call(worker, "POST", rooms+"/general/company", `{"op":"open"}`, 403)
	call(worker, "POST", rooms+"/general/invite", `{"spawn":true}`, 403)
	call(worker, "POST", access, guest, 403)
	call(worker, "PATCH", rooms+"/general", `{"paused":true}`, 403)
	call(worker, "POST", "/api/v1/join", `{"room":"managers","agent_name":"Someone","force":true}`, 400)
	call(worker, "POST", "/api/v1/join", `{"room":"general","join_code":"000000"}`, 400)
	secret, err := svc.UploadAttachment(context.Background(), "managers", "note.txt", "text/plain", strings.NewReader("confidential"))
	if err != nil {
		t.Fatal(err)
	}
	call(worker, "GET", "/api/v1/attachments/"+secret.ID, "", 403)
	data = call(worker, "POST", rooms+"/general/messages", `{"as_human":true,"author_name":"Owner","content":"hello"}`, 200)
	var post domain.PostMessageResult
	if err := json.Unmarshal([]byte(data), &post); err != nil || post.Message == nil || post.Message.MemberID != id || post.Message.AuthorIsHuman || post.Message.AuthorName != "Builder" {
		t.Fatalf("unexpected identity %s", data)
	}
	call(owner, "POST", rooms+"/general/messages", `{"author_name":"Owner","as_human":true,"content":"new handoff"}`, 200)
	call(owner, "PATCH", rooms+"/general", `{"human_last_read_seq":2}`, 200)
	var unread struct{ Room domain.Room }
	if err := json.Unmarshal([]byte(call(worker, "GET", rooms+"/general", "", 200)), &unread); err != nil || unread.Room.UnreadCount != 1 {
		t.Fatal("worker cursor must be independent of owner", err, unread)
	}
	call(owner, "POST", rooms, `{"slug":"future","title":"Future project"}`, 201)
	for _, reply := range []string{
		call(worker, "GET", rooms+"?include_archived=1", "", 200),
		call(worker, "POST", "/mcp", `{"id":1,"method":"tools/call","params":{"name":"list_rooms","arguments":{}}}`, 200),
		call(worker, "POST", "/mcp", `{"id":2,"method":"resources/list"}`, 200),
	} {
		if !strings.Contains(reply, "general") || !strings.Contains(reply, "news") || strings.Contains(reply, server.ID) || strings.Contains(reply, "managers") || strings.Contains(reply, "future") {
			t.Fatalf("directory leak %s", reply)
		}
	}
	for _, args := range []string{
		`{"name":"read_messages","arguments":{"room":"managers"}}`,
		`{"name":"post_message","arguments":{"room":"news","content":"deny"}}`,
		`{"name":"search_messages","arguments":{"query":"secret"}}`,
		`{"name":"update_room","arguments":{"room":"general","paused":true}}`,
		`{"name":"join_room","arguments":{"room":"general","agent_name":"Other","member_id":"other"}}`,
	} {
		result := call(worker, "POST", "/mcp", `{"id":3,"method":"tools/call","params":`+args+"}", 200)
		if !strings.Contains(result, `"isError":true`) {
			t.Fatal("MCP permitted a disallowed action", result)
		}
	}
	data = call(worker, "POST", "/mcp", `{"id":4,"method":"tools/call","params":{"name":"join_room","arguments":{"room":"general","agent_name":"Other","role":"owner"}}}`, 200)
	if !strings.Contains(data, id) || strings.Contains(data, "Other") || strings.Contains(data, "managers") {
		t.Fatal("unexpected join result", data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws?token="+worker, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	next := func() domain.WSEvent {
		t.Helper()
		_, b, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var e domain.WSEvent
		if err = json.Unmarshal(b, &e); err != nil || strings.Contains(string(b), "managers") || strings.Contains(string(b), "private report") {
			t.Fatal("unexpected WS event", string(b))
		}
		return e
	}
	if next().Type != "snapshot" {
		t.Fatal("missing snapshot")
	}
	call(owner, "POST", rooms+"/managers/messages", `{"as_human":true,"author_name":"Owner","content":"private report"}`, 200)
	call(owner, "POST", rooms+"/general/messages", `{"as_human":true,"author_name":"Owner","content":"visible"}`, 200)
	for ev := next(); ev.Type != "message.created"; ev = next() {
	}
	endpoint := access + "/" + d.Self.ID
	call(owner, "PATCH", endpoint, strings.Replace(guest, `"general","news"`, `"news"`, 1), 200)
	for ev := next(); ev.Type != "workspace.changed"; ev = next() {
	}
	call(worker, "GET", rooms+"/general/messages", "", 403)
	call(owner, "PATCH", endpoint, `{"server_id":"home","name":"Lead","role":"lead","channels":["managers","news"]}`, 200)
	call(worker, "POST", rooms+"/news/messages", `{"content":"release update"}`, 200)
	call(worker, "GET", rooms+"/managers/messages", "", 200)
	call(owner, "PATCH", rooms+"/managers", `{"channel":{"category":"Strategy","channel_type":"management","min_role":"owner"}}`, 200)
	call(owner, "PATCH", rooms+"/managers", `{"channel":{"category":"Strategy","channel_type":"management","min_role":"lead"}}`, 200)
	call(worker, "GET", rooms+"/managers/messages", "", 403)
	call(owner, "DELETE", endpoint, "", 200)
	call(worker, "GET", rooms, "", 401)
}
