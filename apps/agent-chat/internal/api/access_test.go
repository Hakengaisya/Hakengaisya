package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/coder/websocket"
)

// An owner may invite without naming the member. The invited client names itself on its first
// join, may later change its own name and position, and never renames anyone else.
func TestUnnamedInvitationClaimAndSelfRename(t *testing.T) {
	const owner = "local-owner"
	ts, _ := newTestServer(t, owner)
	call := func(key, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: wanted %d, got %d, %s", method, path, want, resp.StatusCode, b)
		}
		return string(b)
	}
	mcp := func(key, tool, args string) string {
		t.Helper()
		return call(key, "POST", "/mcp", `{"id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`, 200)
	}
	call(owner, "POST", "/api/v1/rooms", `{"slug":"build","title":"Build"}`, 201)
	issue := func(body string) (string, domain.Access) {
		t.Helper()
		var issued struct{ Token string }
		if err := json.Unmarshal([]byte(call(owner, "POST", "/api/v1/access", body, 200)), &issued); err != nil {
			t.Fatal(err)
		}
		var d domain.Directory
		if err := json.Unmarshal([]byte(call(issued.Token, "GET", "/api/v1/directory", "", 200)), &d); err != nil || d.Self == nil {
			t.Fatal("missing directory", err)
		}
		return issued.Token, *d.Self
	}
	worker, self := issue(`{"server_id":"home","name":"  ","role":"worker","channels":["general","build"]}`)
	other, otherSelf := issue(`{"server_id":"home","name":"Reviewer","role":"worker","channels":["general"]}`)
	if self.Name != "" {
		t.Fatalf("blank invitation name stored as %q", self.Name)
	}
	members := call(owner, "GET", "/api/v1/rooms/general/members", "", 200)
	if !strings.Contains(members, `"New worker `) {
		t.Fatalf("unclaimed seat has no placeholder name: %s", members)
	}

	if res := mcp(worker, "join_room", `{"room":"general"}`); !strings.Contains(res, `"isError":true`) {
		t.Fatalf("unclaimed invitation joined without a name: %s", res)
	}
	if res := mcp(worker, "join_room", `{"room":"general","agent_name":"Scout"}`); !strings.Contains(res, `\"display_name\": \"Scout\"`) {
		t.Fatalf("first join did not claim the name: %s", res)
	}
	// The claim names every seat of the invitation and cannot be repeated by a later join.
	mcp(worker, "join_room", `{"room":"build","agent_name":"Impostor"}`)
	for _, slug := range []string{"general", "build"} {
		got := call(owner, "GET", "/api/v1/rooms/"+slug+"/members", "", 200)
		if !strings.Contains(got, `"display_name":"Scout"`) || strings.Contains(got, "Impostor") {
			t.Fatalf("seat in %s not named Scout: %s", slug, got)
		}
	}

	seat := self.Seats["general"]
	call(worker, "PATCH", "/api/v1/rooms/general/members/"+seat, `{"display_name":"Scout Prime","role":"QA reviewer"}`, 200)
	call(worker, "PATCH", "/api/v1/rooms/general/members/"+seat, `{"muted":true}`, 400)
	call(worker, "PATCH", "/api/v1/rooms/general/members/"+otherSelf.Seats["general"], `{"display_name":"Hijacked"}`, 403)
	if res := mcp(other, "update_member", `{"room":"general","member_id":"`+otherSelf.Seats["general"]+`","target_member_id":"`+seat+`","display_name":"Hijacked"}`); !strings.Contains(res, `"isError":true`) {
		t.Fatalf("MCP renamed another member: %s", res)
	}
	// Raising the permission level keeps the member's chosen name and position.
	call(owner, "PATCH", "/api/v1/access/"+self.ID, `{"server_id":"home","name":"","role":"lead","channels":["general","build"]}`, 200)
	got := call(owner, "GET", "/api/v1/rooms/build/members", "", 200)
	if !strings.Contains(got, `"display_name":"Scout Prime"`) || !strings.Contains(got, `"role":"QA reviewer"`) || strings.Contains(got, "Hijacked") {
		t.Fatalf("self rename lost after owner edit: %s", got)
	}

	// Owner and member read cursors are reported separately.
	call(owner, "POST", "/api/v1/rooms/general/messages", `{"as_human":true,"author_name":"Owner","content":"one"}`, 200)
	call(owner, "POST", "/api/v1/rooms/general/messages", `{"as_human":true,"author_name":"Owner","content":"two"}`, 200)
	var view struct{ Room domain.Room }
	if err := json.Unmarshal([]byte(call(worker, "GET", "/api/v1/rooms/general", "", 200)), &view); err != nil {
		t.Fatal(err)
	}
	if view.Room.MyLastReadSeq == nil || view.Room.HumanLastReadSeq != view.Room.LatestSeq ||
		view.Room.UnreadCount != view.Room.LatestSeq-*view.Room.MyLastReadSeq || view.Room.UnreadCount == 0 {
		t.Fatalf("cursors not separated: %+v", view.Room)
	}
	var ownerView struct{ Room domain.Room }
	if err := json.Unmarshal([]byte(call(owner, "GET", "/api/v1/rooms/general", "", 200)), &ownerView); err != nil || ownerView.Room.MyLastReadSeq != nil {
		t.Fatalf("owner view carries a member cursor: %+v %v", ownerView.Room, err)
	}
}

