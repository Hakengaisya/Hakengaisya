package hub

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func (s *Service) topologyWake(m domain.Member, pending store.PendingWake) *domain.TopologyWake {
	if !m.AutoWake || m.Muted || m.Removed || m.Status == domain.StatusOffline || pending.MemberID != m.MemberID ||
		pending.Room != m.RoomSlug || pending.Seq <= m.LastReadSeq || pending.Seq <= 0 {
		return nil
	}
	receipt := &domain.TopologyWake{Seq: pending.Seq, State: pending.State, VisibleSeq: pending.VisibleSeq}
	switch pending.State {
	case "":
		receipt.State = "unattempted"
	case wakeRunning:
		s.wakeMu.Lock()
		note := s.wakeNotes[m.MemberID]
		s.wakeMu.Unlock()
		if note.State != wakeRunning || pending.Attempt == "" || note.Attempt != pending.Attempt || note.Seq != pending.Seq {
			receipt.State = wakeUnknown
		}
	case wakeFailed, wakeFinished:
	default:
		return nil
	}
	if !pending.RecordedAt.IsZero() {
		receipt.RecordedAt = pending.RecordedAt.UTC().Format(time.RFC3339)
	}
	return receipt
}

func (s *Service) WorkTopology(ctx context.Context, serverID string) (domain.WorkTopology, error) {
	return s.WorkTopologyView(ctx, serverID, true)
}

// WorkTopologyView lets embedded routers omit prepared work when no viewer was authenticated.
func (s *Service) WorkTopologyView(ctx context.Context, serverID string, includeUpcoming bool) (domain.WorkTopology, error) {
	a := domain.Scope(ctx)
	if a != nil {
		if serverID != "" && serverID != a.ServerID {
			return domain.WorkTopology{}, domain.NewError(domain.ErrRoomMismatch, "Select an accessible server.", "")
		}
		serverID = a.ServerID
	} else if serverID == "" {
		serverID = "home"
	}
	rooms, err := s.store.ListRooms(ctx, false)
	if err != nil {
		return domain.WorkTopology{}, err
	}
	// Only use the directory to correlate visible seats. Never project an invitation or its channel list.
	directory, err := s.store.Directory(domain.WithAccess(ctx, nil))
	if err != nil {
		return domain.WorkTopology{}, err
	}
	identities := map[string]string{}
	for _, person := range directory.People {
		if person.ServerID != serverID {
			continue
		}
		id := domain.KeyHash(serverID + "/person/" + person.ID)[:24]
		for slug, seat := range person.Seats {
			if a == nil || a.Seats[slug] != "" {
				identities[seat] = id
			}
		}
	}
	out := domain.WorkTopology{ServerID: serverID, People: []domain.TopologyPerson{}, Rooms: []domain.TopologyRoom{}}
	rows, err := s.store.PendingWakes(ctx)
	if err != nil {
		return domain.WorkTopology{}, err
	}
	pending := make(map[string]store.PendingWake, len(rows))
	for _, row := range rows {
		pending[row.MemberID] = row
	}
	index := map[string]int{}
	for _, room := range rooms {
		if room.ServerID != serverID || room.Archived || room.Feed != nil || room.ChannelType == "roadmap" ||
			room.ChannelType == "announcement" || (a != nil && !a.Allows(room)) {
			continue
		}
		view, err := s.store.Company(ctx, room.Slug)
		if err != nil {
			return domain.WorkTopology{}, err
		}
		members, err := s.store.ListMembers(ctx, room.Slug, false)
		if err != nil {
			return domain.WorkTopology{}, err
		}
		for _, m := range members {
			if m.IsHuman || m.Removed {
				continue
			}
			id := identities[m.MemberID]
			if id == "" {
				id = domain.KeyHash(serverID + "/seat/" + m.MemberID)[:24]
			}
			i, found := index[id]
			if !found {
				i = len(out.People)
				index[id] = i
				out.People = append(out.People, domain.TopologyPerson{ID: id, Name: m.DisplayName})
			}
			roles, invited := view.WorkRoles[m.MemberID]
			chatOnly := managedClient(m.ClientType)
			if chatOnly {
				roles = nil
			} else if !invited {
				roles = domain.WorkRoles
			}
			m = s.withListener(m)
			var delivery *domain.TopologyDelivery
			var workRoles *[]string
			if a == nil || a.Role == "lead" || a.Seats[room.Slug] == m.MemberID {
				visible := append([]string{}, roles...)
				workRoles = &visible
				delivery = &domain.TopologyDelivery{Read: m.LastReadSeq, Delivered: m.LastDeliveredSeq, ListenerStarted: m.ListenerStarted, AutoWake: m.AutoWake,
					Wake: s.topologyWake(m, pending[m.MemberID])}
			}
			out.People[i].Seats = append(out.People[i].Seats, domain.TopologySeat{
				Room: room.Slug, MemberID: m.MemberID, Status: m.Status, Muted: m.Muted, ChatOnly: chatOnly,
				ListenerActive: m.ListenerActive, Delivery: delivery, WorkRoles: workRoles,
				CanExecute: slices.Contains(roles, domain.WorkExecute),
			})
		}
		var board taskBoard
		if len(view.Board) > 0 {
			if err := json.Unmarshal(view.Board, &board); err != nil {
				return domain.WorkTopology{}, err
			}
		}
		var waits map[string]*domain.TaskWait
		if waitViewer(ctx) {
			waits, err = s.taskWaits(ctx, room, &board, members)
			if err != nil {
				return domain.WorkTopology{}, err
			}
		}
		project := projectTopology(room, &board, waits, a)
		if includeUpcoming && view.Revision > 0 && canPreviewWork(a, room) {
			project.Upcoming, err = s.upcomingForBoard(ctx, room, view, &board, members)
			if err != nil {
				return domain.WorkTopology{}, err
			}
		}
		if err := s.store.AttachTopologySources(ctx, room, view.Revision, project.Tasks); err != nil {
			return domain.WorkTopology{}, err
		}
		if err := s.topologyActions(ctx, project, members, view.Revision); err != nil {
			return domain.WorkTopology{}, err
		}
		out.Rooms = append(out.Rooms, project)
	}
	out.Projects, err = s.store.ProjectViews(ctx, serverID)
	if err != nil {
		return domain.WorkTopology{}, err
	}
	if a != nil {
		fresh, err := s.ResolveAccess(ctx, a.Digest)
		if err != nil || fresh.ID != a.ID || fresh.ServerID != a.ServerID || fresh.Role != a.Role ||
			!maps.Equal(fresh.Seats, a.Seats) || !maps.Equal(fresh.Writable, a.Writable) || !slices.Equal(fresh.Work, a.Work) {
			return domain.WorkTopology{}, domain.NewError(domain.ErrRoomMismatch, "Access changed. Refresh Work topology.", "")
		}
	}
	return out, nil
}

