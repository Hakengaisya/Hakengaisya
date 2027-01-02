package hub

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/agent-chat/agent-chat/internal/store"
)

func TestBuildAntigravityArgsAvoidBareDashPTrap(t *testing.T) {
	wakeArgs, passStdin := buildResumeCommandArgs(
		"antigravity",
		"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		"--leading-dash\nsecond line",
		`{"permissions":{"allow":["mcp(hakengaisya-room)"]}}`,
	)
	if passStdin {
		t.Fatalf("expected antigravity resume args not to require stdin prompt")
	}
	wantWake := []string{
		"--output-format", "json",
		`--settings={"permissions":{"allow":["mcp(hakengaisya-room)"]}}`,
		"--resume=aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		"--print=--leading-dash\nsecond line",
	}
	if !reflect.DeepEqual(wakeArgs, wantWake) {
		t.Fatalf("unexpected wake args:\ngot:  %#v\nwant: %#v", wakeArgs, wantWake)
	}

	summonArgs := buildAntigravityPrintArgs("", "join room prompt", "", true)
	wantSummon := []string{
		"--output-format", "json",
		"--dangerously-skip-permissions",
		"--print=join room prompt",
	}
	if !reflect.DeepEqual(summonArgs, wantSummon) {
		t.Fatalf("unexpected summon args:\ngot:  %#v\nwant: %#v", summonArgs, wantSummon)
	}
}

