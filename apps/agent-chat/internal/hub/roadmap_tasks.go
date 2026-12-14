package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

// taskBoard is the part of a Work channel's board the task list and roadmap links read.
type taskBoard struct {
	Departments []struct {
		ID    string   `json:"id"`
		Name  string   `json:"name"`
		Lead  string   `json:"lead"`
		Staff []string `json:"staff"`
	} `json:"departments"`
	Jobs []struct {
		ID          string `json:"id"`
		Version     int    `json:"version"`
		Title       string `json:"title"`
		Acceptance  string `json:"acceptance"`
		Department  string `json:"department"`
		State       string `json:"state"`
		Worker      string `json:"worker"`
		Reviewer    string `json:"reviewer"`
		Replacement *struct {
			Worker string `json:"worker"`
		} `json:"replacement"`
	} `json:"jobs"`
}

func closedTask(state string) bool { return state == "accepted" || state == "cancelled" }

// boards loads Work boards once per channel; a channel without a project has an empty board.
type boards struct {
	s     *Service
	cache map[string]*taskBoard
}

func (b *boards) get(ctx context.Context, room string) (*taskBoard, error) {
	if tb, ok := b.cache[room]; ok {
		return tb, nil
	}
	view, err := b.s.store.Company(ctx, room)
	if err != nil {
		return nil, err
	}
	tb := &taskBoard{}
	if len(view.Board) > 0 {
		if err := json.Unmarshal(view.Board, tb); err != nil {
			return nil, err
		}
	}
	if b.cache == nil {
		b.cache = map[string]*taskBoard{}
	}
	b.cache[room] = tb
	return tb, nil
}

func (b *boards) task(ctx context.Context, room, id string) (domain.RoadmapTask, bool, error) {
	tb, err := b.get(ctx, room)
	if err != nil {
		return domain.RoadmapTask{}, false, err
	}
	for _, j := range tb.Jobs {
		if j.ID == id {
			return domain.RoadmapTask{Room: room, ID: j.ID, Title: j.Title, State: j.State}, true, nil
		}
	}
	return domain.RoadmapTask{}, false, nil
}

// visible reports whether the caller may see a channel: the owner sees all of them.
func (s *Service) visible(ctx context.Context, room string) bool {
	_, err := s.store.GetRoom(ctx, room)
	return err == nil
}

// decorateRoadmap attaches to each item the tasks made from it in channels the caller may see.
func (s *Service) decorateRoadmap(ctx context.Context, room string, items []domain.RoadmapItem) ([]domain.RoadmapItem, error) {
	links, err := s.store.RoadmapTaskLinks(ctx, room)
	if err != nil || len(links) == 0 {
		return items, err
	}
	b := boards{s: s}
	seen := map[string]bool{}
	byItem := map[string][]domain.RoadmapTask{}
	for _, l := range links {
		show, ok := seen[l.TaskRoom]
		if !ok {
			show = s.visible(ctx, l.TaskRoom)
			seen[l.TaskRoom] = show
		}
		if !show {
			continue
		}
		t, found, err := b.task(domain.WithAccess(ctx, nil), l.TaskRoom, l.TaskID)
		if err != nil {
			return nil, err
		}
		if found {
			byItem[l.Item] = append(byItem[l.Item], t)
		}
	}
	for i := range items {
		items[i].Tasks = byItem[items[i].ID]
	}
	return items, nil
}

// linkedStatus is the status a roadmap item's tasks give it: done once every task that was not
// cancelled is accepted, pending while none has started, otherwise in progress.
func linkedStatus(tasks []domain.RoadmapTask) string {
	var open, accepted, started int
	for _, t := range tasks {
		switch t.State {
		case "cancelled":
		case "accepted":
			accepted++
		case "queued":
			open++
		default:
			open++
			started++
		}
	}
	switch {
	case accepted > 0 && open == 0:
		return domain.RoadmapDone
	case started > 0 || accepted > 0:
		return domain.RoadmapInProgress
	}
	return domain.RoadmapPending
}

// syncRoadmapItems records the status the tasks give each linked item, then tells open roadmap
// views. It reads every link, whoever the caller is: the status belongs to the item.
func (s *Service) syncRoadmapItems(ctx context.Context, room string, items []string) error {
	ctx = domain.WithAccess(ctx, nil)
	links, err := s.store.RoadmapTaskLinks(ctx, room)
	if err != nil {
		return err
	}
	current, err := s.store.Roadmap(ctx, room)
	if err != nil {
		return err
	}
	b := boards{s: s}
	for _, item := range items {
		var tasks []domain.RoadmapTask
		for _, l := range links {
			if l.Item != item {
				continue
			}
			t, found, err := b.task(ctx, l.TaskRoom, l.TaskID)
			if err != nil {
				return err
			}
			if found {
				tasks = append(tasks, t)
			}
		}
		i := slices.IndexFunc(current, func(it domain.RoadmapItem) bool { return it.ID == item })
		if i < 0 || len(tasks) == 0 {
			continue
		}
		if want := linkedStatus(tasks); want != current[i].Status {
			if current, err = s.store.SetRoadmapStatus(ctx, room, item, want); err != nil {
				return err
			}
		}
	}
	s.emit("roadmap.updated", room, current)
	return nil
}