// An invited key edits and recalls only its own messages, over REST and MCP; it cannot act as
// the owner, whose recall works as a moderator.
func TestInvitedKeyEditsAndRecallsOnlyItsOwnMessages(t *testing.T) {
	const owner = "local-owner"
	ts, _ := newTestServer(t, owner)
	call := func(key, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: wanted %d, got %d, %s", method, path, want, resp.StatusCode, b)
		}
		return string(b)
	}
	seqOf := func(body string) string {
		t.Helper()
		var res struct{ Message struct{ Seq int64 } }
		if err := json.Unmarshal([]byte(body), &res); err != nil || res.Message.Seq == 0 {
			t.Fatalf("no message in %s", body)
		}
		return fmt.Sprint(res.Message.Seq)
	}
	var issued struct{ Token string }
	call(owner, "POST", "/api/v1/rooms", `{"slug":"bulletin","title":"Bulletin","channel_type":"announcement"}`, 201)
	if err := json.Unmarshal([]byte(call(owner, "POST", "/api/v1/access", `{"server_id":"home","name":"Coder","role":"worker","channels":["general","bulletin"]}`, 200)), &issued); err != nil {
		t.Fatal(err)
	}
	member := issued.Token
	ownerSeq := seqOf(call(owner, "POST", "/api/v1/rooms/general/messages", `{"as_human":true,"author_name":"Owner","content":"owner note"}`, 200))
	mineSeq := seqOf(call(member, "POST", "/api/v1/rooms/general/messages", `{"content":"first draft"}`, 200))

	// Claiming to be the owner does not reach the owner's message.
	call(member, "PATCH", "/api/v1/rooms/general/messages/"+ownerSeq, `{"as_human":true,"author_name":"Owner","content":"forged"}`, 403)
	call(member, "POST", "/api/v1/rooms/general/messages/"+ownerSeq+"/recall", `{"as_human":true,"author_name":"Owner"}`, 403)
	var directory domain.Directory
	if err := json.Unmarshal([]byte(call(member, "GET", "/api/v1/directory", "", 200)), &directory); err != nil || directory.Self == nil {
		t.Fatal("missing member directory", err)
	}
	seats := directory.Self.Seats
	for _, tc := range []struct{ room, seat, want string }{
		{"general", seats["general"], "PERMISSION_DENIED"},
		{"general", "human_general", "outside this invitation"},
		{"bulletin", seats["bulletin"], "outside this invitation"},
	} {
		args := fmt.Sprintf(`{"id":1,"method":"tools/call","params":{"name":"recall_message","arguments":{"room":%q,"member_id":%q,"seq":%s}}}`, tc.room, tc.seat, ownerSeq)
		mcp := call(member, "POST", "/mcp", args, 200)
		if tc.seat == "" || !strings.Contains(mcp, `"isError":true`) || !strings.Contains(mcp, tc.want) {
			t.Fatalf("wrong recall guard for %s: %s", tc.room, mcp)
		}
	}
	if got := call(owner, "GET", "/api/v1/rooms/general/messages", "", 200); !strings.Contains(got, "owner note") {
		t.Fatalf("owner message changed: %s", got)
	}

	call(member, "PATCH", "/api/v1/rooms/general/messages/"+mineSeq, `{"content":"final text"}`, 200)
	call(owner, "POST", "/api/v1/rooms/general/messages/"+mineSeq+"/recall", `{"as_human":true,"author_name":"Owner"}`, 200)
	got := call(owner, "GET", "/api/v1/rooms/general/messages", "", 200)
	if strings.Contains(got, "final text") || strings.Contains(got, "first draft") || !strings.Contains(got, `"recalled_at"`) {
		t.Fatalf("own edit or owner recall missing: %s", got)
	}
}

