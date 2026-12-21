package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

// TaskList is shared by the desktop client and list_tasks. Never add a second
// review for a submission that already has a visible decision card.
func (s *Service) TaskList(ctx context.Context, serverID string, includeDecisions bool) (map[string]any, error) {
	return s.taskList(ctx, serverID, includeDecisions, nil)
}

// DesktopTasks collects visible names in the same channel read as the task rows.
func (s *Service) DesktopTasks(ctx context.Context, serverID string) (map[string]any, error) {
	return s.taskList(ctx, serverID, true, make(map[string]map[string]string))
}

func (s *Service) taskList(ctx context.Context, serverID string, includeDecisions bool, rosters map[string]map[string]string) (map[string]any, error) {
	tasks, requests, err := s.taskRows(ctx, serverID, includeDecisions, rosters)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"tasks": tasks}
	if !includeDecisions {
		return result, nil
	}
	follow, err := s.store.PersonalFollowUps(ctx, tasks)
	if err != nil {
		return nil, err
	}
	if len(follow) > 0 {
		result["unanswered_follow_ups"] = follow
	}
	cards, err := s.store.PendingDecisions(ctx, serverID)
	if err != nil {
		return nil, err
	}
	if a := domain.Scope(ctx); a != nil {
		fresh, err := s.ResolveAccess(ctx, a.Digest)
		if err != nil || fresh.ID != a.ID || fresh.ServerID != a.ServerID || fresh.Role != a.Role ||
			!maps.Equal(fresh.Seats, a.Seats) || !maps.Equal(fresh.Writable, a.Writable) || !slices.Equal(fresh.Work, a.Work) {
			return nil, domain.NewError(domain.ErrRoomMismatch, "Access changed. Refresh Tasks.", "")
		}
	}
	type submission struct {
		room, id string
		version  int
	}
	linked := map[submission]bool{}
	for _, card := range cards {
		if card.Task != "" {
			linked[submission{card.Project, card.Task, card.Version}] = true
		}
	}
	for _, t := range tasks {
		if !t.DirectReview || linked[submission{t.Room, t.ID, t.Version}] {
			continue
		}
		card := domain.PendingDecision{Room: t.Room, Project: t.Room, Task: t.ID, Version: t.Version,
			Action: "review", Title: t.Title, Author: t.WorkerName}
		if _, ok := rosters[t.Room][t.Worker]; ok {
			card.AuthorSeat = t.Worker
		}
		cards = append(cards, card)
	}
	result["decisions"] = append(cards, requests...)
	if len(rosters) > 0 {
		result["seat_names"] = rosters
	}
	return result, nil
}

// taskBoard is the part of a Work channel's board the task list and roadmap links read.
type taskBoard struct {
	Goals       []json.RawMessage `json:"goals"`
	Director    string            `json:"director"`
	Departments []struct {
		ID               string   `json:"id"`
		Name             string   `json:"name"`
		Lead             string   `json:"lead"`
		Parent           string   `json:"parent"`
		Staff            []string `json:"staff"`
		Capacity         *int     `json:"capacity"`
		CapacityRevision int      `json:"capacity_revision"`
		CapacityRequest  *struct {
			Revision   int    `json:"revision"`
			Current    int    `json:"current"`
			Requested  int    `json:"requested"`
			Requester  string `json:"requested_by"`
			Supervisor string `json:"supervisor"`
		} `json:"capacity_request"`
	} `json:"departments"`
	Jobs []struct {
		Dispute   string `json:"dispute"`
		Workspace struct {
			PathKey string `json:"path_key"`
		} `json:"workspace"`
		Binding       string `json:"binding"`
		Reuse         bool   `json:"reuse"`
		ChangeRequest *struct {
			Version  int `json:"version"`
			Revision int `json:"revision"`
		} `json:"change_request"`
		StopReceipt *struct {
			Revision int `json:"revision"`
		} `json:"stop_receipt"`
		SupersededBy string `json:"superseded_by"`
		Supersedes   *struct {
			ID       string `json:"id"`
			Version  int    `json:"version"`
			Revision int    `json:"revision"`
		} `json:"supersedes"`
		DependsOn     []string              `json:"depends_on"`
		Result        string                `json:"result"`
		From          string                `json:"from"`
		HandoffOffer  *struct{}             `json:"handoff_offer"`
		MessageSource *domain.MessageSource `json:"message_source"`
		ID            string                `json:"id"`
		RequestID     string                `json:"request_id"`
		Version       int                   `json:"version"`
		GoalVersion   int                   `json:"goal_version"`
		Requirements  json.RawMessage       `json:"requirements,omitempty"`
		Title         string                `json:"title"`
		Acceptance    string                `json:"acceptance"`
		Writes        []string              `json:"writes"`
		Department    string                `json:"department"`
		State         string                `json:"state"`
		Worker        string                `json:"worker"`
		Reviewer      string                `json:"reviewer"`
		SignedBy      string                `json:"signed_by"`
		ReviewPolicy  *domain.ReviewPolicy  `json:"review_policy"`
		Replacement   *struct {
			GoalVersion int      `json:"goal_version"`
			Worker      string   `json:"worker"`
			Department  string   `json:"department"`
			Title       string   `json:"title"`
			Acceptance  string   `json:"acceptance"`
			Writes      []string `json:"writes"`
		} `json:"replacement"`
	} `json:"jobs"`
}