func (s *Service) topologyActions(ctx context.Context, project domain.TopologyRoom, members []domain.Member, revision int64) error {
	if len(project.Tasks) == 0 && len(project.Departments) == 0 {
		return nil
	}
	online := make(map[string]bool, len(members))
	for _, m := range members {
		online[m.MemberID] = !m.IsHuman && !m.Removed && !m.Muted && m.Status != domain.StatusOffline && !managedClient(m.ClientType)
	}
	viewer := domain.Scope(ctx)
	canAct := !project.Held && (viewer == nil || online[viewer.Seats[project.Room]])
	if canAct {
		topologyReleases(project, viewer, revision)
	} else {
		for i := range project.Departments {
			project.Departments[i].SeatAction = nil
			project.Departments[i].StaffRevision = nil
		}
	}
	tracked := map[string]*domain.TopologyTask{}
	for i := range project.Tasks {
		task := &project.Tasks[i]
		task.CanAssign = task.CanAssign && canAct
		if task.FollowUp != nil {
			task.FollowUp.CanSend = canAct && online[task.Worker]
			tracked[task.ID] = task
		}
	}
	if len(tracked) == 0 {
		return nil
	}
	refs, err := s.store.OpenFollowUps(ctx, project.Room, revision, "", "")
	if err != nil {
		return err
	}
	for _, ref := range refs {
		t := tracked[ref.Task]
		if t == nil || t.Worker != ref.Worker || t.GoalVersion != ref.GoalVersion || ref.Seq <= 0 {
			continue
		}
		pending := t.FollowUp
		if pending.Count == 0 || ref.Seq < pending.Oldest {
			pending.Oldest = ref.Seq
		}
		pending.Count++
	}
	return nil
}

// A review can release execution capacity while still requiring the employee to stay on the team.
func topologyReleases(project domain.TopologyRoom, viewer *domain.Access, revision int64) {
	if revision < 1 || project.Held || viewer != nil && (!viewer.Writable[project.Room] || !viewer.May(domain.WorkDispatch)) {
		return
	}
	retained := map[string]bool{"": true, project.Director: true}
	for _, t := range project.Tasks {
		if !closedTask(t.State) {
			retained[t.Worker], retained[t.Replacement] = true, true
		}
	}
	for _, team := range project.Departments {
		retained[team.Lead] = true
	}
	for i := range project.Departments {
		team := &project.Departments[i]
		if team.Lead == "" || viewer != nil && viewer.Seats[project.Room] != team.Lead {
			continue
		}
		for _, id := range team.Staff {
			if retained[id] {
				continue
			}
			if team.Release == nil {
				team.Release = &domain.TopologyRelease{Revision: revision}
			}
			team.Release.Members = append(team.Release.Members, id)
		}
	}
}

