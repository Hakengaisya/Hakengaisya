package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func verdictCardInput(owner, dispute string, version int) domain.AskUserInput {
	noCustom := false
	return domain.AskUserInput{
		Room: "proj", MemberID: owner, Blocking: true, Title: "Dispute " + dispute + ": verdict needed",
		Questions: []domain.QuestionItemInput{{ID: "verdict", Kind: domain.QuestionKindChoice, Prompt: "Choose", AllowCustom: &noCustom,
			Options: []domain.QuestionOption{{ID: "adopt:T2", Label: "Adopt T2 fast"}, {ID: "split", Label: "Split"}, {ID: "defer", Label: "Defer"}}}},
		Verdict: &domain.VerdictRef{Project: "proj", Dispute: dispute, Version: version, PackageDigest: "sha256:x"},
	}
}

func verdictProject(t *testing.T) (*store.Store, *sql.DB, domain.Member) {
	t.Helper()
	ctx := context.Background()
	s, path := openTestStore(t)
	limit := 2
	if _, err := s.CreateRoom(ctx, domain.CreateRoomInput{Slug: "proj", Title: "Project", MaxAutoTurns: &limit}); err != nil {
		t.Fatal(err)
	}
	owner, err := s.EnsureHumanMember(ctx, "proj", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return s, db, owner
}

func TestVerdictCardIsNotTheOwnerSpeaking(t *testing.T) {
	ctx := context.Background()
	s, _, owner := verdictProject(t)
	agent, err := s.JoinRoom(ctx, domain.JoinRoomInput{Room: "proj", AgentName: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	room, err := s.GetRoom(ctx, "proj")
	if err != nil {
		t.Fatal(err)
	}
	seen := room.LatestSeq
	_, card, _, _, err := s.CreateQuestion(ctx, verdictCardInput(owner.MemberID, "X1", 3))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.ReadMessages(ctx, domain.ReadMessagesInput{Room: "proj", AfterSeq: card.Seq - 1, Limit: 1})
	if err != nil || len(stored.Messages) != 1 {
		t.Fatalf("card message not readable: %v", err)
	}
	for _, m := range []domain.Message{card, stored.Messages[0]} {
		if domain.MessageWakesMember(m, agent.Member) {
			t.Fatal("a Hub-opened verdict card broadcast-wakes agents")
		}
	}
	res, _, _, err := s.PostMessage(ctx, domain.PostMessageInput{Room: "proj", MemberID: agent.Member.MemberID, Content: "Next step", ExpectedLastSeq: &seen, AbortIfHuman: true})
	if err != nil || !res.Posted || res.HasHumanInterjection {
		t.Fatalf("a verdict card counted as the owner speaking: %+v %v", res, err)
	}

	// A questionnaire the owner asks is still the owner speaking.
	seen = res.CurrentSeq
	ask := verdictCardInput(owner.MemberID, "", 0)
	ask.Verdict, ask.Blocking = nil, false
	if _, _, _, _, err := s.CreateQuestion(ctx, ask); err != nil {
		t.Fatal(err)
	}
	res, _, _, err = s.PostMessage(ctx, domain.PostMessageInput{Room: "proj", MemberID: agent.Member.MemberID, Content: "Next step", ExpectedLastSeq: &seen, AbortIfHuman: true})
	if err != nil || res.Posted || !res.HasHumanInterjection {
		t.Fatalf("an owner questionnaire no longer counts as a human interjection: %+v %v", res, err)
	}
}

func TestVerdictCardKeepsTheTurnBudgetAndOpensOncePerDisputeVersion(t *testing.T) {
	ctx := context.Background()
	s, db, owner := verdictProject(t)
	// The AI turn budget is used up and the owner has read nothing new.
	if _, err := db.Exec("UPDATE rooms SET auto_turns_used=2 WHERE slug='proj'"); err != nil {
		t.Fatal(err)
	}
	before, err := s.GetRoom(ctx, "proj")
	if err != nil {
		t.Fatal(err)
	}
	q, _, room, _, err := s.CreateQuestion(ctx, verdictCardInput(owner.MemberID, "X1", 3))
	if err != nil {
		t.Fatalf("a verdict card was refused at an exhausted turn budget: %v", err)
	}
	if room.AutoTurnsUsed != 2 || room.HumanLastReadSeq != before.HumanLastReadSeq || room.LatestSeq != before.LatestSeq+1 {
		t.Fatalf("the card changed the turn budget or the owner's read cursor: before %+v after %+v", before, room)
	}
	if got, err := s.GetQuestion(ctx, q.ID); err != nil || !got.Verdict || got.Delivery || !got.Blocking {
		t.Fatalf("the card does not read back as a blocking verdict card: %+v %v", got, err)
	}

	if _, _, _, _, err := s.CreateQuestion(ctx, verdictCardInput(owner.MemberID, "X1", 3)); err == nil {
		t.Fatal("a second card opened for the same dispute version")
	}
	after, err := s.GetRoom(ctx, "proj")
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.ListQuestions(ctx, domain.ListQuestionsInput{Room: "proj", Status: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if after.LatestSeq != room.LatestSeq || len(all) != 1 {
		t.Fatalf("the refused duplicate left a message or question behind: seq %d -> %d, %d questions", room.LatestSeq, after.LatestSeq, len(all))
	}

	answer := []domain.QuestionItemAnswer{{QuestionID: "verdict", SelectedOptionIDs: []string{"defer"}}}
	if _, _, _, _, _, err := s.AnswerQuestion(ctx, domain.AnswerQuestionInput{QuestionID: q.ID, Answers: answer, Note: "Later"}); err == nil {
		t.Fatal("the generic answer path decided a verdict card")
	}
	if _, _, _, err := s.CancelQuestion(ctx, q.ID); err == nil {
		t.Fatal("a generic cancel closed a verdict card")
	}
	if got, _ := s.GetQuestion(ctx, q.ID); got.Status != domain.QuestionOpen {
		t.Fatalf("the card closed outside a board commit: %s", got.Status)
	}
}

func TestVerdictCardClosesInTheBoardCommitThatMovesItsDispute(t *testing.T) {
	ctx := context.Background()
	s, _, owner := verdictProject(t)
	cards := map[string]string{}
	for _, id := range []string{"X1", "X2", "X3"} {
		q, _, _, _, err := s.CreateQuestion(ctx, verdictCardInput(owner.MemberID, id, 2))
		if err != nil {
			t.Fatal(err)
		}
		cards[id] = q.ID
	}
	// X1 still awaits its verdict, X2 was decided in this revision and X3 was cancelled.
	board, _ := json.Marshal(map[string]any{"revision": 1, "jobs": []any{}, "disputes": []any{
		map[string]any{"id": "X1", "version": 2, "state": "decision"},
		map[string]any{"id": "X2", "version": 3, "state": "adopted",
			"verdict": map[string]any{"outcome": "adopt", "proposal": "T2", "rationale": "T2 is faster on the agreed check", "revision": 1}},
		map[string]any{"id": "X3", "version": 3, "state": "cancelled"},
	}})
	commit := &domain.CompanyCommit{Revision: 1, Board: board, Action: json.RawMessage(`{"op":"dispute_verdict"}`)}
	posted, _, _, err := s.PostMessage(ctx, domain.PostMessageInput{Room: "proj", MemberID: owner.MemberID, Content: "verdict", Company: commit,
		Control: &domain.PostControlOptions{SkipAutoTurnCount: true}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{cards["X2"], cards["X3"]}; !slices.Equal(commit.ChangedVerdicts, want) {
		t.Fatalf("changed verdict cards %v, want %v", commit.ChangedVerdicts, want)
	}
	open, _ := s.GetQuestion(ctx, cards["X1"])
	decided, _ := s.GetQuestion(ctx, cards["X2"])
	cancelled, _ := s.GetQuestion(ctx, cards["X3"])
	if open.Status != domain.QuestionOpen || cancelled.Status != domain.QuestionCancelled {
		t.Fatalf("unexpected card states: X1 %s, X3 %s", open.Status, cancelled.Status)
	}
	if decided.Status != domain.QuestionAnswered || len(decided.Answers) != 1 ||
		!slices.Equal(decided.Answers[0].SelectedOptionIDs, []string{"adopt:T2"}) || !slices.Equal(decided.Answers[0].SelectedLabels, []string{"Adopt T2 fast"}) ||
		decided.AnswerNote != "T2 is faster on the agreed check" || decided.AnsweredBy != owner.DisplayName ||
		decided.AnswerSeq == nil || *decided.AnswerSeq != posted.Message.Seq {
		t.Fatalf("the decided card does not carry the board verdict: %+v", decided)
	}
}
