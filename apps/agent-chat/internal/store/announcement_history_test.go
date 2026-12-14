package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestAnnouncementHistoryDurableAndAtomic(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	open := func() *Store {
		st, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	st := open()
	defer func() { _ = st.Close() }()
	seat, err := st.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "Archivist"})
	if err != nil {
		t.Fatal(err)
	}
	mid := seat.Member.MemberID
	var count int
	for i := 0; i < domain.MaxReadLimit+3; i++ {
		_, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: mid, Content: "older text @all"})
		if err != nil {
			t.Fatal(err)
		}
		count++
		if count%30 == 0 {
			if _, _, err := st.UpdateRoom(ctx, "general", domain.UpdateRoomInput{ResetAutoTurns: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	q, _, _, _, err := st.CreateQuestion(ctx, domain.AskUserInput{Room: "general", MemberID: mid, Kind: domain.QuestionKindApproval, Questions: []domain.QuestionItemInput{{Prompt: "Can we ship?"}}})
	if err != nil {
		t.Fatal(err)
	}
	count++
	initial, _, err := st.UpdateRoom(ctx, "general", domain.UpdateRoomInput{Channel: &domain.Channel{ChannelType: "announcement", MinRole: "worker"}})
	if err != nil {
		t.Fatal(err)
	}
	change := domain.AnnouncementHistoryChange{Action: "clear", Count: count, Revision: &initial.HistoryRevision, Latest: &initial.LatestSeq, OpenQuestions: &initial.OpenQuestionCount}
	if initial.FirstVisibleSeq != 1 || initial.PreviousMessages != count || initial.OpenQuestionCount != 1 {
		t.Fatalf("bad count %d open %d", initial.PreviousMessages, initial.OpenQuestionCount)
	}
	if _, err := st.writer.ExecContext(ctx, `CREATE TEMP TRIGGER fail_history BEFORE UPDATE OF history_revision ON rooms
 BEGIN SELECT RAISE(ABORT,'simulated history conflict'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.ChangeAnnouncementHistory(ctx, "general", change); err == nil {
		t.Fatal("expected transaction error")
	}
	if _, err := st.writer.ExecContext(ctx, "DROP TRIGGER fail_history"); err != nil {
		t.Fatal(err)
	}
	original, err := st.GetRoom(ctx, "general")
	if err != nil || original.PreviousMessages != count || original.HistoryRevision != 0 || original.OpenQuestionCount != 1 || original.Attention != initial.Attention {
		t.Fatalf("partial clear survived rollback: %+v %v", original, err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, _, err := st.ChangeAnnouncementHistory(ctx, "general", change); results <- err }()
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatalf("exactly one request must win: %v %v", a, b)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	cleared, err := st.GetRoom(ctx, "general")
	if err != nil || cleared.FirstVisibleSeq != 0 || cleared.HistoryRevision != 1 || cleared.ClearedMessages != count || cleared.ClearedQuestions != 1 || cleared.OpenQuestionCount != 0 || cleared.UnreadCount != 0 || cleared.Attention != (domain.Attention{}) {
		t.Fatalf("unexpected state after reopen: %+v %v", cleared, err)
	}
	markdown, err := st.ExportRoomMarkdown(ctx, "general")
	if err != nil || !strings.Contains(markdown, "_No messages in this room._") || strings.Contains(markdown, "older text") {
		t.Fatalf("wrong empty transcript: %v", err)
	}
	recent, err := st.ReadRecentMessages(ctx, "general", 20)
	if err != nil || len(recent) > 0 {
		t.Fatalf("join context has cleared history: %v", err)
	}
	if _, _, err := st.ChangeAnnouncementHistory(domain.WithAccess(ctx, &domain.Access{Role: "lead"}), "general", change); err == nil {
		t.Fatal("lead changed stored history")
	}
	restored, ids, err := st.ChangeAnnouncementHistory(ctx, "general", domain.AnnouncementHistoryChange{Action: "restore", Count: count, Revision: &cleared.HistoryRevision, Latest: &cleared.LatestSeq, OpenQuestions: &cleared.ClearedQuestions})
	if err != nil || len(ids) != 1 || ids[0] != q.ID || restored.OpenQuestionCount != 1 || restored.PreviousMessages != count || restored.LatestSeq != initial.LatestSeq {
		t.Fatalf("restore lost a page or question: %+v %v", restored, err)
	}
	listener := domain.Member{MemberID: "reader", RoomSlug: "general"}
	for _, mentions := range []bool{false, true} {
		msgs, _, err := st.ReadMessagesForWaiter(ctx, listener, 0, mentions)
		if err != nil || len(msgs) > 0 {
			t.Fatal("restored history woke an agent")
		}
	}
}