func topologyDepartments(r domain.Room, tb *taskBoard, viewer *domain.Access) ([]domain.TopologyDepartment, map[string]string) {
	held := roomHeld(r)
	teams := make([]domain.TopologyDepartment, 0, len(tb.Departments))
	leads := map[string]string{"": tb.Director}
	for _, d := range tb.Departments {
		leads[d.ID] = d.Lead
	}
	for _, d := range tb.Departments {
		team := domain.TopologyDepartment{
			ID: d.ID, Name: d.Name, Lead: d.Lead, Parent: d.Parent, Staff: append([]string{}, d.Staff...), Capacity: d.Capacity,
		}
		if req := d.CapacityRequest; req != nil && req.Revision > 0 && d.Capacity != nil && req.Current == *d.Capacity &&
			req.Current > 0 && req.Requested > req.Current && req.Requested <= 1000 && req.Requester != req.Supervisor &&
			req.Requester != "" && req.Requester == d.Lead && req.Supervisor != "" && req.Supervisor == leads[d.Parent] {
			if viewer == nil || viewer.May(domain.WorkDispatch) && (viewer.Seats[r.Slug] == req.Supervisor || viewer.Seats[r.Slug] == req.Requester) {
				team.Requested = req.Requested
			}
		}
		supervisor := leads[d.Parent]
		if !held && d.Capacity != nil && *d.Capacity > 0 && d.Lead != "" && supervisor != "" &&
			(viewer == nil || viewer.Writable[r.Slug] && viewer.May(domain.WorkDispatch)) {
			if (viewer == nil || viewer.Seats[r.Slug] == d.Lead) && len(d.Staff) < *d.Capacity && *d.Capacity <= 1000 {
				team.StaffRevision = &d.CapacityRevision
			}
			manages := viewer == nil || viewer.Seats[r.Slug] == supervisor
			requester := viewer != nil && viewer.Seats[r.Slug] == d.Lead && d.Lead != supervisor
			step := domain.TopologySeatAction{Supervisor: supervisor, Revision: d.CapacityRevision}
			if req := d.CapacityRequest; req == nil {
				if manages {
					step.Operation = "capacity"
				} else if requester && *d.Capacity < 1000 {
					step.Operation = "request_capacity"
				}
			} else if team.Requested > 0 {
				step.Revision = req.Revision
				if manages {
					step.Operation = "review_capacity"
				} else if requester {
					step.Operation = "withdraw_capacity"
				}
			}
			if step.Operation != "" {
				team.SeatAction = &step
			}
		}
		teams = append(teams, team)
	}
	return teams, leads
}

func projectTopology(r domain.Room, tb *taskBoard, waits map[string]*domain.TaskWait, viewer *domain.Access) domain.TopologyRoom {
	out := domain.TopologyRoom{Room: r.Slug, Title: r.Title, Director: tb.Director,
		Held:  roomHeld(r),
		Tasks: []domain.TopologyTask{}}
	if tb.Director != "" || len(tb.Jobs) > 0 || len(tb.Goals) > 0 {
		out.GoalVersion = max(1, len(tb.Goals))
	}
	departments, leads := topologyDepartments(r, tb, viewer)
	out.Departments = departments
	supervisors := map[string]string{}
	for _, d := range tb.Departments {
		supervisors[d.Lead] = leads[d.Parent]
		for _, member := range d.Staff {
			supervisors[member] = d.Lead
		}
	}
	// Keep a completed input or handoff only while a live task references it.
	needed := map[string]bool{}
	for _, j := range tb.Jobs {
		if closedTask(j.State) {
			continue
		}
		for _, id := range j.DependsOn {
			needed[id] = true
		}
		if j.From != "" {
			needed[j.From] = true
		}
	}
	byID := map[string]int{}
	for index, j := range tb.Jobs {
		byID[j.ID] = index
	}
	retired := map[string][]domain.RetiredInput{}
	for _, job := range tb.Jobs {
		if job.State != "queued" {
			continue
		}
		seen := map[string]bool{}
		for _, id := range job.DependsOn {
			if seen[id] {
				continue
			}
			seen[id] = true
			input, ok := retiredInput(tb, byID, job.Department, id)
			if !ok {
				continue
			}
			if input.Replacement == job.ID {
				input.Replacement = ""
			}
			retired[job.ID] = append(retired[job.ID], input)
			if input.Replacement != "" {
				needed[input.Replacement] = true
			}
		}
	}
	holds := tb.queueStatus()
	for i, j := range tb.Jobs {
		if closedTask(j.State) && !needed[j.ID] {
			continue
		}
		hold := holds[j.ID]
		t := domain.TopologyTask{ID: j.ID, Version: j.Version, GoalVersion: max(1, j.GoalVersion), Title: j.Title, State: j.State, Retired: retired[j.ID],
			Department: j.Department, Worker: j.Worker, Reviewer: j.Reviewer,
			PeerReview: j.State == "review" && j.ReviewPolicy.PeerSignoff(j.Reviewer, r.Slug),
			DependsOn:  append([]string{}, j.DependsOn...), From: j.From,
			BlockedBy: hold.BlockedBy, WaitingFor: hold.WaitingFor, DuplicateOf: hold.DuplicateOf}
		if !closedTask(j.State) && j.Dispute == "" {
			lead := leads[j.Department]
			t.CanAssign = j.State == "queued" && j.Worker == "" && !out.Held && j.Department != "" && lead != "" &&
				len(t.WaitingFor) == 0 && t.DuplicateOf == "" && t.BlockedBy == "" && len(t.Retired) == 0 &&
				(viewer == nil || viewer.Writable[r.Slug] && viewer.May(domain.WorkDispatch) && viewer.Seats[r.Slug] == lead)
			t.CanRevise = viewer == nil && (j.State == "assigned" || j.State == "working")
			t.Prior = priorAssignment(tb, byID, i)
			if j.Worker != "" && (j.State == "assigned" || j.State == "working") {
				supervisor := supervisors[j.Worker]
				if viewer == nil || viewer.Writable[r.Slug] && viewer.May(domain.WorkDispatch) && supervisor != "" &&
					supervisor != j.Worker && supervisor == viewer.Seats[r.Slug] {
					t.FollowUp = &domain.TopologyFollowUp{}
				}
			}
		}
		if j.State == "stopping" && j.Replacement != nil {
			t.ChangePending = true
			t.NextGoal = max(1, j.Replacement.GoalVersion)
			t.Replacement = j.Replacement.Worker
		}
		if w := waits[j.ID]; w != nil {
			// Free-form wake diagnostics can contain private client details.
			t.Wait = &domain.TaskWait{For: w.For, Reason: w.Reason, On: w.On, OnName: w.OnName,
				Next: w.Next, Notice: w.Notice, NoticeSeq: w.NoticeSeq, Since: w.Since, QuestionSeq: w.QuestionSeq}
		}
		out.Tasks = append(out.Tasks, t)
	}
	return out
}

