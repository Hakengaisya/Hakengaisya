package hub

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestChannelCandidatesExcludeOccupiedBindingsAndReviewers(t *testing.T) {
	var board taskBoard
	if err := json.Unmarshal([]byte(`{"director":"director","departments":[{"lead":"lead","staff":["placed"]}]}`), &board); err != nil {
		t.Fatal(err)
	}
	var members []domain.Member
	for _, id := range []string{"director", "lead", "placed", "writer", "reviewer", "same-reviewer", "same-lead", "no-role", "muted", "removed", "offline", "managed", "owner", "free"} {
		m := domain.Member{MemberID: id, Status: domain.StatusIdle, ClientType: "fixture", ConversationRef: id}
		switch id {
		case "offline":
			m.Status = domain.StatusOffline
		case "owner":
			m.IsHuman = true
		case "managed":
			m.ClientType = "codex-worker"
		case "muted":
			m.Muted = true
		case "removed":
			m.Removed = true
		case "same-reviewer":
			m.ConversationRef = "REVIEWER"
			m.Workspace = "other"
		case "same-lead":
			m.ConversationRef = "  LEAD "
		}
		members = append(members, m)
	}
	work := map[string][]string{"writer": {domain.WorkExecute}, "no-role": {domain.WorkReview}}
	got := channelCandidates(&board, members, work, &domain.ReviewPolicy{Reviewers: []string{"reviewer"}})
	if !slices.Equal(got, []string{"free", "writer"}) {
		t.Fatalf("unexpected pool: %v", got)
	}
}