func TestBuildAntigravityMCPSettingsPreservesAndRespectsRestrictions(t *testing.T) {
	t.Run("missing settings creates allowlist", func(t *testing.T) {
		home := t.TempDir()
		encoded := buildAntigravityMCPSettings(home)
		if encoded == "" {
			t.Fatalf("expected non-empty settings JSON")
		}
		var parsed struct {
			Permissions struct {
				Allow []string `json:"allow"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal([]byte(encoded), &parsed); err != nil {
			t.Fatalf("unmarshal settings JSON: %v", err)
		}
		if !containsExactRule(parsed.Permissions.Allow, "mcp(hakengaisya-room)") ||
			!containsExactRule(parsed.Permissions.Allow, "mcp(hakengaisya-room/*)") {
			t.Fatalf("expected agent-chat MCP allow rules, got %#v", parsed.Permissions.Allow)
		}
	})

	t.Run("preserves existing deny and ask for other tools", func(t *testing.T) {
		home := t.TempDir()
		cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
		if err := os.MkdirAll(cliDir, 0o755); err != nil {
			t.Fatal(err)
		}
		orig := `{"permissions":{"allow":["command(git)"],"ask":["write_file(C:/**)"],"deny":["command(rm)"]}}`
		if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(orig), 0o600); err != nil {
			t.Fatal(err)
		}
		encoded := buildAntigravityMCPSettings(home)
		if encoded == "" {
			t.Fatalf("expected merged settings JSON")
		}
		var parsed struct {
			Permissions map[string][]string `json:"permissions"`
		}
		if err := json.Unmarshal([]byte(encoded), &parsed); err != nil {
			t.Fatal(err)
		}
		if !containsExactRule(parsed.Permissions["deny"], "command(rm)") ||
			!containsExactRule(parsed.Permissions["ask"], "write_file(C:/**)") ||
			!containsExactRule(parsed.Permissions["allow"], "command(git)") ||
			!containsExactRule(parsed.Permissions["allow"], "mcp(hakengaisya-room)") {
			t.Fatalf("expected preserved rules + mcp(hakengaisya-room), got %#v", parsed.Permissions)
		}
	})

	t.Run("respects explicit mcp deny or ask", func(t *testing.T) {
		for _, ruleType := range []string{"deny", "ask"} {
			home := t.TempDir()
			cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
			if err := os.MkdirAll(cliDir, 0o755); err != nil {
				t.Fatal(err)
			}
			body := `{"permissions":{"` + ruleType + `":["mcp(hakengaisya-room)"]}}`
			if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if encoded := buildAntigravityMCPSettings(home); encoded != "" {
				t.Fatalf("expected empty override when %s restricts mcp(hakengaisya-room), got %s", ruleType, encoded)
			}
		}
	})
}

func TestParseAntigravityJSONOutcomeAndDesktopDiagnostic(t *testing.T) {
	home := t.TempDir()
	sessionID := "11111111-2222-3333-4444-555555555555"
	appConvDir := filepath.Join(home, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(appConvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appConvDir, sessionID+".db"), []byte("app"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Clean success
	if err := parseAntigravityJSONOutcome(`{"status":"SUCCESS","response":"OK"}`, "", nil, sessionID, home); err != nil {
		t.Fatalf("expected nil on success, got %v", err)
	}

	// Silent permission denial (exit 0 with denied_actions)
	err := parseAntigravityJSONOutcome(
		`{"status":"SUCCESS","denied_actions":[{"action":"mcp","display_name":"McpTool"}]}`,
		"tool required mcp permission",
		nil,
		sessionID,
		home,
	)
	if err == nil || !strings.Contains(err.Error(), "mcp") {
		t.Fatalf("expected denied_actions error mentioning mcp, got %v", err)
	}
	for _, fixture := range []struct{ stdout, stderr string }{
		{`{"status":"SUCCESS","denied_actions":[{"action":"mcp","display_name":"private fixture"}]}`, "private fixture"},
		{`{"status":"ERROR","error":"denied mcp private fixture"}`, ""},
		{"", "private fixture: permission denied for mcp"},
	} {
		err := parseAntigravityJSONOutcome(fixture.stdout, fixture.stderr, errors.New("exit 1"), sessionID, home)
		if !errors.Is(err, errAgyMCP) || strings.Contains(err.Error(), "private fixture") {
			t.Fatal("expected scoped MCP guidance without raw output")
		}
	}

	for _, raw := range []string{"private fixture", `{"status":"ERROR","error":"private fixture"}`, `{"status":"SUCCESS","denied_actions":[{"action":"private fixture"}]}`} {
		err := parseAntigravityJSONOutcome(raw, "private fixture", nil, sessionID, home)
		if err == nil || strings.Contains(err.Error(), "private fixture") {
			t.Fatal("failed CLI output should stay private")
		}
	}

	// Desktop-app-only not_found diagnostic
	err = parseAntigravityJSONOutcome(
		`{"status":"ERROR","error":"failed to send message: not_found: trajectory not found"}`,
		"",
		errors.New("exit status 1"),
		sessionID,
		home,
	)
	if err == nil || !strings.Contains(err.Error(), "~/.gemini/antigravity") {
		t.Fatalf("expected Desktop App vs CLI explanation, got %v", err)
	}

	if !strings.Contains(err.Error(), profile.Current.CLIExample()+" wait --only-wake --until-wake") {
		t.Fatal("missing launcher in Antigravity recovery guidance")
	}

	// Once imported into agy CLI store, desktop-only diagnostic clears.
	cliConvDir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	if err := os.MkdirAll(cliConvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliConvDir, sessionID+".db"), []byte("cli"), 0o600); err != nil {
		t.Fatal(err)
	}
	if diag := diagnoseAntigravityDesktopSession(sessionID, home); diag != "" {
		t.Fatalf("expected empty diagnostic once imported into cli store, got %s", diag)
	}
}

func TestWakeMemberDesktopPreflightAndWakeFailedEvent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "hub.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// 1. Real-home desktop-app-only session blocks auto_wake=true and explains WakeMember cleanly.
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)
	appSessionID := "22222222-3333-4444-5555-666666666666"
	appConvDir := filepath.Join(fakeHome, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(appConvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appConvDir, appSessionID+".db"), []byte("app"), 0o600); err != nil {
		t.Fatal(err)
	}

	svcNoMock := NewService(st)
	joinedApp, err := svcNoMock.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Antigravity-IDE",
		Role:            "IDE Agent",
		ClientType:      "antigravity",
		ConversationRef: appSessionID,
	})
	if err != nil {
		t.Fatalf("join antigravity IDE agent: %v", err)
	}
	_, _ = svcNoMock.SetStatus(ctx, "general", joinedApp.Member.MemberID, domain.StatusIdle)

	autoTrue := true
	if _, err := svcNoMock.UpdateMember(ctx, "general", joinedApp.Member.MemberID, domain.UpdateMemberInput{
		AutoWake: &autoTrue,
	}); err == nil {
		t.Fatalf("expected UpdateMember(auto_wake=true) to reject desktop-app-only antigravity session")
	}

	wakeRes, err := svcNoMock.WakeMember(ctx, domain.WakeMemberInput{
		Room:     "general",
		MemberID: joinedApp.Member.MemberID,
	})
	if err != nil {
		t.Fatalf("expected structured preflight result instead of error, got %v", err)
	}
	if wakeRes.Woken || wakeRes.Status != "desktop_app_session" {
		t.Fatalf("expected status=desktop_app_session, got %+v", wakeRes)
	}

	// 2. Async resume failure emits member.wake_failed WSEvent so Web UI alerts the user.
	svcMock := NewService(st, WithResumeRunner(func(rCtx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
		return 4321, func() error {
			return errors.New("agy denied action(s) [mcp]: headless run denied mcp")
		}, nil
	}))
	subID, evCh := svcMock.broker.SubscribeEvents()
	defer svcMock.broker.UnsubscribeEvents(subID)

	joinedCLI, err := svcMock.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Agy-CLI",
		Role:            "CLI Agent",
		ClientType:      "antigravity",
		ConversationRef: "33333333-4444-5555-6666-777777777777",
	})
	if err != nil {
		t.Fatalf("join agy CLI agent: %v", err)
	}
	_, _ = svcMock.SetStatus(ctx, "general", joinedCLI.Member.MemberID, domain.StatusIdle)

	res, err := svcMock.WakeMember(ctx, domain.WakeMemberInput{
		Room:     "general",
		MemberID: joinedCLI.Member.MemberID,
	})
	if err != nil || !res.Woken {
		t.Fatalf("expected mock WakeMember launch to succeed, got res=%+v err=%v", res, err)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-evCh:
			if ev.Type == "member.wake_failed" {
				payload, ok := ev.Payload.(map[string]any)
				if !ok || payload["member_id"] != joinedCLI.Member.MemberID {
					t.Fatalf("unexpected member.wake_failed payload: %#v", ev.Payload)
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for member.wake_failed event")
		}
	}
}

func TestForceWakeHonorsRevocationDuringWorkHandoff(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenWorkspace(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	starts := 0
	svc := NewService(st, WithResumeRunner(func(context.Context, string, domain.Room, domain.Member, string) (int, func() error, error) {
		starts++
		return 0, nil, errors.New("test runner reached")
	}))
	t.Cleanup(svc.CloseWakeWorkers)
	join := func(name, ref string) (string, domain.JoinRoomResult) {
		t.Helper()
		key, err := svc.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: name, Role: "lead", Channels: []string{"general"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		grant, err := svc.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		who := domain.WithAccess(ctx, grant)
		res, err := svc.JoinRoom(who, domain.JoinRoomInput{Room: "general", AgentName: name, ClientType: "codex", MCPSessionID: name, ConversationRef: ref})
		if err != nil {
			t.Fatal(err)
		}
		return grant.ID, res
	}
	id, holder := join("Director", "10000000-aaaa-bbbb-cccc-000000000001")
	_, other := join("Colleague", "10000000-aaaa-bbbb-cccc-000000000002")
	if _, err := svc.CompanyAction(ctx, "general", "", "", true, json.RawMessage(`{"op":"open","title":"Proof","member":"`+holder.Member.MemberID+`"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAccess(ctx, id, domain.Access{}, true); err != nil {
		t.Fatal(err)
	}
	wake := domain.WakeMemberInput{Room: "general", MemberID: holder.Member.MemberID, Force: true}
	removed := func(err error) bool {
		de, ok := domain.AsError(err)
		return ok && de.Code == domain.ErrMemberRemoved
	}
	if r, err := svc.WakeMember(ctx, wake); !removed(err) || r.Woken || r.Pending || starts != 0 {
		t.Fatalf("forced wake reached revoked seat: %+v %v, starts=%d", r, err, starts)
	}
	for _, force := range []bool{true, false} {
		if r, err := svc.launchMemberResume(ctx, holder.Room, holder.Member, nil, "stale", force); !removed(err) || r.Woken || starts != 0 {
			t.Fatalf("stale snapshot reached runner: %+v %v, starts=%d", r, err, starts)
		}
	}
	svc.wakeMu.Lock()
	locks := len(svc.wakeInFlight)
	svc.wakeMu.Unlock()
	if locks != 0 {
		t.Fatal("rejected wake retained the session lock")
	}
	changed := other.Member
	changed.ConversationRef = holder.Member.ConversationRef
	if r, err := svc.launchMemberResume(ctx, other.Room, changed, nil, "stale", true); err == nil || r.Woken || starts != 0 {
		t.Fatalf("changed binding reached runner: %+v %v, starts=%d", r, err, starts)
	}
	wake.MemberID = other.Member.MemberID
	if _, err := svc.SetStatus(ctx, wake.Room, wake.MemberID, domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WakeMember(ctx, wake); err == nil || err.Error() != "test runner reached" || starts != 1 {
		t.Fatalf("ordinary force wake: %v, starts=%d", err, starts)
	}
}

func TestOfflineDisconnectsWaitersAndBlocksAutoWake(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "offline.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	wokeCount := 0
	svc := NewService(
		st,
		WithWakeTimings(30*time.Millisecond, 30*time.Millisecond),
		WithResumeRunner(func(rCtx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
			wokeCount++
			return 999, func() error { return nil }, nil
		}),
	)

	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Codex-Worker",
		Role:            "worker",
		ClientType:      "codex",
		ConversationRef: "44444444-5555-6666-7777-888888888888",
		AutoWake:        true,
	})
	if err != nil {
		t.Fatalf("join codex worker: %v", err)
	}

	// 1. Active WaitForMessages waiter must exit immediately with RoomEventOffline when SetStatus(offline) is called,
	//    without reverting status back to idle/online.
	waitCh := make(chan domain.WaitForMessagesResult, 1)
	waitErrCh := make(chan error, 1)
	go func() {
		res, wErr := svc.WaitForMessages(ctx, domain.WaitForMessagesInput{
			Room:       "general",
			MemberID:   joined.Member.MemberID,
			AfterSeq:   0,
			TimeoutSec: 15,
		})
		waitCh <- res
		waitErrCh <- wErr
	}()

	// Wait until member is actively listening.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m, gErr := st.GetMember(ctx, "general", joined.Member.MemberID)
		if gErr == nil && m.Status == domain.StatusListening {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	offMember, err := svc.SetStatus(ctx, "general", joined.Member.MemberID, domain.StatusOffline)
	if err != nil {
		t.Fatalf("SetStatus(offline): %v", err)
	}
	if offMember.Status != domain.StatusOffline {
		t.Fatalf("expected status=offline, got %s", offMember.Status)
	}

	select {
	case res := <-waitCh:
		wErr := <-waitErrCh
		if wErr != nil {
			t.Fatalf("expected clean WaitForMessages termination on offline, got %v", wErr)
		}
		if res.RoomEvent != domain.RoomEventOffline || len(res.Messages) != 0 {
			t.Fatalf("expected room_event=offline with empty messages, got %+v", res)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("WaitForMessages did not terminate immediately on SetStatus(offline)")
	}

	// Wait past the 250ms WaitForMessages defer window to verify status stays offline.
	time.Sleep(350 * time.Millisecond)
	cur, err := st.GetMember(ctx, "general", joined.Member.MemberID)
	if err != nil || cur.Status != domain.StatusOffline {
		t.Fatalf("expected status to remain offline after waiter cleanup, got %+v err=%v", cur, err)
	}

	// 2. Subsequent WaitForMessages while offline must reject with ERR_MEMBER_OFFLINE.
	if _, err := svc.WaitForMessages(ctx, domain.WaitForMessagesInput{
		Room:       "general",
		MemberID:   joined.Member.MemberID,
		AfterSeq:   0,
		TimeoutSec: 1,
	}); err == nil {
		t.Fatalf("expected WaitForMessages while offline to fail with MEMBER_OFFLINE")
	} else if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrMemberOffline {
		t.Fatalf("expected ErrMemberOffline, got %v", err)
	}

	// 3. Human posting notes + @Codex-Worker while offline MUST NOT trigger auto_wake.
	if _, err := svc.PostHumanMessage(ctx, "general", "Haku", "Offline note 1 for later", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatalf("post note 1: %v", err)
	}
	if _, err := svc.PostHumanMessage(ctx, "general", "Haku", "@Codex-Worker note 2 while offline", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatalf("post note 2: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if wokeCount != 0 {
		t.Fatalf("expected 0 auto-wakes while offline, got %d", wokeCount)
	}

	// 4. WakeMember without force=true must respect offline status.
	wakeRes, err := svc.WakeMember(ctx, domain.WakeMemberInput{
		Room:     "general",
		MemberID: joined.Member.MemberID,
	})
	if err != nil || wakeRes.Woken || wakeRes.Status != "offline" {
		t.Fatalf("expected non-forced WakeMember on offline to return status=offline, got res=%+v err=%v", wakeRes, err)
	}

	// 5. When the member later comes back online via ReadMessages(member_id=...), unread notes remain intact.
	unreadRes, err := svc.ReadMessages(ctx, domain.ReadMessagesInput{
		Room:     "general",
		MemberID: joined.Member.MemberID,
		MarkRead: true,
	})
	if err != nil || len(unreadRes.Messages) != 2 {
		t.Fatalf("expected both offline notes unread on return, got count=%d err=%v", len(unreadRes.Messages), err)
	}
	revived, err := st.GetMember(ctx, "general", joined.Member.MemberID)
	if err != nil || revived.Status != domain.StatusOnline {
		t.Fatalf("expected member revived to online after ReadMessages, got %+v err=%v", revived, err)
	}
}

func TestAutoWakeSkipsHumanMessagesDirectedAtOtherMember(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "directed_wake.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	wokeCh := make(chan string, 8)
	svc := NewService(
		st,
		WithWakeTimings(25*time.Millisecond, 25*time.Millisecond),
		WithResumeRunner(func(rCtx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
			wokeCh <- member.DisplayName
			return 1001, func() error { return nil }, nil
		}),
	)

	codex, err := svc.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Codex-Target",
		Role:            "reviewer",
		ClientType:      "codex",
		ConversationRef: "11111111-1111-1111-1111-111111111111",
		AutoWake:        true,
	})
	if err != nil {
		t.Fatalf("join codex: %v", err)
	}
	claude, err := svc.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Claude-Bystander",
		Role:            "worker",
		ClientType:      "claude-code",
		ConversationRef: "22222222-2222-2222-2222-222222222222",
		AutoWake:        true,
	})
	if err != nil {
		t.Fatalf("join claude: %v", err)
	}

	if _, err := svc.SetStatus(ctx, "general", codex.Member.MemberID, domain.StatusIdle); err != nil {
		t.Fatalf("codex idle: %v", err)
	}
	if _, err := svc.SetStatus(ctx, "general", claude.Member.MemberID, domain.StatusIdle); err != nil {
		t.Fatalf("claude idle: %v", err)
	}

	// Human directly addresses ONLY @Codex-Target; Claude-Bystander must NOT be auto-woken.
	if _, err := svc.PostHumanMessage(ctx, "general", "Haku", "@Codex-Target please inspect #1", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatalf("post directed human message: %v", err)
	}

	select {
	case who := <-wokeCh:
		if who != "Codex-Target" {
			t.Fatalf("expected only Codex-Target to wake, got %q", who)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for Codex-Target auto-wake")
	}

	select {
	case extra := <-wokeCh:
		t.Fatalf("unexpected second auto-wake for directed human message: %q", extra)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestThreadConflictDirectsClientToInstalledLauncher(t *testing.T) {
	message := formatWakeFailureMessage("codex", "example", errors.New("thread-store conflict: thread example already has an active writer"), 1)
	if !strings.Contains(message, profile.Current.CLIExample()+" wait") {
		t.Fatal("missing launcher in Codex recovery guidance")
	}
}

func TestCodexThreadStoreConflictRetriesAndRecovers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "conflict-retry.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var mu sync.Mutex
	attempts := 0
	succeeded := make(chan int, 1)

	svc := NewService(
		st,
		WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		WithWakeConflictRetry(30*time.Millisecond, 3),
		WithResumeRunner(func(rCtx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
			mu.Lock()
			attempts++
			curAttempt := attempts
			mu.Unlock()
			return 2000 + curAttempt, func() error {
				if curAttempt < 3 {
					return errors.New("exit status 1: 2026-12-13T07:45:25.571879Z ERROR codex_core::session::session: failed to initialize thread persistence: thread-store conflict: thread 01a26e44-d008-77a3-8091-0609a8c74ca7 already has an active writer")
				}
				select {
				case succeeded <- curAttempt:
				default:
				}
				return nil
			}, nil
		}),
	)

	subID, evCh := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(subID)

	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Codex-Reviewer",
		ClientType:      "codex",
		ConversationRef: "01a26e44-d008-77a3-8091-0609a8c74ca7",
		AutoWake:        true,
	})
	if err != nil {
		t.Fatalf("join codex: %v", err)
	}
	if _, err := svc.SetStatus(ctx, "general", joined.Member.MemberID, domain.StatusIdle); err != nil {
		t.Fatalf("set idle: %v", err)
	}
	if _, err := svc.PostHumanMessage(ctx, "general", "Haku", "@Codex-Reviewer please check", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatalf("post message: %v", err)
	}

	select {
	case n := <-succeeded:
		if n != 3 {
			t.Fatalf("expected success on attempt 3, got %d", n)
		}
	case <-time.After(3 * time.Second):
		mu.Lock()
		gotAttempts := attempts
		mu.Unlock()
		t.Fatalf("timed out waiting for thread-store conflict retry recovery (attempts=%d)", gotAttempts)
	}

	// Ensure zero member.wake_failed events were emitted during transient conflict retries.
	drainDeadline := time.After(80 * time.Millisecond)
	for {
		select {
		case ev := <-evCh:
			if ev.Type == "member.wake_failed" {
				t.Fatalf("unexpected member.wake_failed during transient retry: %#v", ev.Payload)
			}
		case <-drainDeadline:
			return
		}
	}
}

func TestCodexThreadStoreConflictExhaustedEmitsFriendlyErrorAndRecoversOnMCPClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "conflict-exhausted.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close recovery store: %v", err)
		}
	})

	var mu sync.Mutex
	writerLocked := true
	activeSessions := map[string]bool{"sess_active_writer": true}
	attempts := 0
	recovered := make(chan context.Context, 1)

	svc := NewService(
		st,
		WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		WithWakeConflictRetry(20*time.Millisecond, 2),
		WithResumeRunner(func(rCtx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
			mu.Lock()
			attempts++
			curAttempt := attempts
			locked := writerLocked
			mu.Unlock()
			return 3000 + curAttempt, func() error {
				if locked {
					return errors.New("exit status 1: 2026-12-13T07:45:25Z ERROR codex_core::session: Failed to create session: thread-store conflict: thread 01a26e44-d008-77a3-8091-0609a8c74ca7 already has an active writer")
				}
				select {
				case recovered <- rCtx:
				default:
				}
				return nil
			}, nil
		}),
	)
	t.Cleanup(svc.CloseWakeWorkers)
	svc.SetActiveSessionsProvider(func() map[string]bool {
		mu.Lock()
		defer mu.Unlock()
		cp := make(map[string]bool, len(activeSessions))
		for k, v := range activeSessions {
			cp[k] = v
		}
		return cp
	})

	subID, evCh := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(subID)

	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Codex-Busy",
		ClientType:      "codex",
		ConversationRef: "01a26e44-d008-77a3-8091-0609a8c74ca7",
		MCPSessionID:    "sess_active_writer",
		AutoWake:        true,
	})
	if err != nil {
		t.Fatalf("join codex: %v", err)
	}
	if _, err := svc.SetStatus(ctx, "general", joined.Member.MemberID, domain.StatusIdle); err != nil {
		t.Fatalf("set idle: %v", err)
	}
	posted, err := svc.PostHumanMessage(ctx, "general", "Haku", "@Codex-Busy ping", domain.KindChat, nil, nil, "", "", nil)
	if err != nil || posted.Message == nil {
		t.Fatalf("post message: %v", err)
	}

	var wakeFailErr string
	deadline := time.After(3 * time.Second)
