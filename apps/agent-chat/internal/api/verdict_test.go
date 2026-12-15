package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestVerdictCardAnswersTakeTheLocalBoardGate(t *testing.T) {
	const owner = "fixture-owner"
	ts, svc := newTestServer(t, owner)
	ctx := context.Background()
	room, err := svc.CreateRoom(ctx, domain.CreateRoomInput{Slug: "arena", Title: "Arena"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SetHumanNickname(ctx, room.Slug, "Owner"); err != nil {
		t.Fatal(err)
	}
	noCustom := false
	ask := func(verdict *domain.VerdictRef) string {
		t.Helper()
		res, err := svc.AskUser(ctx, domain.AskUserInput{
			Room: room.Slug, MemberID: "human_" + room.Slug, Kind: domain.QuestionKindChoice, Title: "Pick",
			Questions: []domain.QuestionItemInput{{ID: "verdict", Kind: domain.QuestionKindChoice, Prompt: "Pick", AllowCustom: &noCustom,
				Options: []domain.QuestionOption{{ID: "defer", Label: "Defer"}, {ID: "split", Label: "Split"}}}},
			Verdict: verdict,
		})
		if err != nil {
			t.Fatal(err)
		}
		return res.Question.ID
	}
	answer := func(id string, board bool, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"answers": []map[string]any{{"question_id": "verdict", "selected_option_ids": []string{"defer"}}}, "note": "Parked"})
		req, err := http.NewRequest("POST", ts.URL+"/api/v1/questions/"+id+"/answer", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", ts.URL)
		if board {
			req.Header.Set("X-Hakengaisya-Owner", "board")
		}
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if data, _ := io.ReadAll(res.Body); res.StatusCode != want {
			t.Fatalf("answer board=%v got %d want %d %s", board, res.StatusCode, want, data)
		}
	}
	// The card names a dispute in a channel without a project, so past the gate the policy
	// refuses it (400); only the gate answers 403.
	card := ask(&domain.VerdictRef{Project: room.Slug, Dispute: "X1", Version: 3, PackageDigest: "digest"})
	answer(card, false, http.StatusForbidden)
	answer(card, true, http.StatusBadRequest)
	// An ordinary questionnaire keeps working without the board header.
	answer(ask(nil), false, http.StatusOK)
}
