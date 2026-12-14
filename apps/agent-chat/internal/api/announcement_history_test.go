package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestAnnouncementHistoryOwnerClearRestore(t *testing.T) {
	const owner = "fixture-owner"
	ts, svc := newTestServer(t, owner)
	ctx := context.Background()
	call := func(key, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+"/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, res.StatusCode, want, out)
		}
		return string(out)
	}
	const base = "/rooms/notice"
	const action = base + "/announcement-history"
	call(owner, "POST", "/rooms", `{"slug":"notice","title":"Release notes","channel_type":"discussion"}`, 201)
	invite := func(role string) string {
		var access struct{ Token string }
		raw := call(owner, "POST", "/access", fmt.Sprintf(`{"server_id":"home","name":%q,"role":%q,"channels":["notice"]}`, role, role), 200)
		if json.Unmarshal([]byte(raw), &access) != nil || access.Token == "" {
			t.Fatal("missing invitation")
		}
		return access.Token
	}
	lead, worker := invite("lead"), invite("worker")
	call(lead, "POST", base+"/messages", `{"content":"legacy secret @all"}`, 200)
	ask := func(kind string) domain.Question {
		t.Helper()
		var out domain.AskUserResult
		raw := call(lead, "POST", base+"/questions", fmt.Sprintf(`{"kind":%q,"title":"old request","questions":[{"prompt":"legacy question?"}]}`, kind), 201)
		if err := json.Unmarshal([]byte(raw), &out); err != nil || out.Question.ID == "" {
			t.Fatal("missing question")
		}
		return out.Question
	}
	answered := ask("open")
	_, err := svc.AnswerQuestion(ctx, domain.AnswerQuestionInput{QuestionID: answered.ID, AuthorName: "Owner", Answers: []domain.QuestionItemAnswer{{QuestionID: "q1", CustomText: "legacy response"}}})
	if err != nil {
		t.Fatal(err)
	}
	cancelled := ask("open")
	if _, err := svc.CancelQuestion(ctx, cancelled.ID); err != nil {
		t.Fatal(err)
	}
	pending := ask("approval")
	call(owner, "PATCH", base, `{"channel":{"category":"Updates","channel_type":"announcement","min_role":"worker"},"comments_enabled":true}`, 200)
	call(lead, "POST", base+"/messages", `{"kind":"announcement","content":"Keep this release"}`, 200)
	call(worker, "POST", base+"/comments", `{"content":"Keep this comment","reply_to_seq":6}`, 200)
	get := func(key string) domain.Room {
		var out struct{ Room domain.Room }
		if err := json.Unmarshal([]byte(call(key, "GET", base, "", 200)), &out); err != nil {
			t.Fatal(err)
		}
		return out.Room
	}
	initial := get(owner)
	if initial.PreviousMessages != 4 || initial.LatestSeq != 7 || initial.OpenQuestionCount != 1 || initial.Attention.Urgent != 1 {
		t.Fatalf("wrong preview: %+v", initial)
	}
	const clearBody = `{"action":"clear","count":4,"open_questions":1,"latest_seq":7,"revision":0}`
	call(lead, "POST", action, clearBody, 403)
	call(worker, "POST", action, clearBody, 403)
	call(owner, "POST", "/rooms/general/announcement-history", clearBody, 400)
	call(owner, "POST", action, `{"action":"clear"}`, 400)
	call(owner, "POST", action, strings.Replace(clearBody, `"count":4`, `"count":2`, 1), 409)
	call(owner, "POST", action, strings.Replace(clearBody, `"latest_seq":7`, `"latest_seq":6`, 1), 409)
	anchor := svc.Broker().SubscribeEventsFrom("", 0)
	defer anchor.Subscription.Close()
	call(owner, "POST", action, clearBody, 200)
	call(owner, "POST", action, clearBody, 409)
	hidden := get(owner)
	if hidden.HistoryRevision != 1 || hidden.LatestSeq != initial.LatestSeq || hidden.PreviousMessages != 0 || hidden.ClearedMessages != 4 || hidden.ClearedQuestions != 1 || hidden.UnreadCount != 2 || hidden.OpenQuestionCount != 0 || hidden.Attention.Urgent != 0 {
		t.Fatalf("clear: %+v", hidden)
	}
	if scoped := get(worker); scoped.ClearedMessages != 0 || scoped.PreviousMessages != 0 || scoped.UnreadCount != 0 || scoped.HistoryRevision != 1 {
		t.Fatalf("worker: %+v", scoped)
	}
	retry := svc.Broker().SubscribeEventsFrom(anchor.BootID, anchor.CurrentSeq)
	retry.Subscription.Close()
	if retry.Resumed {
		t.Fatal("cursor from before the change still replayable")
	}
	for _, path := range []string{base + "/messages?after_seq=0", base + "/messages?tail=1&include_passes=1", base + "/questions?status=all", base + "/search?q=legacy", base + "/export.md"} {
		raw := call(worker, "GET", path, "", 200)
		if strings.Contains(raw, "legacy") || strings.Contains(raw, pending.ID) {
			t.Fatalf("cleared history readable at %s: %s", path, raw)
		}
	}
	var page domain.ReadMessagesResult
	if err := json.Unmarshal([]byte(call(worker, "GET", base+"/messages?after_seq=0&include_passes=1", "", 200)), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 7 || !page.Messages[0].TimelineHidden || page.Messages[0].Content != "" || page.Messages[5].Content != "Keep this release" || page.Messages[6].Content != "Keep this comment" {
		t.Fatal("sequence or published thread was damaged")
	}
	call(owner, "PATCH", base, `{"channel":{"category":"Updates","channel_type":"discussion","min_role":"worker"}}`, 400)
	const restoreBody = `{"action":"restore","count":4,"open_questions":1,"latest_seq":7,"revision":1}`
	call(lead, "POST", action, restoreBody, 403)
	call(owner, "POST", action, restoreBody, 200)
	call(owner, "POST", action, restoreBody, 409)
	call(owner, "POST", action, clearBody, 409)
	restored := get(owner)
	page = domain.ReadMessagesResult{}
	if restored.PreviousMessages != 4 || restored.ClearedMessages != 0 || restored.HistoryRevision != 2 || restored.Attention != initial.Attention || restored.OpenQuestionCount != 1 {
		t.Fatalf("restore: %+v", restored)
	}
	for id, want := range map[string]domain.QuestionStatus{answered.ID: domain.QuestionAnswered, cancelled.ID: domain.QuestionCancelled, pending.ID: domain.QuestionOpen} {
		q, err := svc.GetQuestion(ctx, id)
		if err != nil || q.Status != want {
			t.Fatalf("question %s: %s, expected %s", id, q.Status, want)
		}
	}
	if err := json.Unmarshal([]byte(call(worker, "GET", base+"/messages?after_seq=0&include_passes=1", "", 200)), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 7 || page.Messages[0].TimelineHidden || page.Messages[0].Content != "legacy secret @all" || !page.Messages[2].TimelineHidden || page.Messages[2].QuestionID != answered.ID {
		t.Fatal("wrong receipt or message after restore")
	}
}