func closedTask(state string) bool { return state == "accepted" || state == "cancelled" }

// Review reserves the submitted paths in queueStatus, not an execution slot.
func (tb *taskBoard) occupiedSeats() map[string]bool {
	occupied := map[string]bool{}
	for _, j := range tb.Jobs {
		switch j.State {
		case "assigned", "working", "stopping":
			if j.Worker != "" {
				occupied[j.Worker] = true
			}
			if j.Replacement != nil && j.Replacement.Worker != "" {
				occupied[j.Replacement.Worker] = true
			}
		}
	}
	return occupied
}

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
	if err := s.store.AttachRoadmapRoutes(ctx, room, items); err != nil {
		return nil, err
	}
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
			t.Round = l.Round
			byItem[l.Item] = append(byItem[l.Item], t)
		}
	}
	for i := range items {
		items[i].Tasks = byItem[items[i].ID]
	}
	return items, nil
}

// RoadmapToTask turns a roadmap item into a task in a Work channel's department, acting as the
// owner or as the caller's own seat there, so the board's rules decide who may create it. The
// same request returns the same task. Replacing cancelled work requires an explicit new request.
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
			return empty, domain.NewError(domain.ErrPermissionDenied, "Only the owner or a member whose access groups allow planning may turn roadmap items into tasks.", "")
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
	if item.Status == domain.RoadmapDone && in.Existing == nil {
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
	if in.Existing != nil {
		if in.Requirements != nil || in.GoalVersion != nil || in.Acceptance != "" || in.Title != "" || in.Department != "" || in.AfterCancel != "" || in.ReviewPolicy != nil || in.Member != "" || in.Writes != nil || in.Constraints != nil {
			return empty, domain.NewError(domain.ErrInvalidArgument, "Existing tasks accept only the task reference and roadmap timestamp.", "")
		}
		source := domain.ChecklistSource{Room: room.Slug, Item: item.ID, Round: item.ReworkCount}
		changed, err := s.store.LinkExistingTask(ctx, source, target.Slug, *in.Existing)
		if err != nil {
			return empty, err
		}
		if changed {
			s.emit("roadmap.updated", room.Slug, []domain.RoadmapItem{})
			s.emit("company.updated", target.Slug, map[string]any{"links_changed": true})
		}
		if !s.StillAllowed(ctx, room.Slug) || !s.StillAllowed(ctx, target.Slug) {
			return empty, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
		}
		updated, err := s.Roadmap(ctx, room.Slug)
		if err != nil {
			return empty, err
		}
		for _, entry := range updated {
			if entry.ID == source.Item {
				return domain.RoadmapTaskResult{Room: target.Slug, ID: in.Existing.ID, Item: entry}, nil
			}
		}
		return empty, domain.NewError(domain.ErrRoomMismatch, "Refresh the roadmap.", "")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = item.Title
	}
	writes := in.Writes
	if writes == nil {
		writes = []string{}
	}
	source := &domain.ChecklistSource{Room: room.Slug, Item: item.ID, Round: item.ReworkCount}
	scope, _ := json.Marshal([]any{target.Slug, in.Department, title, strings.TrimSpace(in.Acceptance), writes})
	sum := sha256.Sum256(scope)
	requestID := "roadmap:" + item.ID + ":" + strconv.Itoa(item.ReworkCount) + ":" + hex.EncodeToString(sum[:8])
	if in.AfterCancel != "" {
		// A delayed retry must never recreate work that its lead intentionally cancelled.
		if err := s.store.VerifyTaskLink(ctx, *source, target.Slug, in.AfterCancel); err != nil {
			return empty, err
		}
		cache := boards{s: s}
		board, err := cache.get(ctx, target.Slug)
		if err != nil {
			return empty, err
		}
		valid := false
		for _, job := range board.Jobs {
			if job.ID == in.AfterCancel && job.State == "cancelled" && (job.RequestID == requestID || strings.HasPrefix(job.RequestID, requestID+":")) {
				valid = true
				break
			}
		}
		if !valid {
			return empty, domain.NewError(domain.ErrInvalidArgument, "Choose the cancelled task for this exact request.", "")
		}
		requestID += ":" + in.AfterCancel
	}
	payload := map[string]any{
		"op": "create", "title": title, "acceptance": in.Acceptance, "writes": writes,
		"request_id": requestID,
	}
	if in.Requirements != nil {
		payload["requirements"] = in.Requirements
	}
	if in.GoalVersion != nil {
		payload["goal_version"] = *in.GoalVersion
	}
	if in.Constraints != nil {
		payload["constraints"] = in.Constraints
	}
	if in.ReviewPolicy != nil {
		if in.ReviewPolicy.Reviewers != nil && len(in.ReviewPolicy.Reviewers) == 0 {
			return empty, domain.NewError(domain.ErrInvalidArgument, "Omit the reviewer list or select eligible members.", "")
		}
		payload["review_policy"] = in.ReviewPolicy
	}
	if in.Department != "" {
		payload["department"] = in.Department
	}
	if in.Member != "" {
		payload["member"] = in.Member
	}
	change, err := json.Marshal(payload)
	if err != nil {
		return empty, err
	}
	var view domain.CompanyView
	if a == nil {
		view, err = s.companyAction(ctx, target.Slug, "", "", true, false, change, source, nil, false)
	} else {
		view, err = s.companyAction(ctx, target.Slug, a.Seats[target.Slug], "", false, true, change, source, nil, false)
	}
	if err != nil {
		return empty, err
	}
	if view.Receipt == nil || view.Receipt.ID == "" {
		return empty, fmt.Errorf("work channel returned no task")
	}
	id := view.Receipt.ID
	if !s.StillAllowed(ctx, room.Slug) || !s.StillAllowed(ctx, target.Slug) {
		return empty, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
	}
	if view.Receipt.Reused {
		var snapshot taskBoard
		if err := json.Unmarshal(view.Board, &snapshot); err != nil {
			return empty, err
		}
		for _, job := range snapshot.Jobs {
			if job.ID == id && job.State == "cancelled" {
				return empty, domain.NewError(domain.ErrTaskCancelled, "Task "+id+" was cancelled. Create a new task to replace it?", id)
			}
		}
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

type taskHold struct {
	WaitingFor  []string
	BlockedBy   string
	DuplicateOf string
}

func taskScopeKey(title, acceptance string, writes []string) string {
	clean := func(v string) string { return strings.Join(strings.FieldsFunc(v, workPolicySpace), " ") }
	paths := make([]string, len(writes))
	for i, w := range writes {
		paths[i] = policyLowerPath(w)
	}
	slices.Sort(paths)
	key, _ := json.Marshal([]any{clean(title), clean(acceptance), paths})
	return string(key)
}

// Match originalTask and claimBlocker in the controller, including separate proposal worktrees.
func (tb *taskBoard) queueStatus() map[string]taskHold {
	first := make(map[[4]string]string)
	held := make(map[string]taskHold)
	var reserved []int
	accepted := make(map[string]string)
	for idx, j := range tb.Jobs {
		if j.State == "accepted" && j.Result != "" && j.Dispute == "" {
			accepted[j.ID] = j.Department
		}
		switch j.State {
		case "assigned", "working", "stopping", "review":
			reserved = append(reserved, idx)
		}
	}
	for _, j := range tb.Jobs {
		if closedTask(j.State) {
			continue
		}
		key := [4]string{j.Department, j.From, j.Dispute, taskScopeKey(j.Title, j.Acceptance, j.Writes)}
		previous := first[key]
		if previous == "" {
			first[key] = j.ID
		}
		if j.State != "queued" {
			continue
		}
		if previous != "" {
			held[j.ID] = taskHold{DuplicateOf: previous}
			continue
		}
		var waiting []string
		for _, id := range j.DependsOn {
			if accepted[id] != j.Department || accepted[id] == "" {
				waiting = append(waiting, id)
			}
		}
		if len(waiting) > 0 {
			held[j.ID] = taskHold{WaitingFor: waiting}
			continue
		}
		for _, idx := range reserved {
			other := tb.Jobs[idx]
			if j.Workspace.PathKey != other.Workspace.PathKey {
				continue
			}
			if writePathsOverlap(j.Writes, other.Writes) {
				held[j.ID] = taskHold{BlockedBy: other.ID}
				break
			}
		}
	}
	return held
}

const outsideReview = "other_department"

// A director can lead multiple departments. Prefer a local reference and keep other reviews anonymous.
func (tb *taskBoard) reviewReservations(index int) map[string]string {
	job := tb.Jobs[index]
	lead, staff, _ := tb.department(job.Department)
	var held map[string]string
	for _, other := range tb.Jobs {
		id := other.Worker
		if other.State != "review" || id == "" || other.Workspace.PathKey != job.Workspace.PathKey ||
			held[id] != "" && held[id] != outsideReview {
			continue
		}
		ref := other.ID
		if other.Department != job.Department {
			if id != lead && !slices.Contains(staff, id) {
				continue
			}
			ref = outsideReview
		}
		if !writePathsOverlap(job.Writes, other.Writes) {
			continue
		}
		if held == nil {
			held = make(map[string]string)
		}
		held[id] = ref
	}
	return held
}

func normalizeScopePath(path string) string {
	return policyLowerPath(strings.TrimRight(strings.ReplaceAll(path, "\\", "/"), "/"))
}

func writePathsOverlap(paths, other []string) bool {
	for _, path := range paths {
		path = normalizeScopePath(path)
		for _, w := range other {
			reserved := normalizeScopePath(w)
			if path == reserved || strings.HasPrefix(path, reserved+"/") || strings.HasPrefix(reserved, path+"/") {
				return true
			}
		}
	}
	return false
}

// Tasks lists the Work tasks of a server's channels the caller may see. The owner sees every
// channel; an invitation sees its own channels and learns which queued tasks it may claim.
func (s *Service) Tasks(ctx context.Context, serverID string) ([]domain.TaskEntry, error) {
	tasks, _, err := s.taskRows(ctx, serverID, false, nil)
	return tasks, err
}

func (s *Service) taskRows(ctx context.Context, serverID string, includeDecisions bool, rosters map[string]map[string]string) ([]domain.TaskEntry, []domain.PendingDecision, error) {
	var requests []domain.PendingDecision
	a := domain.Scope(ctx)
	if a != nil {
		serverID = a.ServerID
	} else if serverID == "" {
		serverID = "home"
	}
	rooms, err := s.store.ListRooms(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	b := boards{s: s}
	roadmaps := map[string][]domain.RoadmapItem{}
	visibleRoadmap := map[string]bool{}
	out := []domain.TaskEntry{}
	for _, r := range rooms {
		if r.ServerID != serverID || r.ChannelType == "roadmap" || r.ChannelType == "announcement" || r.Feed != nil {
			continue
		}
		tb, err := b.get(ctx, r.Slug)
		if err != nil {
			return nil, nil, err
		}
		if len(tb.Jobs) == 0 && (!includeDecisions || len(tb.Departments) == 0) {
			continue
		}
		members, err := s.store.ListMembers(ctx, r.Slug, true)
		if err != nil {
			return nil, nil, err
		}
		names := map[string]string{"human_" + r.Slug: "Owner"}
		var roster map[string]string
		if rosters != nil {
			roster = make(map[string]string)
		}
		for _, m := range members {
			names[m.MemberID] = m.DisplayName
			if roster != nil && !m.IsHuman && !m.Removed && m.MemberID != "" {
				roster[m.MemberID] = m.DisplayName
			}
		}
		seat := ""
		if a != nil {
			for _, m := range members {
				if m.MemberID == a.Seats[r.Slug] && !m.Removed && !m.Muted && m.Status != domain.StatusOffline && !managedClient(m.ClientType) {
					seat = m.MemberID
					break
				}
			}
		}
		firstRequest := len(requests)
		if includeDecisions && (a == nil || seat != "") {
			teams, _ := topologyDepartments(r, tb, a)
			for _, team := range teams {
				if step := team.SeatAction; step != nil && step.Operation == "review_capacity" {
					card := domain.PendingDecision{Room: r.Slug, Department: team.ID, Version: step.Revision,
						Title: team.Name, Author: names[team.Lead], Action: "capacity", Current: *team.Capacity, Requested: team.Requested}
					if _, ok := roster[team.Lead]; ok {
						card.AuthorSeat = team.Lead
					}
					requests = append(requests, card)
				}
			}
		}
		if len(roster) > 0 && (len(tb.Jobs) > 0 || len(requests) > firstRequest) {
			rosters[r.Slug] = roster
		}
		if len(tb.Jobs) == 0 {
			continue
		}
		hints, err := s.store.LinkableTasks(ctx, r.Slug)
		if err != nil {
			return nil, nil, err
		}
		candidates := map[string]domain.RoadmapLinkCandidate{}
		for _, h := range hints {
			candidates[h.Task.ID] = h.Task
		}
		links, err := s.store.RoadmapLinksIntoRoom(domain.WithAccess(ctx, nil), r.Slug)
		if err != nil {
			return nil, nil, err
		}
		busy := tb.occupiedSeats()[seat]
		holds := tb.queueStatus()
		var waits map[string]*domain.TaskWait
		if waitViewer(ctx) {
			if waits, err = s.taskWaits(ctx, r, tb, members); err != nil {
				return nil, nil, err
			}
		}
		for _, j := range tb.Jobs {
			e := domain.TaskEntry{
				Room: r.Slug, RoomTitle: r.Title, ID: j.ID, Version: j.Version, GoalVersion: max(1, j.GoalVersion), Title: j.Title, Acceptance: j.Acceptance,
				Department: j.Department, Requirements: j.Requirements, State: j.State, Worker: j.Worker, WorkerName: names[j.Worker],
				Reviewer: j.Reviewer, ReviewerName: names[j.Reviewer], Wait: waits[j.ID],
			}
			if j.State == "review" && j.Worker != j.Reviewer && !j.ReviewPolicy.PeerSignoff(j.Reviewer, r.Slug) {
				e.DirectReview = a == nil && j.Reviewer == "human_"+r.Slug ||
					a != nil && seat != "" && seat == j.Reviewer && a.May(domain.WorkReview) && a.Writable[r.Slug] &&
						!r.Paused && (r.MaxAutoTurns == 0 || r.AutoTurnsUsed < r.MaxAutoTurns)
			}
			if j.State == "accepted" && j.SignedBy != "" &&
				(!j.ReviewPolicy.PeerSignoff(j.Reviewer, r.Slug) || j.ReviewPolicy.Required == 1) {
				e.Reviewer, e.ReviewerName = j.SignedBy, names[j.SignedBy]
			} else if j.ReviewPolicy.PeerSignoff(j.Reviewer, r.Slug) {
				e.ReviewerName = "Independent peers"
			}
			if j.MessageSource != nil {
				e.MessageSeq = j.MessageSource.Seq
			}
			if candidate, ok := candidates[j.ID]; ok && candidate.Version == j.Version {
				e.LinkCandidate = &candidate
			}
			if j.State == "queued" {
				hold := holds[j.ID]
				e.BlockedBy, e.DuplicateOf, e.WaitingFor = hold.BlockedBy, hold.DuplicateOf, hold.WaitingFor
				e.AwaitingLead = j.From != "" && j.HandoffOffer == nil
			}
			for _, d := range tb.Departments {
				if d.ID == j.Department {
					e.DepartmentName = d.Name
					eligible := d.Lead == seat || !e.AwaitingLead && slices.Contains(d.Staff, seat)
					e.CanClaim = j.State == "queued" && len(e.WaitingFor) == 0 && e.BlockedBy == "" && e.DuplicateOf == "" && seat != "" && eligible && !busy && !r.Paused &&
						(r.MaxAutoTurns == 0 || r.AutoTurnsUsed < r.MaxAutoTurns) && a.Writable[r.Slug] &&
						a.May(domain.WorkExecute) && (!e.AwaitingLead || a.May(domain.WorkDispatch)) &&
						(j.ReviewPolicy == nil || !slices.Contains(j.ReviewPolicy.Reviewers, seat))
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
							return nil, nil, err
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
	return out, requests, nil
}