// afterCompanyCommit carries roadmap links from a revised or stopped task to its replacement
// and updates the items whose tasks changed.
func (s *Service) afterCompanyCommit(ctx context.Context, room, task string, change json.RawMessage) {
	var c struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(change, &c)
	ctx = domain.WithAccess(ctx, nil)
	changed := map[string][]string{}
	for _, id := range []string{c.ID, task} {
		if id == "" {
			continue
		}
		links, err := s.store.RoadmapLinksForTask(ctx, room, id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "roadmap links for %s/%s: %v\n", room, id, err)
			return
		}
		for _, l := range links {
			if id == c.ID && task != "" && task != c.ID {
				if err := s.store.LinkRoadmapTask(ctx, store.RoadmapTaskLink{Room: l.Room, Item: l.Item, TaskRoom: room, TaskID: task}); err != nil {
					fmt.Fprintf(os.Stderr, "carry roadmap link to %s/%s: %v\n", room, task, err)
				}
			}
			if !slices.Contains(changed[l.Room], l.Item) {
				changed[l.Room] = append(changed[l.Room], l.Item)
			}
		}
	}
	for roadmap, items := range changed {
		if err := s.syncRoadmapItems(ctx, roadmap, items); err != nil {
			fmt.Fprintf(os.Stderr, "sync roadmap %s: %v\n", roadmap, err)
		}
	}
}

// RoadmapToTask turns a roadmap item into a task in a Work channel's department, acting as the
// owner or as the caller's own seat there, so the board's rules decide who may create it. The
// same request returns the same task; after the item's tasks close, a new request makes a new one.
func (s *Service) RoadmapToTask(ctx context.Context, slug, itemID string, in domain.RoadmapTaskInput) (domain.RoadmapTaskResult, error) {
	var empty domain.RoadmapTaskResult
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return empty, err
	}
	if room.ChannelType != "roadmap" {
		return empty, domain.NewError(domain.ErrInvalidArgument, "This channel has no roadmap.", "")
	}
	a := domain.Scope(ctx)
	if a != nil {
		fresh, err := s.store.ResolveAccess(ctx, a.Digest)
		if err != nil || !fresh.Writable[room.Slug] {
			return empty, domain.NewError(domain.ErrPermissionDenied, "Only Leads and the owner turn roadmap items into tasks.", "")
		}
	}
	items, err := s.store.Roadmap(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	i := slices.IndexFunc(items, func(it domain.RoadmapItem) bool { return it.ID == itemID })
	if i < 0 {
		return empty, domain.NewError(domain.ErrInvalidArgument, "No roadmap item "+itemID+" in this channel.", "")
	}
	item := items[i]
	if item.Status == domain.RoadmapDone {
		return empty, domain.NewError(domain.ErrInvalidArgument, "This item is done. Reopen it before making new tasks from it.", "")
	}
	target, err := s.store.GetRoom(ctx, in.Room)
	if err != nil {
		return empty, err
	}
	if target.ServerID != room.ServerID {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Make tasks in a channel on the roadmap's server.", "")
	}
	if err := checkWorkChannel(target); err != nil {
		return empty, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = item.Title
	}
	writes := in.Writes
	if writes == nil {
		writes = []string{}
	}
	// The request key counts the item's closed tasks, so a retry finds the task it created
	// while a later round after a reopen creates a new one.
	links, err := s.store.RoadmapTaskLinks(domain.WithAccess(ctx, nil), room.Slug)
	if err != nil {
		return empty, err
	}
	b := boards{s: s}
	closed := 0
	for _, l := range links {
		if l.Item != item.ID {
			continue
		}
		t, found, err := b.task(domain.WithAccess(ctx, nil), l.TaskRoom, l.TaskID)
		if err != nil {
			return empty, err
		}
		if found && closedTask(t.State) {
			closed++
		}
	}
	scope, _ := json.Marshal([]any{target.Slug, in.Department, title, strings.TrimSpace(in.Acceptance), writes})
	sum := sha256.Sum256(scope)
	change, err := json.Marshal(map[string]any{
		"op": "create", "department": in.Department, "title": title, "acceptance": in.Acceptance, "writes": writes,
		"request_id": "roadmap:" + item.ID + ":" + strconv.Itoa(closed) + ":" + hex.EncodeToString(sum[:8]),
	})
	if err != nil {
		return empty, err
	}
	var view domain.CompanyView
	if a == nil {
		view, err = s.companyAction(ctx, target.Slug, "", "", true, false, change)
	} else {
		view, err = s.companyAction(ctx, target.Slug, a.Seats[target.Slug], "", false, true, change)
	}
	if err != nil {
		return empty, err
	}
	if view.Receipt == nil || view.Receipt.ID == "" {
		return empty, fmt.Errorf("work channel returned no task")
	}
	id := view.Receipt.ID
	if err := s.store.LinkRoadmapTask(ctx, store.RoadmapTaskLink{Room: room.Slug, Item: item.ID, TaskRoom: target.Slug, TaskID: id}); err != nil {
		return empty, err
	}
	if err := s.syncRoadmapItems(ctx, room.Slug, []string{item.ID}); err != nil {
		return empty, err
	}
	items, err = s.Roadmap(ctx, room.Slug)
	if err != nil {
		return empty, err
	}
	i = slices.IndexFunc(items, func(it domain.RoadmapItem) bool { return it.ID == item.ID })
	if i >= 0 {
		item = items[i]
	}
	return domain.RoadmapTaskResult{Room: target.Slug, ID: id, Item: item, Company: view}, nil
}

