package hub_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
)

func TestFollowUpWakesOnlyTheAssignedSessionOnce(t *testing.T) {
	calls := make(chan string, 8)
	release := make(chan struct{}, 1)
	h := newChannelHub(t, hub.WithWakeTimings(10*time.Millisecond, 20*time.Millisecond),
		hub.WithResumeRunner(func(ctx context.Context, harness string, room domain.Room, member domain.Member, prompt string) (int, func() error, error) {
			calls <- harness + "/" + room.Slug + "/" + member.ConversationRef + " " + prompt
			return 4242, func() error {
				select {
				case <-release:
				case <-ctx.Done():
				}
				return nil
			}, nil
		}))
	defer close(release)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	const slug = "general"
	join := func(name, role string, wake bool) (context.Context, string) {
		t.Helper()
		scoped, inv := h.grant("", name, role, slug)
		_, err := h.svc.JoinRoom(scoped, domain.JoinRoomInput{Room: slug, AgentName: name, ClientType: "codex", ConversationRef: "session-" + name, MCPSessionID: name, AutoWake: wake})
		must(err)
		return scoped, inv.Seats[slug]
	}
	_, lead := join("Lead", "lead", false)
	wc, worker := join("Editor", "worker", true)
	oc, other := join("Other", "worker", true)
	act := func(c context.Context, actor, session string, action map[string]any) domain.CompanyView {
		t.Helper()
		raw, err := json.Marshal(action)
		must(err)
		result, err := h.svc.CompanyAction(c, slug, actor, session, actor == "", raw)
		must(err)
		return result
	}
	owner := func(change map[string]any) domain.CompanyView { return act(ctx, "", "", change) }
	owner(map[string]any{"op": "open", "member": lead, "title": "Catalog"})
	team := owner(map[string]any{"op": "department", "member": lead, "capacity": 1, "title": "Editorial"}).Receipt.ID
	owner(map[string]any{"op": "staff", "member": worker, "department": team})
	job := owner(map[string]any{"op": "create", "worker": worker, "department": team, "title": "Check preview", "acceptance": "Both widths", "writes": []string{}}).Receipt.ID
	start := act(wc, worker, "Editor", map[string]any{"op": "start", "id": job, "version": 1})
	_, err := h.svc.MarkRead(wc, slug, worker, start.Receipt.Seq)
	must(err)
	_, err = h.svc.SetStatus(oc, slug, other, domain.StatusIdle)
	must(err)
	question := map[string]any{"op": "follow_up", "id": job, "version": 2, "goal_version": 1, "worker": worker, "request_id": "proof-1", "note": "Can you check @all and @Other in this example?"}
	first := owner(question)
	if first.Receipt.Reused || first.Receipt.Version != 2 || first.Dispatch != nil {
		t.Fatalf("unexpected follow-up receipt: %+v", first.Receipt)
	}
	select {
	case got := <-calls:
		t.Fatalf("resumed a busy session or an unrelated worker: %s", got)
	case <-time.After(150 * time.Millisecond):
	}
	_, err = h.svc.SetStatus(wc, slug, worker, domain.StatusIdle)
	must(err)
	select {
	case got := <-calls:
		if !strings.HasPrefix(got, "codex/general/session-Editor ") || !strings.Contains(got, question["note"].(string)) || !strings.Contains(got, "reply_to_seq") {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing resume for the released worker")
	}
	again := owner(question)
	if !again.Receipt.Reused || again.Receipt.Seq != first.Receipt.Seq {
		t.Fatalf("retry changed receipt: %+v", again.Receipt)
	}
	ref := again.FollowUps[job][0]
	if ref.Delivered || ref.Read || ref.ReplySeq != 0 {
		t.Fatalf("launch alone cannot prove delivery: %+v", ref)
	}
	_, err = h.svc.MarkRead(wc, slug, worker, first.Receipt.Seq)
	must(err)
	release <- struct{}{}
	select {
	case got := <-calls:
		t.Fatalf("duplicate resume: %s", got)
	case <-time.After(200 * time.Millisecond):
	}
}
