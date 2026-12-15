package domain

import "testing"

func TestRankingOptionsAndMixedCards(t *testing.T) {
	item := QuestionItemInput{Kind: QuestionKindRanking, Prompt: "Order work", Options: []QuestionOption{{Label: "A"}, {Label: "B"}}}
	for _, bad := range []QuestionItemInput{
		{Prompt: "Empty"}, {Prompt: "One", Options: item.Options[:1]},
		{Prompt: "Duplicate", Options: []QuestionOption{{ID: "a", Label: "A"}, {ID: "a", Label: "B"}}},
		{Prompt: "Other", Options: item.Options, AllowCustom: new(true)},
		{Prompt: "Multi", Options: item.Options, MultiSelect: true},
		{Prompt: "Approval", Kind: QuestionKindApproval},
	} {
		if _, _, _, _, err := ValidateQuestionSpec("", "", QuestionKindRanking, []QuestionItemInput{bad}); err == nil {
			t.Fatal("accepted " + bad.Prompt)
		}
	}
	_, _, kind, items, err := ValidateQuestionSpec("", "", "", []QuestionItemInput{item, {Prompt: "Why?"}})
	if err != nil || kind != QuestionKindChoice || items[0].Kind != QuestionKindRanking || items[0].AllowCustom || items[0].MultiSelect || items[1].Kind != QuestionKindOpen {
		t.Fatal("bad mixed card")
	}
	answer := QuestionItemAnswer{QuestionID: "q1", SelectedOptionIDs: []string{"opt_2", "opt_1"}}
	other := QuestionItemAnswer{QuestionID: "q2", CustomText: "An explanation"}
	if _, _, err := ValidateQuestionAnswers(items, []QuestionItemAnswer{answer, other}, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateQuestionAnswers(items, []QuestionItemAnswer{answer, answer, other}, ""); err == nil {
		t.Fatal("duplicate ranking")
	}
	answer.CustomText = "Replace priorities"
	if _, _, err := ValidateQuestionAnswers(items, []QuestionItemAnswer{answer, other}, ""); err == nil {
		t.Fatal("custom rank")
	}
}
