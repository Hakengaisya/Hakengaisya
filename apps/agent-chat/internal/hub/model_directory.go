package hub

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func (s *Service) ModelDirectory(ctx context.Context) (domain.ModelDirectory, error) {
	var empty domain.ModelDirectory
	if domain.Scope(ctx) != nil {
		return empty, domain.NewError(domain.ErrPermissionDenied, "Only the owner can view model connections.", "")
	}
	directory, err := s.store.Directory(ctx)
	if err != nil {
		return empty, err
	}
	channels, err := s.store.ListRooms(ctx, false)
	if err != nil {
		return empty, err
	}
	seats, err := s.store.InventorySeats(ctx)
	if err != nil {
		return empty, err
	}
	out := domain.ModelDirectory{ObservedAt: time.Now().UTC(), Entries: []domain.ModelEntry{}}
	servers := map[string]string{}
	for _, server := range directory.Servers {
		servers[server.ID] = server.Name
	}
	rooms := map[string]domain.Room{}
	for _, r := range channels {
		rooms[r.Slug] = r
	}
	entries := map[string]int{}
	writable := map[string]bool{}
	for _, person := range directory.People {
		e := domain.ModelEntry{ID: domain.KeyHash("inventory/access/" + person.ID)[:24],
			Name: person.Name, ServerID: person.ServerID, Server: servers[person.ServerID], Kind: "invitation", Role: person.Role,
			Work: append([]string{}, person.Work...), Groups: []string{}, Seats: []domain.ModelSeat{}}
		for _, g := range directory.Groups {
			if g.ServerID != person.ServerID || !slices.Contains(g.AccessIDs, person.ID) {
				continue
			}
			e.Groups = append(e.Groups, g.Name)
			e.Speech = domain.StrongerSpeech(e.Speech, g.Speech)
			e.Wake = domain.StrongerWake(e.Wake, g.Wake)
		}
		if e.Speech == "" {
			e.Speech = domain.SpeechFree
		}
		if e.Wake == "" {
			e.Wake = domain.WakeNormal
		}
		slices.Sort(e.Groups)
		for slug, id := range person.Seats {
			if r, ok := rooms[slug]; ok && person.Allows(r) {
				entries[id] = len(out.Entries)
				writable[id] = person.Writable[slug]
			}
		}
		out.Entries = append(out.Entries, e)
	}
	loads := make(map[string]map[string]*domain.ModelWork)
	positions := make(map[string]map[string][]string)
	for _, row := range seats {
		m := s.withListener(row.Member)
		r, ok := rooms[m.RoomSlug]
		if !ok {
			continue
		}
		client, _, supports := SupportsAutoResume(m.ClientType)
		if !supports {
			client = domain.NormalizeClientType(m.ClientType)
		}
		seat := domain.ModelSeat{Room: r.Slug, Channel: r.Title, ChannelType: r.ChannelType, Client: client,
			Status: m.Status, Listener: m.ListenerActive, Muted: m.Muted, AutoWake: m.AutoWake, Held: roomHeld(r),
			TurnsUsed: r.AutoTurnsUsed, TurnLimit: r.MaxAutoTurns,
			Bound: row.Bound && m.ClientType != invitedClient, ResumeSupported: supports,
			Writable: writable[m.MemberID], WorkChannel: checkWorkChannel(r) == nil && !managedClient(m.ClientType), ReplyMode: r.ReplyMode}
		if row.Local {
			seat.Model, seat.Effort = directoryOptions(row)
			seat.Writable = true
			seat.WorkChannel = false
			out.Entries = append(out.Entries, domain.ModelEntry{
				ID: domain.KeyHash("inventory/local/" + m.MemberID)[:24], Name: m.DisplayName, Server: servers[r.ServerID],
				ServerID: r.ServerID, Kind: "local", Role: "chat", Work: []string{}, Wake: domain.WakeNormal, Speech: domain.SpeechFree,
				Groups: []string{}, Seats: []domain.ModelSeat{seat}})
		} else if index, ok := entries[m.MemberID]; ok && out.Entries[index].ServerID == r.ServerID {
			entry := &out.Entries[index]
			seat.AccessKind = "direct"
			seat.CommentsEnabled = r.ChannelType == "announcement" && r.Feed == nil && r.CommentsEnabled
			if r.Feed != nil {
				seat.Writable = false
				if r.Feed.Shared {
					seat.AccessKind = "shared_feed"
				} else {
					seat.AccessKind = "project_feed"
					seat.SourceRoom = r.Feed.Source
				}
			}
			if seat.WorkChannel {
				if _, loaded := loads[r.Slug]; !loaded {
					board, err := (&boards{s: s}).get(ctx, r.Slug)
					if err != nil {
						return empty, err
					}
					loads[r.Slug] = directoryWork(board, r.Slug)
					positions[r.Slug] = directoryPositions(board)
				}
				seat.Positions = positions[r.Slug][m.MemberID]
				seat.Tasks = loads[r.Slug][m.MemberID]
				if seat.Tasks == nil {
					seat.Tasks = &domain.ModelWork{}
				}
			}
			entry.Seats = append(entry.Seats, seat)
		}
	}
	slices.SortStableFunc(out.Entries, func(a, b domain.ModelEntry) int {
		if a.Server != b.Server {
			return strings.Compare(a.Server, b.Server)
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

func directoryPositions(board *taskBoard) map[string][]string {
	result := map[string][]string{}
	add := func(id, role string) {
		if id != "" && !slices.Contains(result[id], role) {
			result[id] = append(result[id], role)
		}
	}
	add(board.Director, "director")
	for _, team := range board.Departments {
		add(team.Lead, "lead")
		for _, id := range team.Staff {
			add(id, "staff")
		}
	}
	return result
}

func directoryWork(board *taskBoard, room string) map[string]*domain.ModelWork {
	out := map[string]*domain.ModelWork{}
	load := func(id string) *domain.ModelWork {
		if out[id] == nil {
			out[id] = &domain.ModelWork{}
		}
		return out[id]
	}
	for _, job := range board.Jobs {
		if job.Worker == "" {
			continue
		}
		switch job.State {
		case "assigned":
			load(job.Worker).Assigned++
		case "working":
			load(job.Worker).Working++
		case "stopping":
			load(job.Worker).Stopping++
			if next := job.Replacement; next != nil && next.Worker != "" && next.Worker != job.Worker {
				load(next.Worker).Reserved++
			}
		case "review":
			load(job.Worker).Submitted++
			if job.Reviewer != "" && job.Reviewer != job.Worker && !job.ReviewPolicy.PeerSignoff(job.Reviewer, room) {
				load(job.Reviewer).Reviews++
			}
		}
	}
	return out
}

func directoryOptions(row store.InventorySeat) (string, string) {
	client, _, ok := SupportsAutoResume(row.Member.ClientType)
	if !ok || !managedClient(row.Member.ClientType) {
		return "", ""
	}
	model := row.Model
	lower := strings.ToLower(model)
	for _, prefix := range []string{"hkw_", "hko_", "hkd_", "sk-", "ghp_", "github_pat_", "glpat-", "gsk_", "xoxb-", "ya29.", "akia"} {
		if strings.HasPrefix(lower, prefix) {
			model = ""
			break
		}
	}
	if strings.Contains(model, ":/") || strings.Contains(model, ":\\") {
		model = ""
	}
	if _, _, err := agentOptions(CLIRequest{Client: client, Model: model, Effort: row.Effort}); err != nil {
		return "", ""
	}
	return model, row.Effort
}
