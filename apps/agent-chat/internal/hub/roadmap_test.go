package hub_test

import (
	"context"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestRoadmapChannelIsAChecklistLeadsEdit(t *testing.T) {
	h := newChannelHub(t)
	_, lead := h.grant("", "Lead", "lead", "general")
	_, worker := h.grant("", "Coder", "worker", "general")
	created, err := h.svc.EnsureChannel(context.Background(), domain.EnsureChannelInput{
		Channel: domain.Channel{ChannelType: "roadmap"}, Key: "roadmap", Title: "Roadmap",
		Members: []string{lead.Seats["general"], worker.Seats["general"]},
	})
	if err != nil {
		t.Fatal(err)
	}
	slug := created.Room.Slug
	// Each invitation is resolved again so its context holds the new seat.
	refresh := func(a *domain.Access) context.Context {
		fresh, err := h.svc.ResolveAccess(context.Background(), a.Digest)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Digest = a.Digest
		return domain.WithAccess(context.Background(), fresh)
	}
	leadCtx, workerCtx := refresh(lead), refresh(worker)

	items, err := h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{
		{Op: "add", Phase: new("Phase 1"), Title: new("Ship multi-channel waits"), Status: new("done")},
		{Op: "add", Phase: new("Phase 1"), Title: new("Keyed channels"), Details: new("ensure_channel for Leads")},
	})
	if err != nil || len(items) != 2 || items[0].Status != domain.RoadmapDone || items[1].Status != domain.RoadmapPending || items[1].UpdatedBy != "Lead" {
		t.Fatalf("lead could not fill the roadmap: %+v %v", items, err)
	}

	stamp := items[1].UpdatedAt.Format(time.RFC3339Nano)
	change := domain.RoadmapChange{Op: "update", ID: items[1].ID, Details: new("[x] First check"), ExpectedUpdatedAt: &stamp}
	updated, err := h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{change})
	if err != nil || updated[1].Details != "[x] First check" {
		t.Fatalf("expected a check update: %+v %v", updated, err)
	}
	change.Details = new("[ ] Outdated check")
	if _, err = h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{{Op: "add", Title: new("Roll back")}, change}); err == nil {
		t.Fatal("an older editor overwrote a check")
	}
	got, err := h.svc.Roadmap(workerCtx, slug)
	if err != nil || len(got) != 2 || got[1].Details != "[x] First check" {
		t.Fatalf("a rejected check update changed state: %+v %v", got, err)
	}

	// One invalid change rejects the whole batch.
	if _, err := h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{
		{Op: "add", Title: new("Never stored")},
		{Op: "update", ID: items[0].ID, Status: new("finished")},
	}); err == nil {
		t.Fatal("an invalid status was accepted")
	}
	if got, err := h.svc.Roadmap(workerCtx, slug); err != nil || len(got) != 2 {
		t.Fatalf("a rejected batch left changes or the worker cannot read: %+v %v", got, err)
	}

	_, err = h.svc.UpdateRoadmap(workerCtx, slug, []domain.RoadmapChange{{Op: "update", ID: items[1].ID, Status: new("done")}})
	if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrPermissionDenied {
		t.Fatalf("a worker changed the roadmap: %v", err)
	}
	mid := domain.Scope(leadCtx).Seats[slug]
	if _, err := h.svc.CompanyBoard(leadCtx, slug); err == nil {
		t.Fatal("roadmap exposed a separate Work board")
	}
	if _, err := h.svc.CompanyInbox(leadCtx, slug, mid, "fixture"); err == nil {
		t.Fatal("roadmap exposed a Work inbox")
	}
	for _, caller := range []context.Context{context.Background(), leadCtx} {
		if _, err := h.svc.AskUser(caller, domain.AskUserInput{Room: slug, MemberID: mid, Kind: domain.QuestionKindOpen, Questions: []domain.QuestionItemInput{{Prompt: "Question"}}}); err == nil {
			t.Fatal("roadmap accepted a chat question")
		}
	}
	if _, err := h.svc.PostMessage(leadCtx, domain.PostMessageInput{Room: slug, MemberID: mid, Content: "hello"}); err == nil {
		t.Fatal("a roadmap channel took a message")
	}

	items, err = h.svc.UpdateRoadmap(leadCtx, slug, []domain.RoadmapChange{
		{Op: "update", ID: items[1].ID, Status: new("in_progress")},
		{Op: "reopen", ID: items[0].ID},
		{Op: "remove", ID: items[0].ID},
	})
	if err != nil || len(items) != 1 || items[0].Status != domain.RoadmapInProgress || items[0].Details != "[x] First check" {
		t.Fatalf("update and remove went wrong: %+v %v", items, err)
	}
	if _, err := h.svc.UpdateRoadmap(leadCtx, "general", []domain.RoadmapChange{{Op: "add", Title: new("x")}}); err == nil {
		t.Fatal("a chat channel took roadmap items")
	}
}
