package store

import (
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestDeliveryTextMatchesReviewAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, reviewer, mode string
		count                int
		want                 string
		peer                 bool
	}{
		{"director", domain.PeerPanel, "cross_review", 1, "op=vote", true},
		{"upgraded", "human_general", "cross_review", 2, "op=vote", true},
		{"owner", "human_general", "human_only", 1, "owner decides acceptance", false},
		{"supervised", "lead", "cross_review", 1, "assigned supervisor", false},
		{"supervised panel", "lead", "cross_review", 2, "supervisor signs after", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := domain.DeliveryCard{
				DeliveryRef: domain.DeliveryRef{Project: "general", Task: "T17", Version: 4},
				PeerReview:  domain.PeerReview{ReviewPolicy: &domain.ReviewPolicy{Mode: tc.mode, Required: tc.count}},
				Reviewer:    tc.reviewer, ReviewerName: "Internal reviewer", Title: "Secret project scope", Evidence: "Sensitive evidence",
			}
			in := deliveryQuestion(domain.AskUserInput{}, c)
			title, description, kind, items, err := domain.ValidateQuestionSpec(in.Title, in.Description, in.Kind, in.Questions)
			if err != nil {
				t.Fatal(err)
			}
			msg := domain.FormatQuestionMarkdown("Owner", title, description, items)
			if kind != domain.QuestionKindApproval || !strings.Contains(msg, tc.want) || items[len(items)-1].ID != "merge" {
				t.Fatal(msg)
			}
			if tc.peer && (len(items) != 1 || strings.Contains(msg, "Accept this delivery?")) {
				t.Fatal(msg)
			}
			if !tc.peer && (len(items) != 2 || items[0].ID != "review") {
				t.Fatal(msg)
			}
			for _, hidden := range []string{c.ReviewerName, c.Title, c.Evidence, c.Task, c.Project} {
				if strings.Contains(msg, hidden) {
					t.Fatalf("discussion leaked %q", hidden)
				}
			}
		})
	}
}