// A reuse flag can refer to any previous job. Compare the two specific bindings before reporting continuity.
func priorAssignment(tb *taskBoard, byID map[string]int, index int) *domain.TopologyRevision {
	next := &tb.Jobs[index]
	ref := next.Supersedes
	if ref == nil || ref.ID == "" || ref.Version < 1 || ref.Revision < 1 {
		return nil
	}
	i, ok := byID[ref.ID]
	if !ok || i == index {
		return nil
	}
	old := &tb.Jobs[i]
	change := old.ChangeRequest
	if old.State != "cancelled" || old.Dispute != "" || old.Department != next.Department || old.SupersededBy != next.ID ||
		change == nil || change.Version != ref.Version || change.Revision != ref.Revision {
		return nil
	}
	prior := &domain.TopologyRevision{ID: old.ID, Worker: old.Worker, Version: ref.Version, Revision: ref.Revision}
	if stop := old.StopReceipt; stop != nil {
		if stop.Revision <= change.Revision || old.Version != ref.Version+2 {
			return nil
		}
		prior.StopRevision = stop.Revision
	} else if old.Version != ref.Version+1 {
		return nil
	}
	prior.SameConversation = next.Reuse && old.Worker != "" && old.Worker == next.Worker &&
		old.Binding != "" && old.Binding == next.Binding
	return prior
}

// Follow only confirmed reciprocal links in the original team. This is a suggestion, never an input change.
func retiredInput(tb *taskBoard, byID map[string]int, department, id string) (domain.RetiredInput, bool) {
	ref := domain.RetiredInput{ID: id, Reason: "missing"}
	i, ok := byID[id]
	if !ok || tb.Jobs[i].Department != department || tb.Jobs[i].Dispute != "" {
		return ref, true
	}
	seen := map[string]bool{}
	for {
		job := tb.Jobs[i]
		if seen[job.ID] {
			return ref, true
		}
		seen[job.ID] = true
		switch job.State {
		case "stopping":
			ref.Reason, ref.StoppingTask = "stopping", job.ID
			return ref, true
		case "cancelled":
			ref.Reason = "cancelled"
			next, found := byID[job.SupersededBy]
			if !found || job.SupersededBy == "" {
				return ref, true
			}
			replacement := tb.Jobs[next]
			if replacement.Department != department || replacement.Dispute != "" || replacement.Supersedes == nil || replacement.Supersedes.ID != job.ID {
				return ref, true
			}
			i = next
		case "queued", "assigned", "working", "review", "accepted":
			if job.ID == id {
				return ref, false
			}
			ref.Replacement = job.ID
			return ref, true
		default:
			return ref, true
		}
	}
}