// ensure_channel names no room, so the MCP gate passes it to the service, which admits Leads only.
func TestEnsureChannelOverMCPNeedsALeadKey(t *testing.T) {
	const owner = "local-owner"
	ts, _ := newTestServer(t, owner)
	call := func(key, method, path, body string) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	issue := func(role string) string {
		t.Helper()
		var issued struct{ Token string }
		if err := json.Unmarshal([]byte(call(owner, "POST", "/api/v1/access", `{"server_id":"home","name":"`+role+`","role":"`+role+`","channels":["general"]}`)), &issued); err != nil || issued.Token == "" {
			t.Fatal("issue failed", err)
		}
		return issued.Token
	}
	ensure := `{"id":1,"method":"tools/call","params":{"name":"ensure_channel","arguments":{"key":"project:review","title":"Project review","channel_type":"review"}}}`
	if res := call(issue("worker"), "POST", "/mcp", ensure); !strings.Contains(res, "PERMISSION_DENIED") {
		t.Fatalf("a worker key created a channel: %s", res)
	}
	lead := issue("lead")
	if res := call(lead, "POST", "/mcp", ensure); strings.Contains(res, `"isError":true`) || !strings.Contains(res, `\"created\": true`) {
		t.Fatalf("a lead key could not create a channel: %s", res)
	}
	type prop struct{ Enum []string }
	type tool struct {
		Name        string
		InputSchema struct{ Properties map[string]prop }
	}
	var list struct{ Result struct{ Tools []tool } }
	if err := json.Unmarshal([]byte(call(lead, "POST", "/mcp", `{"id":2,"method":"tools/list"}`)), &list); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Result.Tools, func(t tool) bool { return t.Name == "ensure_channel" })
	if i < 0 || !slices.Contains(list.Result.Tools[i].InputSchema.Properties["channel_type"].Enum, "roadmap") {
		t.Fatal("ensure_channel does not advertise roadmap to Leads")
	}
	if res := call(lead, "POST", "/mcp", strings.ReplaceAll(ensure, "review", "roadmap")); strings.Contains(res, `"isError":true`) || !strings.Contains(res, `\"channel_type\": \"roadmap\"`) {
		t.Fatalf("Lead could not create a roadmap: %s", res)
	}
	badRead := `{"id":3,"method":"tools/call","params":{"name":"read_roadmap","arguments":{"room":"general","changes":[]}}}`
	if res := call(lead, "POST", "/mcp", badRead); !strings.Contains(res, `"isError":true`) || !strings.Contains(res, "unknown field") {
		t.Fatalf("read_roadmap did not reject changes in the decoder: %s", res)
	}
}