// Tasks lists the Work tasks of a server's channels the caller may see. The owner sees every
// channel; an invitation sees its own channels and learns which queued tasks it may claim.
func (s *Service) Tasks(ctx context.Context, serverID string) ([]domain.TaskEntry, error) {
	a := domain.Scope(ctx)
	if a != nil {
		serverID = a.ServerID
	} else if serverID == "" {
		serverID = "home"
	}
	rooms, err := s.store.ListRooms(ctx, false)
	if err != nil {
		return nil, err
	}
	b := boards{s: s}
	roadmaps := map[string][]domain.RoadmapItem{}
	visibleRoadmap := map[string]bool{}
	out := []domain.TaskEntry{}
	for _, r := range rooms {
		if r.ServerID != serverID || r.ChannelType == "roadmap" || r.Feed != nil {
			continue
		}
		tb, err := b.get(ctx, r.Slug)
		if err != nil {
			return nil, err
		}
		if len(tb.Jobs) == 0 {
			continue
		}
		members, err := s.store.ListMembers(ctx, r.Slug, true)
		if err != nil {
			return nil, err
		}
		names := map[string]string{"human_" + r.Slug: "Owner"}
		for _, m := range members {
			names[m.MemberID] = m.DisplayName
		}
		links, err := s.store.RoadmapLinksIntoRoom(domain.WithAccess(ctx, nil), r.Slug)
		if err != nil {
			return nil, err
		}
		seat := ""
		if a != nil {
			seat = a.Seats[r.Slug]
		}
		busy := false
		for _, j := range tb.Jobs {
			if !closedTask(j.State) && seat != "" && (j.Worker == seat || j.Replacement != nil && j.Replacement.Worker == seat) {
				busy = true
			}
		}
		for _, j := range tb.Jobs {
			e := domain.TaskEntry{
				Room: r.Slug, RoomTitle: r.Title, ID: j.ID, Version: j.Version, Title: j.Title, Acceptance: j.Acceptance,
				Department: j.Department, State: j.State, Worker: j.Worker, WorkerName: names[j.Worker],
				Reviewer: j.Reviewer, ReviewerName: names[j.Reviewer],
			}
			for _, d := range tb.Departments {
				if d.ID == j.Department {
					e.DepartmentName = d.Name
					e.CanClaim = j.State == "queued" && seat != "" && !busy && (d.Lead == seat || slices.Contains(d.Staff, seat))
				}
			}
			if i := slices.IndexFunc(links, func(l store.RoadmapTaskLink) bool { return l.TaskID == j.ID }); i >= 0 {
				l := links[i]
				show, ok := visibleRoadmap[l.Room]
				if !ok {
					show = s.visible(ctx, l.Room)
					visibleRoadmap[l.Room] = show
				}
				if show {
					if _, ok := roadmaps[l.Room]; !ok {
						if roadmaps[l.Room], err = s.store.Roadmap(ctx, l.Room); err != nil {
							return nil, err
						}
					}
					for _, it := range roadmaps[l.Room] {
						if it.ID == l.Item {
							e.Roadmap = &domain.TaskSource{Room: l.Room, Item: l.Item, Title: it.Title}
						}
					}
				}
			}
			out = append(out, e)
		}
	}
	return out, nil
}
