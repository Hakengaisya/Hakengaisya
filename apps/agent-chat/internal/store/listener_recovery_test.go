package store

import (
	"context"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestStandaloneWaitOnlyRecoversLocalCLI(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, kind := range []string{"editor", "custom", "managed", "invited", "left", "offline", "mcp", "all", "local"} {
		t.Run(kind, func(t *testing.T) {
			in := domain.JoinRoomInput{Room: "general", AgentName: kind, ClientType: "cli", ConversationRef: "cli:" + kind}
			if kind == "custom" {
				in.ConversationRef = "another-client"
			}
			if kind == "editor" {
				in.ClientType = "codex"
			}
			res, err := st.JoinRoom(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			id := res.Member.MemberID
			session := ""
			if _, err = st.ReapStaleMembers(ctx, nil, nil, -time.Second, -time.Second); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "managed":
				_, err = st.writer.ExecContext(ctx, "INSERT INTO local_agents(member_id,model,effort) VALUES(?,'','')", id)
			case "invited":
				key, grantErr := st.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: "Desk", Role: "worker", Channels: []string{"general"}}, false)
				if grantErr != nil {
					t.Fatal(grantErr)
				}
				a, grantErr := st.ResolveAccess(ctx, domain.KeyHash(key))
				if grantErr != nil {
					t.Fatal(grantErr)
				}
				_, err = st.writer.ExecContext(ctx, "UPDATE workspace_seats SET member_id=? WHERE access_id=? AND room_slug='general'", id, a.ID)
			case "left":
				_, err = st.LeaveRoom(ctx, "general", id)
			case "offline":
				_, _, err = st.SetMemberStatus(ctx, "general", id, domain.StatusOffline)
			case "mcp":
				session = "editor"
			}
			if err != nil {
				t.Fatal(err)
			}
			before, err := st.GetMember(ctx, "general", id)
			if err != nil || before.Status != domain.StatusOffline {
				t.Fatal("fixture did not go offline", err)
			}
			got, changed, err := st.RenewWait(ctx, "general", id, session, kind == "all")
			if err != nil || changed != (kind == "local") || got.MCPSessionID != "" || got.ConversationRef != before.ConversationRef || got.LastReadSeq != before.LastReadSeq || got.LastDeliveredSeq != before.LastDeliveredSeq {
				t.Fatalf("renewed=%v status=%s err=%v", changed, got.Status, err)
			}
			if changed && got.Status != domain.StatusOnline || !changed && (got.Status != domain.StatusOffline || got.StatusReason != before.StatusReason) {
				t.Fatalf("unexpected status: %s (%s)", got.Status, got.StatusReason)
			}
		})
	}
}