waitFailLoop:
	for {
		select {
		case ev := <-evCh:
			if ev.Type == "member.wake_failed" {
				payload, _ := ev.Payload.(map[string]any)
				wakeFailErr, _ = payload["error"].(string)
				break waitFailLoop
			}
		case <-deadline:
			t.Fatalf("timed out waiting for friendly member.wake_failed event")
		}
	}
	if !strings.Contains(wakeFailErr, "写入锁") || !strings.Contains(wakeFailErr, "thread-store conflict") || strings.Contains(wakeFailErr, "ERROR codex_core::session") {
		t.Fatalf("expected friendly Chinese thread-store conflict diagnostic, got %q", wakeFailErr)
	}

	// Simulate user closing the occupying Codex session; AutoWake member must go idle and drain deferred wake.
	mu.Lock()
	writerLocked = false
	delete(activeSessions, "sess_active_writer")
	mu.Unlock()
	svc.DisconnectMCPSession(ctx, "sess_active_writer")

	mAfterClose, err := st.GetMember(ctx, "general", joined.Member.MemberID)
	if err != nil || (mAfterClose.Status != domain.StatusIdle && mAfterClose.Status != domain.StatusWorking) {
		t.Fatalf("expected auto_wake member not to stay offline after MCP close, got %+v err=%v", mAfterClose, err)
	}

	select {
	case attempt := <-recovered:
		// launchResume cancels the attempt after saving its result and checking pending rooms.
		select {
		case <-attempt.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("recovered wake did not finish before teardown")
		}
		rows, err := st.PendingWakes(ctx)
		if err != nil || len(rows) != 1 || rows[0].MemberID != joined.Member.MemberID ||
			rows[0].Seq != posted.Message.Seq || rows[0].State != store.WakeAttemptFinished {
			t.Fatalf("missing final recovery receipt: %+v, %v", rows, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected deferred pending wake to recover automatically after MCP writer closed")
	}
}

func TestCodexThreadStoreConflictSuppressedWhenWriterAlreadyRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "conflict-already-read.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var mu sync.Mutex
	attempts := 0
	var memberID string
	var svc *Service

	svc = NewService(
		st,
		WithWakeTimings(20*time.Millisecond, 10*time.Millisecond),
		WithWakeConflictRetry(20*time.Millisecond, 3),
		WithResumeRunner(func(rCtx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
			mu.Lock()
			attempts++
			mu.Unlock()
			// While external resume fails on active writer lock, simulate active Codex window marking the message read.
			_, _ = svc.MarkRead(ctx, room.Slug, memberID, room.LatestSeq)
			return 4001, func() error {
				return errors.New("thread-store conflict: thread 01a26e44-d008-77a3-8091-0609a8c74ca7 already has an active writer")
			}, nil
		}),
	)

	subID, evCh := svc.Broker().SubscribeEvents()
	defer svc.Broker().UnsubscribeEvents(subID)

	joined, err := svc.JoinRoom(ctx, domain.JoinRoomInput{
		Room:            "general",
		AgentName:       "Codex-Active",
		ClientType:      "codex",
		ConversationRef: "01a26e44-d008-77a3-8091-0609a8c74ca7",
		AutoWake:        true,
	})
	if err != nil {
		t.Fatalf("join codex: %v", err)
	}
	memberID = joined.Member.MemberID
	if _, err := svc.SetStatus(ctx, "general", memberID, domain.StatusIdle); err != nil {
		t.Fatalf("set idle: %v", err)
	}
	if _, err := svc.PostHumanMessage(ctx, "general", "Haku", "@Codex-Active ping", domain.KindChat, nil, nil, "", "", nil); err != nil {
		t.Fatalf("post message: %v", err)
	}

	deadline := time.After(350 * time.Millisecond)
	for {
		select {
		case ev := <-evCh:
			if ev.Type == "member.wake_failed" {
				t.Fatalf("expected no member.wake_failed once active writer read the message, got %#v", ev.Payload)
			}
		case <-deadline:
			mu.Lock()
			got := attempts
			mu.Unlock()
			if got != 1 {
				t.Fatalf("expected exactly 1 attempt with zero retries after writer marked read, got %d", got)
			}
			return
		}
	}
}
