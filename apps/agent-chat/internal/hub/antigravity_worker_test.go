package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

const agyTestID = "b1234567-1234-4321-8000-123456789abc"

func runAgyFixture(dir string, raw []byte) {
	var in struct {
		Event   string
		Message struct{ Content string }
	}
	if json.Unmarshal(raw, &in) != nil || in.Event != "user" || !strings.Contains(in.Message.Content, "Respond with one JSON object") || strings.Contains(in.Message.Content, "join_code") {
		os.Exit(21)
	}
	seq := 0
	reply := ""
	if idx := slices.Index(os.Args, "--conversation"); idx >= 0 {
		if idx+1 >= len(os.Args) || os.Args[idx+1] != agyTestID || !strings.Contains(in.Message.Content, "Please check") || strings.Contains(in.Message.Content, "Before activation") {
			os.Exit(22)
		}
		seq = 2
		reply = "Checked"
	}
	args, _ := json.Marshal(os.Args[1:])
	if os.WriteFile(filepath.Join(dir, fmt.Sprintf("call-%d", seq)), args, 0600) != nil {
		os.Exit(23)
	}
	if os.Getenv("TEST_ROOM_FAULT") == "wrong" {
		seq++
	}
	switch os.Getenv("TEST_ROOM_FAULT") {
	case "bad":
		fmt.Print("bad")
		return
	case "denied":
		fmt.Fprint(os.Stderr, "mcp permission denied: private fixture")
		return
	case "oversize":
		fmt.Print(strings.Repeat("x", 2<<20))
		return
	case "unexpected-id":
		fmt.Println(`{"event":"init","conversation_id":"deadbeef-0000-0000-0000-000000000000"}`)
		return
	case "missing-init":
		fmt.Println(`{"event":"result","result":{"status":"SUCCESS"}}`)
		return
	}
	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"event": "init", "conversation_id": agyTestID})
	_ = out.Encode(map[string]any{"event": "step_update", "step_update": map[string]string{"conversation_id": agyTestID}})
	_ = out.Encode(map[string]any{"event": "result", "result": map[string]string{"status": "SUCCESS", "conversation_id": agyTestID, "response": fmt.Sprintf(`{"seq":%d,"reply":%q}`, seq, reply)}})
}

func TestAgyChannelProtocol(t *testing.T) {
	prefix := `{"event":"init","conversation_id":"` + agyTestID + `"}` + "\n"
	result := `{"event":"result","result":{"status":"SUCCESS","conversation_id":"` + agyTestID + `","response":"{\"seq\":0,\"reply\":\"\"}"}}`
	valid := prefix + result
	if _, err := parseAgyChat([]byte(valid), agyTestID, 0); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", result, prefix, prefix + valid, valid + "\n" + result, valid + "\nmalformed", strings.Replace(valid, "SUCCESS", "ERROR", 1),
		strings.Replace(valid, agyTestID, "wrong", 1), strings.ReplaceAll(valid, agyTestID, "00000000-0000-0000-0000-000000000000"),
		strings.Replace(valid, "SUCCESS", "SUCCESS\",\"denied_actions\":[{\"action\":\"mcp\"}],\"extra\":\"private fixture", 1),
	} {
		if _, err := parseAgyChat([]byte(raw), "", 0); err == nil || strings.Contains(err.Error(), "private fixture") {
			t.Fatal("invalid result was accepted or echoed")
		}
	}
	if _, err := parseAgyChat([]byte(valid), "99999999-0000-0000-0000-000000000000", 0); !errors.Is(err, errAgyThread) {
		t.Fatal("conversation changed")
	}
	args := agyChatArgs(store.AgentOptions{}, "")
	if slices.Contains(args, "--conversation") || slices.Contains(args, "--dangerously-skip-permissions") || !slices.Contains(args, "--disable-slash-commands") {
		t.Fatal("unexpected fresh chat options")
	}
	var settings struct {
		Permissions struct{ Deny, Allow []string }
	}
	if json.Unmarshal([]byte(agyChatSettings), &settings) != nil || len(settings.Permissions.Allow) > 0 {
		t.Fatal("invalid session restrictions")
	}
	for _, kind := range []string{"command", "unsandboxed", "read_file", "write_file", "read_url", "execute_url", "mcp"} {
		if !slices.Contains(settings.Permissions.Deny, kind+"(*)") {
			t.Fatalf("missing restriction for %s", kind)
		}
	}
}

func TestAgyThreadRequiresAnActiveExclusiveSeat(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, filepath.Join(t.TempDir(), "project.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	room, err := st.GetRoom(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	makeSeat := func(name string) domain.Member {
		t.Helper()
		m, err := st.NewLocalAgent(ctx, room, name, agyWorkerClient, t.TempDir(), name+"-fixture", store.AgentOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	a, b := makeSeat("First"), makeSeat("Second")
	if err := st.BindWorkerThread(ctx, a, agyTestID); err != nil {
		t.Fatal(err)
	}
	if st.BindWorkerThread(ctx, b, strings.ToUpper(agyTestID)) == nil {
		t.Fatal("two seats shared a thread")
	}
	if _, _, err := st.SetMemberStatus(ctx, "general", b.MemberID, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if st.BindWorkerThread(ctx, b, "99999999-0000-0000-0000-111111111111") == nil {
		t.Fatal("offline seat accepted a late binding")
	}
}