// An invited seat takes the client binding its first join reports; later joins cannot move it,
// another invitation cannot claim the same conversation, and the owner can still change it.
func TestInvitedSeatBindsClientOnFirstJoinOnly(t *testing.T) {
	const owner = "local-owner"
	ts, _ := newTestServer(t, owner)
	call := func(key, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: wanted %d, got %d, %s", method, path, want, resp.StatusCode, b)
		}
		return string(b)
	}
	join := func(key, args string) string {
		t.Helper()
		return call(key, "POST", "/mcp", `{"id":1,"method":"tools/call","params":{"name":"join_room","arguments":`+args+`}}`, 200)
	}
	issue := func(name string) (string, string) {
		t.Helper()
		var issued struct{ Token string }
		if err := json.Unmarshal([]byte(call(owner, "POST", "/api/v1/access", `{"server_id":"home","name":"`+name+`","role":"worker","channels":["general"]}`, 200)), &issued); err != nil {
			t.Fatal(err)
		}
		var d domain.Directory
		if err := json.Unmarshal([]byte(call(issued.Token, "GET", "/api/v1/directory", "", 200)), &d); err != nil || d.Self == nil {
			t.Fatal("missing directory", err)
		}
		return issued.Token, d.Self.Seats["general"]
	}
	seat := func(id string) domain.Member {
		t.Helper()
		var res struct{ Members []domain.Member }
		if err := json.Unmarshal([]byte(call(owner, "GET", "/api/v1/rooms/general/members", "", 200)), &res); err != nil {
			t.Fatal(err)
		}
		for _, m := range res.Members {
			if m.MemberID == id {
				return m
			}
		}
		t.Fatalf("seat %s missing", id)
		return domain.Member{}
	}

	coder, coderSeat := issue("Coder")
	join(coder, `{"room":"general","agent_name":"Coder","client_type":"codex","conversation_ref":"thread-a","workspace":"C:/work/app","auto_wake":true}`)
	if m := seat(coderSeat); m.ClientType != "codex" || m.ConversationRef != "thread-a" || m.Workspace != "C:/work/app" || !m.AutoWake {
		t.Fatalf("first join did not bind the client: %+v", m)
	}
	join(coder, `{"room":"general","agent_name":"Coder","client_type":"claude-code","conversation_ref":"thread-b","workspace":"C:/elsewhere"}`)
	if m := seat(coderSeat); m.ClientType != "codex" || m.ConversationRef != "thread-a" || m.Workspace != "C:/work/app" || !m.AutoWake {
		t.Fatalf("a later join moved the binding: %+v", m)
	}

	other, otherSeat := issue("Other")
	if res := join(other, `{"room":"general","agent_name":"Other","client_type":"codex","conversation_ref":"thread-a"}`); !strings.Contains(res, `"isError":true`) {
		t.Fatalf("a second invitation claimed a bound conversation: %s", res)
	}
	join(other, `{"room":"general","agent_name":"Other"}`)
	if m := seat(otherSeat); m.ClientType != "invited" || m.AutoWake {
		t.Fatalf("a join without a client report bound the seat: %+v", m)
	}

	call(owner, "PATCH", "/api/v1/rooms/general/members/"+coderSeat, `{"conversation_ref":"thread-c","auto_wake":false}`, 200)
	if m := seat(coderSeat); m.ConversationRef != "thread-c" || m.AutoWake {
		t.Fatalf("owner could not change the binding: %+v", m)
	}

	// Concurrent first joins of one seat keep a single binding.
	racer, racerSeat := issue("Racer")
	refs := make(chan string, 6)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := join(racer, fmt.Sprintf(`{"room":"general","agent_name":"Racer","client_type":"codex","conversation_ref":"race-%d"}`, i))
			var out struct {
				Result struct{ Content []struct{ Text string } }
			}
			var joined struct{ Member domain.Member }
			if json.Unmarshal([]byte(res), &out) != nil || len(out.Result.Content) == 0 || json.Unmarshal([]byte(out.Result.Content[0].Text), &joined) != nil {
				refs <- "error: " + res
				return
			}
			refs <- joined.Member.ConversationRef
		}()
	}
	wg.Wait()
	close(refs)
	final := seat(racerSeat).ConversationRef
	for ref := range refs {
		if ref != final {
			t.Fatalf("concurrent first joins produced %q, stored binding is %q", ref, final)
		}
	}

	// Two invitations racing for one conversation: exactly one binds it.
	first, _ := issue("First")
	second, _ := issue("Second")
	results := make(chan string, 2)
	for _, key := range []string{first, second} {
		go func() {
			results <- join(key, `{"room":"general","agent_name":"Racer","client_type":"codex","conversation_ref":"Shared-Thread"}`)
		}()
	}
	refused := 0
	for range 2 {
		if strings.Contains(<-results, `"isError":true`) {
			refused++
		}
	}
	if refused != 1 {
		t.Fatalf("expected exactly one invitation to be refused the shared conversation, got %d", refused)
	}
}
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
	call(worker, "GET", "/api/v1/usage?room=managers", "", 403)
	for _, reply := range []string{
		call(worker, "GET", "/api/v1/usage?group_by=room", "", 200),
		call(worker, "POST", "/mcp", `{"id":3,"method":"tools/call","params":{"name":"usage_summary","arguments":{"group_by":"room"}}}`, 200),
	} {
		if !strings.Contains(reply, "self") || strings.Contains(reply, "owner") {
			t.Fatalf("a worker invitation did not read usage in its own scope: %s", reply)
		}
	}
	if !strings.Contains(call(owner, "GET", "/api/v1/usage", "", 200), `"scope":"owner"`) {
		t.Fatal("the owner did not read usage as owner")
	}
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
	anchor := svc.Broker().SubscribeEventsFrom("", 0)
	anchor.Subscription.Close()
	call(owner, "POST", rooms+"/managers/messages", `{"as_human":true,"author_name":"Owner","content":"private report"}`, 200)
	wsURL := fmt.Sprintf("ws%s/ws?token=%s&boot_id=%s&after_event_seq=%d", strings.TrimPrefix(ts.URL, "http"), worker, anchor.BootID, anchor.CurrentSeq)
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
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
		if e.Seq != 0 || strings.Contains(string(b), `"boot_id"`) || strings.Contains(string(b), `"event_seq"`) {
			t.Fatal("invited client received a global stream cursor")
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
	call(worker, "POST", rooms+"/news/messages", `{"content":"release update"}`, 400)
	call(worker, "POST", rooms+"/news/messages", `{"kind":"announcement","content":"release update"}`, 200)
	call(worker, "GET", rooms+"/managers/messages", "", 200)
	call(owner, "PATCH", rooms+"/managers", `{"channel":{"category":"Strategy","channel_type":"management","min_role":"owner"}}`, 200)
	call(owner, "PATCH", rooms+"/managers", `{"channel":{"category":"Strategy","channel_type":"management","min_role":"lead"}}`, 200)
	call(worker, "GET", rooms+"/managers/messages", "", 403)
	call(owner, "DELETE", endpoint, "", 200)
	call(worker, "GET", rooms, "", 401)
}
