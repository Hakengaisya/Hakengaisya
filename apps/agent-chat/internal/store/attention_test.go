package store

import (
	"context"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestAttentionUsesVisibleRowsAndPerViewerReadState(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	author, err := st.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: "QA", ClientType: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	mid := author.Member.MemberID
	key, err := st.SaveAccess(ctx, "", domain.Access{ServerID: "home", Name: "Partner", Role: "worker", Channels: []string{"general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := st.ResolveAccess(ctx, domain.KeyHash(key))
	if err != nil {
		t.Fatal(err)
	}
	scoped := domain.WithAccess(ctx, viewer)
	post := func(status domain.ReviewStatus) int64 {
		t.Helper()
		result, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: mid, Content: "Check result", ReviewStatus: status})
		if err != nil {
			t.Fatal(err)
		}
		return result.Message.Seq
	}
	ask := func(kind domain.QuestionKind) domain.Question {
		t.Helper()
		q, _, _, _, err := st.CreateQuestion(ctx, domain.AskUserInput{Room: "general", MemberID: mid, Kind: kind, Questions: []domain.QuestionItemInput{{Prompt: "Review this?"}}})
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	check := func(ctx context.Context, want domain.Attention) {
		t.Helper()
		room, err := st.GetRoom(ctx, "general")
		if err != nil || room.Attention != want {
			t.Fatalf("summary: %+v want %+v %v", room.Attention, want, err)
		}
		rooms, err := st.ListRooms(ctx, false)
		if err != nil || len(rooms) != 1 || rooms[0].Attention != want {
			t.Fatalf("room list: %+v want %+v %v", rooms, want, err)
		}
	}
	post(domain.ReviewNone)
	post(domain.ReviewApproved)
	post(domain.ReviewPending)
	blocked := post(domain.ReviewBlocked)
	rework := post(domain.ReviewChangesRequested)
	approval := ask(domain.QuestionKindApproval)
	question := ask(domain.QuestionKindOpen)
	if _, _, _, err = st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: mid, Kind: domain.KindPass}); err != nil {
		t.Fatal(err)
	}
	check(ctx, domain.Attention{Conversations: 1, Blockers: 2, Urgent: 1, Pending: 2, Updates: 1})
	if _, err = st.RecallMessage(ctx, domain.RecallMessageInput{Room: "general", MemberID: mid, Seq: blocked}); err != nil {
		t.Fatal(err)
	}
	check(ctx, domain.Attention{Conversations: 1, Blockers: 1, Urgent: 1, Pending: 2, Updates: 1})
	last := question.MessageSeq
	if _, _, err = st.UpdateRoom(ctx, "general", domain.UpdateRoomInput{HumanLastReadSeq: &last}); err != nil {
		t.Fatal(err)
	}
	check(ctx, domain.Attention{Urgent: 1, Pending: 1})
	check(scoped, domain.Attention{Conversations: 1, Blockers: 1, Pending: 3, Updates: 1})
	if _, err = st.MarkRead(scoped, "general", viewer.Seats["general"], rework); err != nil {
		t.Fatal(err)
	}
	check(scoped, domain.Attention{Pending: 2})
	if _, _, _, err = st.CancelQuestion(ctx, approval.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, _, err = st.AnswerQuestion(ctx, domain.AnswerQuestionInput{QuestionID: question.ID, Answers: []domain.QuestionItemAnswer{{QuestionID: question.Items[0].ID, CustomText: "Yes"}}}); err != nil {
		t.Fatal(err)
	}
	check(ctx, domain.Attention{})
	check(scoped, domain.Attention{})

	required, _, _, _, err := st.CreateQuestion(ctx, domain.AskUserInput{
		Room: "general", MemberID: mid, Kind: domain.QuestionKindOpen, Blocking: true,
		Questions: []domain.QuestionItemInput{{Prompt: "What is the required target?"}},
	})
	if err != nil || !required.Blocking {
		t.Fatalf("missing blocking question: %+v %v", required, err)
	}
	if q, err := st.GetQuestion(ctx, required.ID); err != nil || !q.Blocking {
		t.Fatalf("blocking flag did not persist: %+v %v", q, err)
	}
	if _, _, err = st.UpdateRoom(ctx, "general", domain.UpdateRoomInput{HumanLastReadSeq: &required.MessageSeq}); err != nil {
		t.Fatal(err)
	}
	check(ctx, domain.Attention{Urgent: 1})
	check(scoped, domain.Attention{Pending: 1})
	if _, _, _, err = st.CancelQuestion(ctx, required.ID); err != nil {
		t.Fatal(err)
	}
	check(ctx, domain.Attention{})

	human, err := st.EnsureHumanMember(ctx, "general", "Haku")
	if err != nil {
		t.Fatal(err)
	}
	ownerPost, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: human.MemberID, Content: "Any news?"})
	if err != nil {
		t.Fatal(err)
	}
	send := func(text string, reply *int64) int64 {
		t.Helper()
		res, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: mid, Content: text, ReplyToSeq: reply})
		if err != nil {
			t.Fatal(err)
		}
		return res.Message.Seq
	}
	send("Just a normal update", nil)
	fromReply := send("Here is the report", &ownerPost.Message.Seq)
	check(ctx, domain.Attention{Conversations: 2})
	send("@Partner check the package", nil)
	send("@all please read", nil)
	send("@Haku please check", &ownerPost.Message.Seq)
	room, err := st.GetRoom(ctx, "general")
	if err != nil || room.Attention.Mentions != 2 || room.Attention.Urgent != 0 || room.Attention.Pending != 0 {
		t.Fatalf("owner addresses counted incorrectly: %+v %v", room.Attention, err)
	}
	room, err = st.GetRoom(scoped, "general")
	if err != nil || room.Attention.Mentions != 2 {
		t.Fatalf("wrong invitation targets: %+v %v", room.Attention, err)
	}
	if _, err = st.RecallMessage(ctx, domain.RecallMessageInput{Room: "general", MemberID: mid, Seq: fromReply}); err != nil {
		t.Fatal(err)
	}
	room, err = st.GetRoom(ctx, "general")
	if err != nil || room.Attention.Mentions != 2 {
		t.Fatal("recalling an unaddressed reply changed mentions")
	}
}
