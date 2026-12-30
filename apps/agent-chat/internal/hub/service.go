package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/agent-chat/agent-chat/internal/store"
)

// Service is the single state coordinator for AgentChat, orchestrating SQLite persistence,
// in-memory waiter wakeups, presence lifecycles, and live WebSocket broadcasts.
type Service struct {
	store  *store.Store
	broker *EventBroker
	arena  arenaState

	mu      sync.RWMutex
	hubURL  string
	exePath string

	waiterMu      sync.Mutex
	waiterCounts  map[string]int
	listeners     map[string]*listenerState
	questionWaits map[string]map[int64]bool
	// toldChannels holds, per seat, the invitation's channel seats its client last learned of.
	toldChannels map[string]string

	wakeMu                 sync.Mutex
	wakeInFlight           map[string]bool
	wakePendingSeq         map[string]int64
	wakeLastRun            map[string]time.Time
	wakeTimers             map[string]*time.Timer
	wakeConflictRetries    map[string]int
	wakeNotes              map[string]wakeNote // each seat's last resume attempt since this Hub started
	wakeDebounce           time.Duration
	wakeCooldown           time.Duration
	wakeConflictBaseDelay  time.Duration
	wakeConflictMaxRetries int
	resumeRunner           ResumeRunner
	stopping               bool

	workerMu sync.Mutex
	workers  map[string]*codexWorker

	typingMu sync.Mutex
	typing   map[string]map[string]domain.TypingEvent

	sessionMu              sync.RWMutex
	activeSessionsProvider func() map[string]bool

	idleAfter           time.Duration
	offlineAfter        time.Duration
	spawnApprovalPolicy SpawnApprovalPolicy
	spawnEnv            func() []string
	sessionHome         string
}

func (s *Service) SetActiveSessionsProvider(fn func() map[string]bool) {
	s.sessionMu.Lock()
	s.activeSessionsProvider = fn
	s.sessionMu.Unlock()
}

func (s *Service) snapshotActiveSessions() map[string]bool {
	s.sessionMu.RLock()
	fn := s.activeSessionsProvider
	s.sessionMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (s *Service) SetRuntimeInfo(hubURL, exePath string) {
	s.mu.Lock()
	s.hubURL = hubURL
	s.exePath = exePath
	s.mu.Unlock()
}

type Option func(*Service)

func WithPresenceTimeouts(idleAfter, offlineAfter time.Duration) Option {
	return func(s *Service) {
		if idleAfter > 0 {
			s.idleAfter = idleAfter
		}
		if offlineAfter > 0 {
			s.offlineAfter = offlineAfter
		}
	}
}

func NewService(st *store.Store, opts ...Option) *Service {
	svc := &Service{
		store:                  st,
		broker:                 NewEventBroker(),
		waiterCounts:           make(map[string]int),
		listeners:              make(map[string]*listenerState),
		questionWaits:          make(map[string]map[int64]bool),
		toldChannels:           make(map[string]string),
		wakeInFlight:           make(map[string]bool),
		wakePendingSeq:         make(map[string]int64),
		wakeLastRun:            make(map[string]time.Time),
		wakeTimers:             make(map[string]*time.Timer),
		wakeConflictRetries:    make(map[string]int),
		wakeNotes:              make(map[string]wakeNote),
		wakeDebounce:           4 * time.Second,
		wakeCooldown:           15 * time.Second,
		wakeConflictBaseDelay:  15 * time.Second,
		wakeConflictMaxRetries: 3,
		workers:                make(map[string]*codexWorker),
		typing:                 make(map[string]map[string]domain.TypingEvent),
		idleAfter:              3 * time.Minute,
		offlineAfter:           20 * time.Minute,
		// Company rooms never grant spawned clients more permission than their host configuration.
		spawnApprovalPolicy: SpawnApprovalInheritHost,
		spawnEnv:            memberEnvironment,
	}
	for _, o := range opts {
		o(svc)
	}
	return svc
}

func (s *Service) Broker() *EventBroker {
	return s.broker
}

// StartPresenceReaper periodically degrades silent AI members without active waiters to idle/offline.
func (s *Service) StartPresenceReaper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.reapOnce(ctx)
			}
		}
	}()
}

func (s *Service) reapOnce(ctx context.Context) {
	s.pruneExpiredTyping()
	sessions := s.snapshotActiveSessions()
	changed, err := s.store.ReapWithWaiters(ctx, s.isWaiting, sessions, s.idleAfter, s.offlineAfter)
	if err != nil || len(changed) == 0 {
		return
	}
	roomsTouched := make(map[string]struct{})
	for _, m := range changed {
		if m.Status == domain.StatusOffline {
			s.onMemberWentOffline(m)
		}
		s.emit("member.updated", m.RoomSlug, m)
		roomsTouched[m.RoomSlug] = struct{}{}
		if !m.Status.IsActive() {
			s.onMemberBecameIdle(ctx, m)
		}
	}
	for slug := range roomsTouched {
		if r, err := s.store.GetRoom(ctx, slug); err == nil {
			s.emit("room.updated", slug, r)
		}
	}
}

func (s *Service) enterWait(memberID string) int {
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	s.waiterCounts[memberID]++
	return s.waiterCounts[memberID]
}

func (s *Service) leaveWait(memberID string) int {
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	if s.waiterCounts[memberID] <= 1 {
		delete(s.waiterCounts, memberID)
		return 0
	}
	s.waiterCounts[memberID]--
	return s.waiterCounts[memberID]
}

func (s *Service) isWaiting(memberID string) bool {
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	return s.waiterCounts[memberID] > 0
}

func (s *Service) emit(evType, roomSlug string, payload any) {
	if m, ok := payload.(domain.Member); ok {
		payload = s.withListener(m)
	}
	s.broker.Broadcast(domain.WSEvent{
		Type:     evType,
		RoomSlug: roomSlug,
		TS:       time.Now().UTC(),
		Payload:  payload,
	})
}

// EmitEvent broadcasts an extension WebSocket event through the Hub's event broker.
func (s *Service) EmitEvent(eventType, roomSlug string, payload any) {
	s.emit(eventType, roomSlug, payload)
}

// --- Rooms ---

func (s *Service) ListRooms(ctx context.Context, includeArchived bool) ([]domain.Room, error) {
	return s.store.ListRooms(ctx, includeArchived)
}

func (s *Service) ListRoomsWithMatch(ctx context.Context, includeArchived bool, callerWorkspace string) (domain.ListRoomsResult, error) {
	rooms, err := s.store.ListRooms(ctx, includeArchived)
	if err != nil {
		return domain.ListRoomsResult{}, err
	}
	return domain.MatchRoomsForWorkspace(rooms, callerWorkspace), nil
}

func (s *Service) GetRoom(ctx context.Context, slug string) (domain.Room, error) {
	return s.store.GetRoom(ctx, slug)
}

func (s *Service) CreateRoom(ctx context.Context, in domain.CreateRoomInput) (domain.Room, error) {
	r, err := s.store.CreateRoom(ctx, in)
	if err != nil {
		return domain.Room{}, err
	}
	s.emit("room.created", r.Slug, r)
	if len(in.AccessIDs) > 0 {
		s.emit("workspace.changed", "", struct{}{})
	}
	return r, nil
}

func (s *Service) UpdateRoom(ctx context.Context, slug string, in domain.UpdateRoomInput) (domain.Room, error) {
	r, _, err := s.UpdateRoomWithHandoffs(ctx, slug, in)
	return r, err
}

func (s *Service) UpdateRoomWithHandoffs(ctx context.Context, slug string, in domain.UpdateRoomInput) (domain.Room, []string, error) {
	var changes store.AccessChanges
	r, ev, err := s.store.UpdateRoomWithChanges(ctx, slug, in, &changes)
	s.stopDetachedSeats(changes.Detached)
	if err != nil {
		return domain.Room{}, nil, err
	}
	s.emit("room.updated", r.Slug, r)
	if in.Channel != nil || in.Archived != nil {
		s.emit("workspace.changed", "", struct{}{})
	}
	if !r.Archived && !r.Paused && (in.Paused != nil || in.Archived != nil || in.MaxAutoTurns != nil || in.FollowServer || in.ResetAutoTurns) {
		if err := s.restoreWakes(ctx, r.Slug); err != nil {
			fmt.Fprintf(os.Stderr, "%s wake recovery on room update: %v\n", profile.Current.AppName, err)
		}
	}
	if ev != "" {
		s.broker.NotifyRoom(r.Slug, WaitSignal{
			IsControl: true,
			Event:     ev,
		})
	}
	if domain.Scope(ctx) != nil {
		return r, nil, nil
	}
	return r, changes.HandoffRooms, nil
}

func (s *Service) DeleteRoom(ctx context.Context, slug string) error {
	return s.DeleteRoomAt(ctx, slug, "")
}

func (s *Service) DeletionPreview(ctx context.Context, slug string) (domain.DeletionPreview, error) {
	return s.store.DeletionPreview(ctx, slug)
}

func (s *Service) DeleteRoomAt(ctx context.Context, slug, expected string) error {
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return err
	}
	var changes store.AccessChanges
	if err := s.store.DeleteRoomWithChanges(ctx, norm, expected, &changes); err != nil {
		return err
	}
	s.stopDetachedSeats(changes.Detached)
	s.workerMu.Lock()
	for id, w := range s.workers {
		if w.binding.RoomSlug == norm {
			w.stop()
			delete(s.workers, id)
		}
	}
	s.workerMu.Unlock()
	s.emit("room.deleted", norm, map[string]string{"slug": norm})
	s.emit("workspace.changed", "", struct{}{})
	return nil
}

// --- Members & Presence ---

func summarizeRooms(rooms []domain.Room, excludeSlug string) []domain.RoomSummary {
	out := make([]domain.RoomSummary, 0, len(rooms))
	for _, r := range rooms {
		if r.Slug == excludeSlug {
			continue
		}
		out = append(out, domain.RoomSummary{
			Slug:       r.Slug,
			Title:      r.Title,
			Workspace:  r.Workspace,
			Workspaces: r.Workspaces,
		})
	}
	return out
}

func (s *Service) JoinRoom(ctx context.Context, in domain.JoinRoomInput) (domain.JoinRoomResult, error) {
	var unbound *domain.JoinRoomInput
	reported, name := in, ""
	a := domain.Scope(ctx)
	if a != nil {
		id := a.Seats[in.Room]
		if id == "" || in.MemberID != "" && in.MemberID != id || in.JoinCode != "" {
			return domain.JoinRoomResult{}, domain.NewError(domain.ErrInvalidArgument, "Use your assigned channel and identity.", "")
		}
		name = a.Name
		// An unnamed invitation takes the name its client reports. The store claims it inside
		// the join, so a refused join neither names the invitation nor announces a rename.
		claim := name == ""
		if claim {
			reportedName, err := domain.ValidateDisplayName(in.AgentName)
			if err != nil {
				return domain.JoinRoomResult{}, domain.NewError(domain.ErrInvalidArgument, "This invitation has no name yet.", "Join with agent_name set to the name you want to use.")
			}
			name = reportedName
		}
		in, unbound = scopedJoin(a, id, name, in)
		if claim {
			in.ClaimAccess = a.ID
			if unbound != nil {
				unbound.ClaimAccess = a.ID
			}
		}
	}
	verifiedByCode := false
	if strings.TrimSpace(in.JoinCode) != "" {
		codeRoom, err := s.store.GetRoomByJoinCode(ctx, in.JoinCode)
		if err != nil {
			return domain.JoinRoomResult{}, err
		}
		if strings.TrimSpace(in.Room) != "" {
			normSlug, err := domain.ValidateSlug(in.Room)
			if err != nil {
				return domain.JoinRoomResult{}, err
			}
			if normSlug != codeRoom.Slug {
				de := domain.NewError(
					domain.ErrRoomMismatch,
					fmt.Sprintf("join_code %s belongs to #%s (%s), not #%s", codeRoom.JoinCode, codeRoom.Slug, codeRoom.Title, normSlug),
					fmt.Sprintf("Call join_room(room=%q, join_code=%q, ...) to enter the room matching this join code.", codeRoom.Slug, codeRoom.JoinCode),
				)
				de.Details = map[string]any{
					"target_room":    normSlug,
					"resolved_room":  codeRoom.Slug,
					"resolved_title": codeRoom.Title,
					"join_code":      codeRoom.JoinCode,
				}
				return domain.JoinRoomResult{}, de
			}
		} else {
			in.Room = codeRoom.Slug
		}
		verifiedByCode = true
	}

	if strings.TrimSpace(in.Room) == "" {
		return domain.JoinRoomResult{}, domain.NewError(
			domain.ErrInvalidArgument,
			"room or join_code is required",
			"Call list_rooms(workspace=...) first to find the matching room, or pass join_code from the Web UI.",
		)
	}

	targetRoom, err := s.store.GetRoom(ctx, in.Room)
	if err != nil {
		return domain.JoinRoomResult{}, err
	}
	in.Room = targetRoom.Slug

	var (
		joinWarning      string
		otherActiveRooms []domain.RoomSummary
	)

	if !in.IsHuman && !in.Force && !verifiedByCode {
		rebinding, rErr := s.store.HasRebindableMember(ctx, targetRoom.Slug, in)
		if rErr != nil {
			return domain.JoinRoomResult{}, rErr
		}
		if !rebinding {
			activeRooms, lErr := s.store.ListRooms(ctx, false)
			if lErr != nil {
				return domain.JoinRoomResult{}, lErr
			}
			callerWS := strings.TrimSpace(in.Workspace)
			targetScore, _ := domain.ScoreRoomForWorkspace(targetRoom, callerWS)
			matchRes := domain.MatchRoomsForWorkspace(activeRooms, callerWS)
			allSummaries := summarizeRooms(activeRooms, "")
			otherSummaries := summarizeRooms(activeRooms, targetRoom.Slug)

			var recRoom *domain.Room
			if matchRes.RecommendedRoom != "" && matchRes.RecommendedRoom != targetRoom.Slug {
				for i := range activeRooms {
					if activeRooms[i].Slug == matchRes.RecommendedRoom {
						recRoom = &activeRooms[i]
						break
					}
				}
			}

			// Guard A: target room has an explicit bound workspace.
			if strings.TrimSpace(targetRoom.Workspace) != "" {
				if callerWS == "" {
					de := domain.NewError(
						domain.ErrRoomMismatch,
						fmt.Sprintf("room #%s (%s) is bound to workspace %q; pass your workspace path or join_code to enter", targetRoom.Slug, targetRoom.Title, targetRoom.Workspace),
						fmt.Sprintf("Pass workspace=%q, pass the room's join_code, or set force=true if you intentionally want to join #%s from another workspace.", targetRoom.Workspace, targetRoom.Slug),
					)
					de.Details = map[string]any{
						"target_room":      targetRoom.Slug,
						"target_title":     targetRoom.Title,
						"target_workspace": targetRoom.Workspace,
						"active_rooms":     allSummaries,
					}
					return domain.JoinRoomResult{}, de
				}
				if !domain.WorkspaceMatches(targetRoom.Workspace, callerWS) {
					hint := fmt.Sprintf("Pass the room's join_code or force=true if you intentionally want #%s from workspace %q.", targetRoom.Slug, callerWS)
					if recRoom != nil {
						hint = fmt.Sprintf("Call join_room(room=%q, workspace=%q, ...) to join matching room #%s (%s), or pass join_code / force=true to override.", recRoom.Slug, callerWS, recRoom.Slug, recRoom.Title)
					}
					de := domain.NewError(
						domain.ErrRoomMismatch,
						fmt.Sprintf("workspace %q does not match #%s (%s, bound to %q)", callerWS, targetRoom.Slug, targetRoom.Title, targetRoom.Workspace),
						hint,
					)
					details := map[string]any{
						"target_room":      targetRoom.Slug,
						"target_title":     targetRoom.Title,
						"target_workspace": targetRoom.Workspace,
						"caller_workspace": callerWS,
						"active_rooms":     allSummaries,
					}
					if recRoom != nil {
						details["recommended_room"] = recRoom.Slug
						details["recommended_title"] = recRoom.Title
						details["match_reason"] = matchRes.MatchReason
					}
					de.Details = details
					return domain.JoinRoomResult{}, de
				}
			}

			// Guard B: caller's workspace strongly matches a different active room while target room does not.
			if callerWS != "" && targetScore == 0 && recRoom != nil {
				recScore, recReason := domain.ScoreRoomForWorkspace(*recRoom, callerWS)
				if recScore >= 90 || (recScore >= 50 && (targetRoom.Slug == domain.DefaultRoomSlug || len(targetRoom.Workspaces) > 0)) {
					de := domain.NewError(
						domain.ErrRoomMismatch,
						fmt.Sprintf("wrong room? workspace %q matches #%s (%s) via %s, not #%s (%s)", callerWS, recRoom.Slug, recRoom.Title, recReason, targetRoom.Slug, targetRoom.Title),
						fmt.Sprintf("Call join_room(room=%q, workspace=%q, ...) to join the matching room, or pass join_code / force=true if you intentionally want #%s.", recRoom.Slug, callerWS, targetRoom.Slug),
					)
					de.Details = map[string]any{
						"target_room":       targetRoom.Slug,
						"target_title":      targetRoom.Title,
						"caller_workspace":  callerWS,
						"recommended_room":  recRoom.Slug,
						"recommended_title": recRoom.Title,
						"match_reason":      recReason,
						"active_rooms":      allSummaries,
					}
					return domain.JoinRoomResult{}, de
				}
			}

			// Guard C: soft warning when entering #general as a brand-new member while other active rooms exist and workspace did not match #general.
			if targetRoom.Slug == domain.DefaultRoomSlug && len(otherSummaries) > 0 && targetScore == 0 {
				otherNames := make([]string, 0, len(otherSummaries))
				for _, o := range otherSummaries {
					otherNames = append(otherNames, fmt.Sprintf("#%s (%s)", o.Slug, o.Title))
				}
				joinWarning = fmt.Sprintf(
					"Multiple active rooms exist (%s). Verify you intended #%s (%s) before introducing yourself; pass workspace or join_code on join_room to avoid entering the wrong room.",
					strings.Join(otherNames, ", "), targetRoom.Slug, targetRoom.Title,
				)
				otherActiveRooms = otherSummaries
			}
		}
	}

	if a != nil && targetRoom.Feed != nil {
		in.ClientType, in.ConversationRef, in.Workspace, in.BindAccess, in.AutoWake = "", "", "", "", false
		unbound = nil
	}
	if in.AutoWake && !in.IsHuman {
		if err := s.validateAutoWakeConfig(in.ClientType, in.ConversationRef); err != nil {
			return domain.JoinRoomResult{}, err
		}
	}

	res, fellBack, err := s.seatJoin(ctx, in, unbound)
	if err != nil {
		return domain.JoinRoomResult{}, err
	}
	if in.ClaimAccess != "" {
		// Another session may have named the invitation first; its name stands.
		name = res.Member.DisplayName
		s.emitRenamed(ctx, res.Renamed)
	}
	if fellBack {
		joinWarning = "Your seat holds a position on the project board, so the reported client binding was not applied. Ask the owner to bind it."
	}
	res.JoinWarning = joinWarning
	if !managedClient(res.Member.ClientType) || !res.Member.AutoWake {
		s.closeWorker(res.Member.MemberID)
	}
	res.OtherActiveRooms = otherActiveRooms
	s.resetListener(res.Member.MemberID)
	res.Member = s.withListener(res.Member)
	for i, m := range res.Members {
		res.Members[i] = s.withListener(m)
	}
	res.EtiquetteHint = domain.WatchHint + domain.RoomDecisionHint + res.EtiquetteHint
	s.emit("member.joined", res.Room.Slug, res.Member)
	s.emit("room.updated", res.Room.Slug, res.Room)
	if a != nil {
		res.Channels = s.joinChannels(ctx, a, name, reported, res.Member)
		res.EtiquetteHint = domain.InvitationWatchHint
		res.Groups, err = s.store.InvitationGroups(ctx)
		if err != nil {
			return domain.JoinRoomResult{}, err
		}
	}
	return res, nil
}

func (s *Service) LeaveRoom(ctx context.Context, slug, memberID string) (domain.Member, error) {
	m, err := s.store.LeaveRoom(ctx, slug, memberID)
	if err != nil {
		return domain.Member{}, err
	}
	s.onMemberWentOffline(m)
	s.emit("member.updated", m.RoomSlug, m)
	if r, err := s.store.GetRoom(ctx, m.RoomSlug); err == nil {
		s.emit("room.updated", r.Slug, r)
	}
	s.onMemberBecameIdle(ctx, m)
	return m, nil
}

func (s *Service) WhoIsOnline(ctx context.Context, slug string) (domain.Room, []domain.Member, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return domain.Room{}, nil, err
	}
	members, err := s.store.ListMembers(ctx, room.Slug, false)
	if err != nil {
		return domain.Room{}, nil, err
	}
	for i, m := range members {
		members[i] = s.withListener(m)
	}
	return room, members, nil
}

func (s *Service) UpdateMember(ctx context.Context, slug, memberID string, in domain.UpdateMemberInput) (domain.Member, error) {
	if a := domain.Scope(ctx); a != nil {
		return s.renameSelf(ctx, a, slug, memberID, in)
	}
	if in.AutoWake != nil && *in.AutoWake {
		cur, gErr := s.store.GetMember(ctx, slug, memberID)
		if gErr != nil {
			return domain.Member{}, gErr
		}
		effClient := cur.ClientType
		if in.ClientType != nil {
			effClient = domain.NormalizeClientType(*in.ClientType)
		}
		effRef := cur.ConversationRef
		if in.ConversationRef != nil {
			effRef = strings.TrimSpace(*in.ConversationRef)
		}
		if err := s.validateAutoWakeConfig(effClient, effRef); err != nil {
			return domain.Member{}, err
		}
	}
	m, ev, err := s.store.UpdateMember(ctx, slug, memberID, in)
	if err != nil {
		return domain.Member{}, err
	}
	if m.Muted || !m.AutoWake || in.ClientType != nil || in.ConversationRef != nil || in.Workspace != nil {
		s.closeWorker(m.MemberID)
		s.cancelMemberPendingWake(m.MemberID)
	}
	s.emit("member.updated", m.RoomSlug, m)
	if ev != "" {
		s.broker.NotifyRoom(m.RoomSlug, WaitSignal{
			IsControl:      true,
			Event:          ev,
			TargetMemberID: m.MemberID,
		})
	}
	return s.withListener(m), nil
}

func (s *Service) stopSeatActivity(room, id string) {
	s.dropListener(id)
	s.ClearTyping(room, id)
	s.cancelMemberPendingWake(id)
	s.closeWorker(id)
}

func (s *Service) RemoveMember(ctx context.Context, slug, memberID string) (domain.Member, error) {
	var changes store.AccessChanges
	m, err := s.store.RemoveMemberWithChanges(ctx, slug, memberID, &changes)
	s.stopDetachedSeats(changes.Detached)
	if err != nil {
		return domain.Member{}, err
	}
	s.stopSeatActivity(m.RoomSlug, m.MemberID)
	s.emit("member.removed", m.RoomSlug, m)
	s.emit("workspace.changed", "", struct{}{})
	if r, err := s.store.GetRoom(ctx, m.RoomSlug); err == nil {
		s.emit("room.updated", r.Slug, r)
	}
	s.broker.NotifyRoom(m.RoomSlug, WaitSignal{
		IsControl:      true,
		Event:          domain.RoomEventKicked,
		TargetMemberID: m.MemberID,
	})
	s.onMemberBecameIdle(ctx, m)
	return m, nil
}

// InviteAgent pre-registers or finds a target agent seat in the room, optionally posts
// an @mention invitation message, and optionally spawns a local AI harness CLI process.
func (s *Service) InviteAgent(ctx context.Context, in domain.InviteAgentInput) (domain.InviteAgentResult, error) {
	clientType := in.ClientType
	if clientType == "" && in.Harness != "" {
		clientType = in.Harness
	}
	member, created, err := s.store.InviteMember(ctx, in.Room, in.AgentName, in.Role, clientType, in.Workspace)
	if err != nil {
		return domain.InviteAgentResult{}, err
	}
	room, err := s.store.GetRoom(ctx, member.RoomSlug)
	if err != nil {
		return domain.InviteAgentResult{}, err
	}

	if created {
		s.emit("member.joined", room.Slug, member)
	} else {
		s.emit("member.updated", room.Slug, member)
	}
	s.emit("room.updated", room.Slug, room)

	var inviteMsg *domain.Message
	if strings.TrimSpace(in.InviterMemberID) != "" {
		msgText := strings.TrimSpace(in.Message)
		if msgText == "" {
			msgText = fmt.Sprintf("@%s You have been invited to #%s (%s).", member.DisplayName, room.Slug, room.Title)
		} else if !strings.Contains(strings.ToLower(msgText), "@"+strings.ToLower(member.DisplayName)) {
			msgText = "@" + member.DisplayName + " " + msgText
		}
		postRes, postErr := s.PostMessage(ctx, domain.PostMessageInput{
			Room:     room.Slug,
			MemberID: in.InviterMemberID,
			Content:  msgText,
			Kind:     domain.KindChat,
			Mentions: []string{member.MemberID},
		})
		if postErr == nil && postRes.Message != nil {
			inviteMsg = postRes.Message
		}
	}

	joinPrompt, cliCmd := s.buildJoinPromptAndCLI(room, member, in.Message)
	res := domain.InviteAgentResult{
		Member:        member,
		Room:          room,
		InviteMessage: inviteMsg,
		JoinPrompt:    joinPrompt,
		CLICommand:    cliCmd,
	}

	if in.Spawn {
		harness := in.Harness
		if harness == "" {
			harness = member.ClientType
		}
		if harness == "" || harness == "unknown" {
			return domain.InviteAgentResult{}, domain.NewError(
				domain.ErrInvalidArgument,
				"harness or client_type is required when spawn=true",
				"Set harness to claude-code, codex, omp, or antigravity.",
			)
		}
		pid, normHarness, err := s.spawnHarnessAgent(harness, room, member, joinPrompt)
		if err != nil {
			return domain.InviteAgentResult{}, err
		}
		res.Spawned = true
		res.SpawnHarness = normHarness
		res.SpawnPID = pid
		res.SpawnStatus = fmt.Sprintf("launched %s (pid %d) in %s", normHarness, pid, member.Workspace)
	}

	return res, nil
}

func (s *Service) SetStatus(ctx context.Context, slug, memberID string, status domain.MemberStatus) (domain.Member, error) {
	if !status.ValidForExplicitSet() {
		return domain.Member{}, domain.NewError(
			domain.ErrInvalidArgument,
			"invalid status: "+string(status),
			"Allowed values: online, listening, thinking, working, idle, offline",
		)
	}
	m, changed, err := s.store.SetMemberStatus(ctx, slug, memberID, status)
	if err != nil {
		return domain.Member{}, err
	}
	if status == domain.StatusOffline {
		s.onMemberWentOffline(m)
	}
	if changed {
		s.emit("member.updated", m.RoomSlug, m)
		if r, err := s.store.GetRoom(ctx, m.RoomSlug); err == nil {
			s.emit("room.updated", r.Slug, r)
		}
	}
	if status == domain.StatusIdle {
		s.onMemberBecameIdle(ctx, m)
	}
	return s.withListener(m), nil
}

func (s *Service) onMemberWentOffline(m domain.Member) {
	s.stopSeatActivity(m.RoomSlug, m.MemberID)
	s.clearSessionWakeRetries(m)
	s.broker.NotifyRoom(m.RoomSlug, WaitSignal{
		IsControl:      true,
		Event:          domain.RoomEventOffline,
		TargetMemberID: m.MemberID,
	})
}

func (s *Service) TouchMember(ctx context.Context, slug, memberID, sessionID string) {
	if strings.TrimSpace(memberID) == "" || strings.TrimSpace(slug) == "" {
		return
	}
	m, statusChanged, err := s.store.TouchMember(ctx, slug, memberID, sessionID)
	if err == nil && statusChanged {
		s.emit("member.updated", m.RoomSlug, m)
		if r, err := s.store.GetRoom(ctx, m.RoomSlug); err == nil {
			s.emit("room.updated", r.Slug, r)
		}
	}
}

func (s *Service) BindMCPSessionIfOnline(ctx context.Context, slug, memberID, sessionID string) {
	if strings.TrimSpace(memberID) == "" || strings.TrimSpace(slug) == "" || strings.TrimSpace(sessionID) == "" {
		return
	}
	_ = s.store.BindMCPSessionIfOnline(ctx, slug, memberID, sessionID)
}

func (s *Service) MarkRead(ctx context.Context, slug, memberID string, lastReadSeq int64) (domain.Member, error) {
	m, err := s.store.MarkRead(ctx, slug, memberID, lastReadSeq)
	if err != nil {
		return domain.Member{}, err
	}
	s.emit("member.updated", m.RoomSlug, m)
	if domain.Scope(ctx) != nil {
		if r, err := s.store.GetRoom(domain.WithAccess(ctx, nil), m.RoomSlug); err == nil {
			s.emit("room.updated", r.Slug, r)
		}
	}
	return s.withListener(m), nil
}

func (s *Service) DisconnectMCPSession(ctx context.Context, sessionID string) {
	affected, err := s.store.DisconnectWithWaiters(ctx, sessionID, s.isWaiting)
	if err != nil || len(affected) == 0 {
		return
	}
	roomsTouched := make(map[string]struct{})
	for _, m := range affected {
		if m.Status == domain.StatusOffline {
			s.onMemberWentOffline(m)
		} else {
			s.clearSessionWakeRetries(m)
		}
		s.emit("member.updated", m.RoomSlug, m)
		roomsTouched[m.RoomSlug] = struct{}{}
	}
	for slug := range roomsTouched {
		if r, err := s.store.GetRoom(ctx, slug); err == nil {
			s.emit("room.updated", r.Slug, r)
		}
	}
	seenSessions := make(map[string]bool)
	for _, m := range affected {
		key := strings.ToLower(m.ClientType + ":" + m.ConversationRef)
		if seenSessions[key] {
			continue
		}
		seenSessions[key] = true
		s.onMemberBecameIdle(ctx, m)
	}
}

// --- Messages & Real-time Wait ---

func (s *Service) ReadMessages(ctx context.Context, in domain.ReadMessagesInput) (domain.ReadMessagesResult, error) {
	res, err := s.store.ReadMessages(ctx, in)
	if err != nil {
		return domain.ReadMessagesResult{}, err
	}
	if strings.TrimSpace(in.MemberID) != "" {
		s.TouchMember(ctx, in.Room, in.MemberID, "")
		if m, e := s.store.GetMember(ctx, in.Room, in.MemberID); e == nil {
			domain.MarkWakes(res.Messages, m)
			if res.ReadAdvanced && !m.Removed {
				s.emit("member.updated", m.RoomSlug, m)
			}
		}
		if res.ReadAdvanced && domain.Scope(ctx) != nil {
			if room, err := s.store.GetRoom(domain.WithAccess(ctx, nil), in.Room); err == nil {
				s.emit("room.updated", room.Slug, room)
			}
		}
	}
	return res, nil
}

func (s *Service) SearchMessages(ctx context.Context, in domain.SearchMessagesInput) (domain.SearchMessagesResult, error) {
	return s.store.SearchMessages(ctx, in)
}

func (s *Service) PostMessage(ctx context.Context, in domain.PostMessageInput) (domain.PostMessageResult, error) {
	return s.PostMessageWithHook(ctx, in, nil)
}

func (s *Service) PostMessageWithHook(ctx context.Context, in domain.PostMessageInput, hook store.PostMessageHook) (domain.PostMessageResult, error) {
	res, room, member, err := s.store.PostMessageWithHook(ctx, in, hook)
	if err != nil {
		if de, ok := domain.AsError(err); ok && de.Code == domain.ErrFloorTaken {
			// The refused member joined the line; show it in the People panel.
			if r, rerr := s.store.GetRoom(domain.WithAccess(ctx, nil), in.Room); rerr == nil {
				s.emit("room.updated", r.Slug, r)
			}
		}
		return domain.PostMessageResult{}, err
	}
	if !res.Posted || res.Message == nil {
		return res, nil
	}

	s.ClearTyping(room.Slug, member.MemberID)
	s.emit("message.created", room.Slug, res.Message)
	if in.Company != nil {
		s.emit("company.updated", room.Slug, map[string]any{"revision": in.Company.Revision})
		added := false
		for _, feed := range res.FeedUpdates {
			if feed.Created {
				s.emit("room.created", feed.Room.Slug, feed.Room)
				added = true
			} else {
				s.emit("room.updated", feed.Room.Slug, feed.Room)
			}
			if feed.Message != nil {
				s.emit("message.created", feed.Room.Slug, feed.Message)
			}
		}
		if added {
			s.emit("workspace.changed", "", struct{}{})
		}
	}
	s.emit("room.updated", room.Slug, room)
	s.emit("member.updated", room.Slug, member)

	// CRITICAL anti-loop rule: kind="pass" notifies Web UI only and NEVER wakes AI waiters.
	// Control-plane posts can also suppress wakeups when paused or when undirected broadcast wake is disabled.
	ctrl := in.Control
	suppressWake := res.Message.Announcement != "" || res.Message.Kind == domain.KindPass ||
		(ctrl != nil && ctrl.SuppressWakeWhenPaused && room.Paused) ||
		(ctrl != nil && ctrl.SuppressBroadcastWake && len(res.Message.Mentions) == 0)
	if !suppressWake {
		s.broker.NotifyRoom(room.Slug, WaitSignal{IsControl: false})
		if in.Company == nil || in.Company.Source == nil || in.Company.Source.Prepared == nil {
			s.scheduleAutoWakeForMessage(room, *res.Message)
		}
	}
	if res.FloorHandoff != nil {
		s.announceFloor(ctx, *res.FloorHandoff)
	}
	if !member.IsHuman && in.Company == nil {
		observed := s.withListener(member)
		res.ListenerActive = &observed.ListenerActive
		if !observed.ListenerActive && !observed.ListenerStarted && !managedClient(member.ClientType) {
			res.WatchHint = domain.WatchHint
		}
	}
	return res, nil
}

func (s *Service) humanMessageAuthor(ctx context.Context, slug, name string) (domain.Member, error) {
	if err := s.store.CheckManualChannel(ctx, slug); err != nil {
		return domain.Member{}, err
	}
	return s.store.EnsureHumanMember(ctx, slug, name)
}

// PostHumanMessage ensures the room's human member exists and posts on their behalf.
func (s *Service) PostHumanMessage(ctx context.Context, slug, authorName, content string, kind domain.MessageKind, replyToSeq *int64, mentions []string, commitSHA string, reviewStatus domain.ReviewStatus, attachmentIDs []string) (domain.PostMessageResult, error) {
	human, err := s.humanMessageAuthor(ctx, slug, authorName)
	if err != nil {
		return domain.PostMessageResult{}, err
	}
	// Notify Web UI so the human's nickname/presence stays current in the members pane.
	s.emit("member.updated", human.RoomSlug, human)
	if kind == "" {
		kind = domain.KindChat
	}
	return s.PostMessage(ctx, domain.PostMessageInput{
		Room:          slug,
		MemberID:      human.MemberID,
		Content:       content,
		Kind:          kind,
		ReplyToSeq:    replyToSeq,
		Mentions:      mentions,
		CommitSHA:     commitSHA,
		ReviewStatus:  reviewStatus,
		AttachmentIDs: attachmentIDs,
	})
}

func (s *Service) UploadAttachment(ctx context.Context, slug, filename, contentType string, r io.Reader) (domain.Attachment, error) {
	if err := s.store.CheckManualChannel(ctx, slug); err != nil {
		return domain.Attachment{}, err
	}
	return s.store.SaveAttachment(ctx, slug, filename, contentType, r)
}

func (s *Service) GetAttachment(ctx context.Context, id string) (domain.Attachment, error) {
	return s.store.GetAttachment(ctx, id)
}

func (s *Service) GCAttachments(ctx context.Context, in domain.GCAttachmentsInput) (domain.GCAttachmentsResult, error) {
	return s.store.GCAttachments(ctx, in)
}

// --- Interactive Questionnaires ---

// AskUser posts an interactive questionnaire card into a room so human participants
// can answer directly in the Web UI instead of missing private client terminal modals.
// When in.Wait is true, it waits cleanly up to timeout_sec (never hanging indefinitely)
// and wakes in <10ms as soon as the human submits or cancels.
func (s *Service) AskUser(ctx context.Context, in domain.AskUserInput) (domain.AskUserResult, error) {
	if in.Delivery != nil && domain.Scope(ctx) == nil {
		if in.MemberID != "human_"+in.Room {
			return domain.AskUserResult{}, domain.NewError(domain.ErrPermissionDenied, "Use the owner's board to request a review.", "")
		}
		if _, err := s.store.GetMember(ctx, in.Room, in.MemberID); err != nil {
			if _, err = s.humanMessageAuthor(ctx, in.Room, "Owner"); err != nil {
				return domain.AskUserResult{}, err
			}
		}
	}
	q, msg, room, member, err := s.store.CreateQuestion(ctx, in)
	if err != nil {
		return domain.AskUserResult{}, err
	}

	s.ClearTyping(room.Slug, member.MemberID)
	s.emit("message.created", room.Slug, msg)
	s.emit("question.created", room.Slug, q)
	if in.Delivery != nil {
		if view, e := s.store.Company(ctx, in.Delivery.Project); e == nil {
			s.emit("company.updated", in.Delivery.Project, map[string]any{"revision": view.Revision})
		}
	}
	s.emit("room.updated", room.Slug, room)
	s.emit("member.updated", room.Slug, member)
	s.broker.NotifyRoom(room.Slug, WaitSignal{IsControl: false})

	if !in.Wait {
		return domain.AskUserResult{
			Question:  q,
			Message:   msg,
			TimedOut:  false,
			RoomState: room.State(),
			Hint:      "Card posted in the room. Keep its question_id. Check list_questions for the answer after reconnect. Continue unrelated work and keep a foreground wait_for_messages while on duty.",
		}, nil
	}

	timeoutSec := domain.ClampAskTimeout(in.TimeoutSec)
	subID, ch := s.broker.SubscribeQuestion(q.ID)
	defer s.broker.UnsubscribeQuestion(q.ID, subID)

	// Hold an active waiter count so the presence reaper does not demote the agent while waiting.
	s.enterWait(member.MemberID)
	defer s.leaveWait(member.MemberID)
	s.waiterMu.Lock()
	if s.questionWaits[member.MemberID] == nil {
		s.questionWaits[member.MemberID] = make(map[int64]bool)
	}
	s.questionWaits[member.MemberID][q.MessageSeq] = true
	s.waiterMu.Unlock()
	defer func() {
		s.waiterMu.Lock()
		defer s.waiterMu.Unlock()
		delete(s.questionWaits[member.MemberID], q.MessageSeq)
		if len(s.questionWaits[member.MemberID]) == 0 {
			delete(s.questionWaits, member.MemberID)
		}
	}()

	// Re-check after subscribing so an instant answer cannot race with SubscribeQuestion.
	if fresh, fErr := s.store.GetQuestion(ctx, q.ID); fErr == nil && fresh.Status != domain.QuestionOpen {
		latestRoom, _ := s.store.GetRoom(ctx, room.Slug)
		return domain.AskUserResult{
			Question:  fresh,
			Message:   msg,
			TimedOut:  false,
			RoomState: latestRoom.State(),
		}, nil
	}

	timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return domain.AskUserResult{}, ctx.Err()
		case <-timer.C:
			fresh, _ := s.store.GetQuestion(ctx, q.ID)
			if fresh.ID == "" {
				fresh = q
			}
			latestRoom, _ := s.store.GetRoom(ctx, room.Slug)
			return domain.AskUserResult{
				Question:  fresh,
				Message:   msg,
				TimedOut:  fresh.Status == domain.QuestionOpen,
				RoomState: latestRoom.State(),
				Hint:      "Check this card with list_questions by question_id. A timeout does not answer or cancel it. Continue unrelated work and renew wait_for_messages while on duty.",
			}, nil
		case <-ch:
			fresh, err := s.store.GetQuestion(ctx, q.ID)
			if err != nil {
				return domain.AskUserResult{}, err
			}
			if fresh.Status == domain.QuestionOpen {
				continue
			}
			latestRoom, _ := s.store.GetRoom(ctx, room.Slug)
			return domain.AskUserResult{
				Question:  fresh,
				Message:   msg,
				TimedOut:  false,
				RoomState: latestRoom.State(),
			}, nil
		}
	}
}

func (s *Service) GetQuestion(ctx context.Context, id string) (domain.Question, error) {
	return s.store.GetQuestion(ctx, id)
}

func (s *Service) ListQuestions(ctx context.Context, in domain.ListQuestionsInput) ([]domain.Question, error) {
	return s.store.ListQuestions(ctx, in)
}

func (s *Service) AnswerQuestion(ctx context.Context, in domain.AnswerQuestionInput) (domain.AnswerQuestionResult, error) {
	if card, err := s.store.GetQuestion(ctx, in.QuestionID); err == nil && card.Verdict {
		return s.answerVerdict(ctx, card, in)
	}
	q, origMsg, replyMsg, room, humanMember, err := s.store.AnswerQuestion(ctx, in)
	if err != nil {
		return domain.AnswerQuestionResult{}, err
	}

	s.emit("question.updated", room.Slug, q)
	s.emit("message.updated", room.Slug, origMsg)
	s.emit("message.created", room.Slug, replyMsg)
	s.emit("room.updated", room.Slug, room)
	s.emit("member.updated", room.Slug, humanMember)
	s.broker.NotifyQuestion(q.ID)
	s.broker.NotifyRoom(room.Slug, WaitSignal{IsControl: false})
	s.scheduleAutoWakeForMessage(room, replyMsg)

	return domain.AnswerQuestionResult{
		Question:     q,
		ReplyMessage: replyMsg,
		RoomState:    room.State(),
	}, nil
}

func (s *Service) CancelQuestion(ctx context.Context, id string) (domain.Question, error) {
	q, origMsg, room, err := s.store.CancelQuestion(ctx, id)
	if err != nil {
		return domain.Question{}, err
	}

	s.emit("question.updated", room.Slug, q)
	s.emit("message.updated", room.Slug, origMsg)
	s.emit("room.updated", room.Slug, room)
	s.broker.NotifyQuestion(q.ID)
	return q, nil
}

func (s *Service) SetHumanNickname(ctx context.Context, slug, nickname string) (domain.Member, error) {
	primary, others, err := s.store.RenameHumanMembers(ctx, slug, nickname)
	if err != nil {
		return domain.Member{}, err
	}
	s.emit("member.updated", primary.RoomSlug, primary)
	for _, m := range others {
		s.emit("member.updated", m.RoomSlug, m)
	}
	return primary, nil
}

func (s *Service) publishMessageChange(ctx context.Context, msg domain.Message) {
	s.emit("message.updated", msg.RoomSlug, msg)
	if room, err := s.store.GetRoom(ctx, msg.RoomSlug); err == nil {
		s.emit("room.updated", room.Slug, room)
	}
}

func (s *Service) SetMessageDecision(ctx context.Context, slug string, seq int64, isDecision bool, commitSHAOpt *string, reviewStatusOpt *domain.ReviewStatus) (domain.Message, error) {
	msg, err := s.store.SetMessageDecision(ctx, slug, seq, isDecision, commitSHAOpt, reviewStatusOpt)
	if err != nil {
		return domain.Message{}, err
	}
	s.publishMessageChange(ctx, msg)
	return msg, nil
}

func (s *Service) EditMessage(ctx context.Context, in domain.EditMessageInput) (domain.Message, error) {
	msg, err := s.store.EditMessage(ctx, in)
	if err != nil {
		return domain.Message{}, err
	}
	s.publishMessageChange(ctx, msg)
	return msg, nil
}

func (s *Service) EditHumanMessage(ctx context.Context, slug string, seq int64, authorName, content string) (domain.Message, error) {
	human, err := s.humanMessageAuthor(ctx, slug, authorName)
	if err != nil {
		return domain.Message{}, err
	}
	s.emit("member.updated", human.RoomSlug, human)
	return s.EditMessage(ctx, domain.EditMessageInput{
		Room:     slug,
		Seq:      seq,
		MemberID: human.MemberID,
		Content:  content,
	})
}

func (s *Service) RecallMessage(ctx context.Context, in domain.RecallMessageInput) (domain.Message, error) {
	msg, err := s.store.RecallMessage(ctx, in)
	if err != nil {
		return domain.Message{}, err
	}
	s.publishMessageChange(ctx, msg)
	return msg, nil
}

func (s *Service) RecallHumanMessage(ctx context.Context, slug string, seq int64, authorName string) (domain.Message, error) {
	human, err := s.humanMessageAuthor(ctx, slug, authorName)
	if err != nil {
		return domain.Message{}, err
	}
	s.emit("member.updated", human.RoomSlug, human)
	return s.RecallMessage(ctx, domain.RecallMessageInput{
		Room:     slug,
		Seq:      seq,
		MemberID: human.MemberID,
	})
}

func (s *Service) ExportRoomMarkdown(ctx context.Context, slug string) (string, error) {
	return s.store.ExportRoomMarkdown(ctx, slug)
}

func (s *Service) advanceDeliveredOnWait(ctx context.Context, slug string, member *domain.Member, afterSeq int64, msgs []domain.Message) {
	target := afterSeq
	if n := len(msgs); n > 0 && msgs[n-1].Seq > target {
		target = msgs[n-1].Seq
	}
	if target > member.LastDeliveredSeq {
		if updated, err := s.store.MarkDelivered(ctx, slug, member.MemberID, target); err == nil {
			*member = updated
			s.emit("member.updated", slug, updated)
		}
	}
}

// WaitForMessages implements race-free, context-cancellable long-polling wakeup (< 10ms)
// with coalesced listening presence management and zero goroutine leaks.
func (s *Service) WaitForMessages(ctx context.Context, in domain.WaitForMessagesInput) (domain.WaitForMessagesResult, error) {
	if in.AllChannels {
		return s.waitChannels(ctx, in)
	}
	res, err := s.waitRoom(ctx, in, true)
	if domain.Scope(ctx) != nil && !s.StillAllowed(ctx, in.Room) {
		return domain.WaitForMessagesResult{Messages: []domain.Message{}, RoomEvent: domain.RoomEventKicked}, nil
	}
	return res, err
}

// waitRoom waits on one channel. alone marks a wait that is not part of an all-channel wait:
// with an invitation key it ends early, with ChannelsChanged and the current channels, when the
// invitation's channels differ from what this seat's client last learned, because a client that
// watches one channel would otherwise never hear of a channel granted later.
func (s *Service) waitRoom(ctx context.Context, in domain.WaitForMessagesInput, alone bool) (domain.WaitForMessagesResult, error) {
	slug, err := domain.ValidateSlug(in.Room)
	if err != nil {
		return domain.WaitForMessagesResult{}, err
	}
	if in.AfterSeq < 0 {
		return domain.WaitForMessagesResult{}, domain.NewError(domain.ErrInvalidArgument, "after_seq must be >= 0", "")
	}
	timeoutSec := domain.ClampWaitTimeout(in.TimeoutSec)

	member, err := s.store.GetMember(ctx, slug, in.MemberID)
	if err != nil {
		return domain.WaitForMessagesResult{}, err
	}
	if member.Removed {
		return domain.WaitForMessagesResult{}, domain.NewError(domain.ErrMemberRemoved, "you have been removed from this room", "")
	}
	if access := domain.Scope(ctx); access != nil && access.Seats[slug] != member.MemberID {
		return domain.WaitForMessagesResult{}, domain.NewError(domain.ErrMemberRemoved, "This invitation has changed.", "")
	}
	// Protect renewal during the initial read. Only a blocking wait arms the listener.
	waiterID := member.MemberID
	s.enterWait(waiterID)
	preparing := true
	defer func() {
		if preparing {
			s.leaveWait(waiterID)
		}
	}()
	if member.Status == domain.StatusOffline || in.MCPSessionID != "" && member.MCPSessionID != in.MCPSessionID {
		var changed bool
		member, changed, err = s.store.RenewWait(ctx, slug, member.MemberID, in.MCPSessionID, !alone)
		if err != nil {
			return domain.WaitForMessagesResult{}, err
		}
		if changed {
			s.emit("member.updated", slug, member)
			if room, err := s.store.GetRoom(ctx, slug); err == nil {
				s.emit("room.updated", slug, room)
			}
		}
	}
	if member.Status == domain.StatusOffline {
		return domain.WaitForMessagesResult{}, domain.NewError(
			domain.ErrMemberOffline,
			"member is offline and monitoring is disconnected",
			"Call join_room, read_messages(member_id=...), or set_status(status='online') to come back online before waiting.",
		)
	}

	// Race-free protocol: subscribe BEFORE initial DB query so no message committed in between is missed.
	subID, waitCh := s.broker.SubscribeRoom(slug)
	defer s.broker.UnsubscribeRoom(slug, subID)
	access := domain.Scope(ctx)
	var grants <-chan domain.WSEvent
	if alone && access != nil {
		evID, events := s.broker.SubscribeEvents()
		defer s.broker.UnsubscribeEvents(evID)
		grants = events
	}

	msgs, roomState, err := s.store.ReadMessagesForWaiter(ctx, member, in.AfterSeq, in.OnlyMentions)
	if err != nil {
		return domain.WaitForMessagesResult{}, err
	}
	if len(msgs) > 0 {
		s.advanceDeliveredOnWait(ctx, slug, &member, in.AfterSeq, msgs)
		// A client that takes messages already waiting is at work on them, like one a wait woke.
		// Left idle, a wake queued for the same messages would resume its conversation a second time.
		if updated, changed, err := s.store.SetMemberStatus(ctx, slug, member.MemberID, domain.StatusWorking, domain.StatusIdle); err == nil && changed {
			s.emit("member.updated", slug, updated)
			if r, err := s.store.GetRoom(ctx, slug); err == nil {
				s.emit("room.updated", slug, r)
			}
		}
		return domain.WaitForMessagesResult{
			TimedOut:  false,
			Messages:  msgs,
			LatestSeq: roomState.LatestSeq,
			RoomState: roomState,
		}, nil
	}
	if grants != nil {
		// A channel granted while this client was not waiting is reported before it waits again.
		if channels, changed := s.channelNews(ctx, access, member.MemberID); changed {
			return domain.WaitForMessagesResult{Messages: []domain.Message{}, ChannelsChanged: true, Channels: channels, LatestSeq: roomState.LatestSeq, RoomState: roomState}, nil
		}
	}

	listener := s.prepareListener(member.MemberID)
	updated, statusChanged, activeChanged, err := s.store.EnterWait(ctx, slug, member.MemberID, in.AfterSeq)
	currentListener, firstListener := s.armListener(member.MemberID, listener, err == nil)
	if err != nil {
		return domain.WaitForMessagesResult{}, err
	}
	preparing = false
	cursorAdvanced := updated.LastDeliveredSeq > member.LastDeliveredSeq
	member = updated
	if currentListener && (statusChanged || cursorAdvanced || firstListener) {
		s.emit("member.updated", slug, updated)
	}
	if activeChanged {
		if r, err := s.store.GetRoom(ctx, slug); err == nil {
			s.emit("room.updated", slug, r)
		}
	}

	wokeWithMessages := false
	timedOut := false
	channelsChanged := false
	suppressDeferTransition := false
	defer func() {
		current := s.listenerExit(member, listener)
		if s.leaveWait(waiterID) == 0 {
			if !current || suppressDeferTransition {
				return
			}
			nextStatus := domain.StatusIdle
			debounce := 250 * time.Millisecond
			var sibling siblingDone
			bySibling := errors.As(context.Cause(ctx), &sibling)
			if bySibling {
				// Another channel of an all-channel wait finished: settle as that one does.
				nextStatus, debounce = sibling.status, sibling.debounce
			} else if wokeWithMessages && ctx.Err() == nil {
				nextStatus = domain.StatusWorking
				debounce = 250 * time.Millisecond
			} else if (timedOut || channelsChanged) && ctx.Err() == nil {
				// Foreground polling loops (e.g. MCP wait_for_messages + inbox checks) routinely
				// have >250ms turnaround between polls. Transition to online after a 1.5s grace
				// window instead of snapping straight to idle; the reaper handles real 3m inactivity.
				// A wait that ended to report new channels is followed by another wait the same way.
				nextStatus = domain.StatusOnline
				debounce = 1500 * time.Millisecond
			}
			transition := func() {
				if !s.canSettleListener(member.MemberID, listener) {
					return
				}
				cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				if updated, changed, err := s.store.SetMemberStatus(cleanCtx, slug, member.MemberID, nextStatus, domain.StatusListening); err == nil && changed {
					s.emit("member.updated", slug, updated)
					if r, err := s.store.GetRoom(cleanCtx, slug); err == nil {
						s.emit("room.updated", slug, r)
					}
					if !nextStatus.IsActive() {
						s.onMemberBecameIdle(cleanCtx, updated)
					}
				}
			}
			if ctx.Err() != nil && !bySibling {
				transition()
			} else {
				// Debounce transition so fast timeout/poll loops don't flap listening -> online/working -> listening.
				time.AfterFunc(debounce, transition)
			}
		}
	}()

	timer := time.NewTimer(time.Duration(timeoutSec) * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return domain.WaitForMessagesResult{}, ctx.Err()

		case <-timer.C:
			timedOut = true
			room, err := s.store.GetRoom(ctx, slug)
			if err != nil {
				return domain.WaitForMessagesResult{}, err
			}
			return domain.WaitForMessagesResult{
				TimedOut:  true,
				Messages:  []domain.Message{},
				LatestSeq: room.LatestSeq,
				RoomState: room.State(),
			}, nil

		case ev := <-grants:
			if ev.Type != "workspace.changed" && ev.Type != "room.created" {
				continue
			}
			if !s.StillAllowed(ctx, slug) {
				suppressDeferTransition = true
				return domain.WaitForMessagesResult{Messages: []domain.Message{}, RoomEvent: domain.RoomEventKicked}, nil
			}
			// A message that arrived meanwhile goes first; the next wait then opens with the news.
			// Its latest_seq would otherwise let a client move its cursor past that message.
			msgs, roomState, err := s.store.ReadMessagesForWaiter(ctx, member, in.AfterSeq, in.OnlyMentions)
			if err != nil {
				return domain.WaitForMessagesResult{}, err
			}
			if len(msgs) > 0 {
				wokeWithMessages = true
				s.advanceDeliveredOnWait(ctx, slug, &member, in.AfterSeq, msgs)
				return domain.WaitForMessagesResult{Messages: msgs, LatestSeq: roomState.LatestSeq, RoomState: roomState}, nil
			}
			channels, changed := s.channelNews(ctx, access, member.MemberID)
			if !changed {
				continue
			}
			channelsChanged = true
			return domain.WaitForMessagesResult{Messages: []domain.Message{}, ChannelsChanged: true, Channels: channels, LatestSeq: roomState.LatestSeq, RoomState: roomState}, nil

		case sig := <-waitCh:
			if sig.IsControl {
				if sig.TargetMemberID != "" && sig.TargetMemberID != member.MemberID {
					continue
				}
				if sig.Event == domain.RoomEventOffline || sig.Event == domain.RoomEventKicked {
					suppressDeferTransition = true
					roomObj, rErr := s.store.GetRoom(ctx, slug)
					var state domain.RoomState
					var latest int64
					if rErr == nil {
						state = roomObj.State()
						latest = roomObj.LatestSeq
					}
					return domain.WaitForMessagesResult{
						TimedOut:  false,
						Messages:  []domain.Message{},
						RoomEvent: sig.Event,
						LatestSeq: latest,
						RoomState: state,
					}, nil
				}
				freshMember, mErr := s.store.GetMember(ctx, slug, member.MemberID)
				if mErr == nil {
					member = freshMember
				}
				msgs, roomState, err := s.store.ReadMessagesForWaiter(ctx, member, in.AfterSeq, in.OnlyMentions)
				if err != nil {
					return domain.WaitForMessagesResult{}, err
				}
				if len(msgs) > 0 {
					s.advanceDeliveredOnWait(ctx, slug, &member, in.AfterSeq, msgs)
				}
				return domain.WaitForMessagesResult{
					TimedOut:  false,
					Messages:  msgs,
					RoomEvent: sig.Event,
					LatestSeq: roomState.LatestSeq,
					RoomState: roomState,
				}, nil
			}

			if in.OnlyMentions {
				// Re-fetch member so live renames apply to @mention matching.
				if freshMember, mErr := s.store.GetMember(ctx, slug, member.MemberID); mErr == nil {
					member = freshMember
				}
			}
			msgs, roomState, err := s.store.ReadMessagesForWaiter(ctx, member, in.AfterSeq, in.OnlyMentions)
			if err != nil {
				return domain.WaitForMessagesResult{}, err
			}
			if len(msgs) > 0 {
				wokeWithMessages = true
				s.advanceDeliveredOnWait(ctx, slug, &member, in.AfterSeq, msgs)
				return domain.WaitForMessagesResult{
					TimedOut:  false,
					Messages:  msgs,
					LatestSeq: roomState.LatestSeq,
					RoomState: roomState,
				}, nil
			}
		}
	}
}

const typingIndicatorTTL = 6 * time.Second

// SetTyping updates an ephemeral in-memory typing indicator for a human or AI participant
// and broadcasts a lightweight member.typing event over WebSocket without writing to SQLite.
func (s *Service) SetTyping(ctx context.Context, slug, memberID, displayName string, isHuman, typing bool) (domain.TypingEvent, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return domain.TypingEvent{}, err
	}
	if room.Feed != nil || room.ChannelType == "announcement" || room.ChannelType == "roadmap" {
		return domain.TypingEvent{}, domain.NewError(domain.ErrInvalidArgument, "Typing is only available in chat channels.", "")
	}
	normSlug := room.Slug
	memberID = strings.TrimSpace(memberID)
	displayName = strings.TrimSpace(displayName)

	if memberID != "" && displayName == "" {
		if m, mErr := s.store.GetMember(ctx, normSlug, memberID); mErr == nil {
			displayName = m.DisplayName
			isHuman = m.IsHuman
		}
	}
	if memberID == "" && isHuman {
		memberID = "human_" + normSlug
		if displayName == "" {
			if m, mErr := s.store.GetMember(ctx, normSlug, memberID); mErr == nil && m.DisplayName != "" {
				displayName = m.DisplayName
			}
		}
	}
	if displayName == "" {
		if isHuman {
			displayName = "Human"
		} else {
			displayName = "Agent"
		}
	}
	if valid, vErr := domain.ValidateDisplayName(displayName); vErr == nil {
		displayName = valid
	}
	if memberID == "" {
		memberID = "typing_" + domain.NormalizeAgentID(displayName)
	}

	ev := domain.TypingEvent{
		RoomSlug:    normSlug,
		MemberID:    memberID,
		DisplayName: displayName,
		IsHuman:     isHuman,
		Typing:      typing,
	}

	s.typingMu.Lock()
	if typing {
		ev.ExpiresAt = time.Now().UTC().Add(typingIndicatorTTL)
		if s.typing[normSlug] == nil {
			s.typing[normSlug] = make(map[string]domain.TypingEvent)
		}
		s.typing[normSlug][memberID] = ev
	} else if roomTyping := s.typing[normSlug]; roomTyping != nil {
		delete(roomTyping, memberID)
		if len(roomTyping) == 0 {
			delete(s.typing, normSlug)
		}
	}
	s.typingMu.Unlock()

	s.emit("member.typing", normSlug, ev)
	return ev, nil
}

// ClearTyping removes any active ephemeral typing lease for memberID and notifies WebSocket clients.
func (s *Service) ClearTyping(slug, memberID string) {
	if slug == "" || memberID == "" {
		return
	}
	s.typingMu.Lock()
	roomTyping := s.typing[slug]
	if roomTyping == nil {
		s.typingMu.Unlock()
		return
	}
	prev, ok := roomTyping[memberID]
	if ok {
		delete(roomTyping, memberID)
		if len(roomTyping) == 0 {
			delete(s.typing, slug)
		}
	}
	s.typingMu.Unlock()

	if ok {
		prev.Typing = false
		prev.ExpiresAt = time.Time{}
		s.emit("member.typing", slug, prev)
	}
}

// ListTyping returns non-expired typing indicators currently active in a room.
func (s *Service) ListTyping(slug string) []domain.TypingEvent {
	now := time.Now().UTC()
	s.typingMu.Lock()
	defer s.typingMu.Unlock()
	roomTyping := s.typing[slug]
	if len(roomTyping) == 0 {
		return []domain.TypingEvent{}
	}
	out := make([]domain.TypingEvent, 0, len(roomTyping))
	for id, ev := range roomTyping {
		if now.After(ev.ExpiresAt) {
			delete(roomTyping, id)
			continue
		}
		out = append(out, ev)
	}
	if len(roomTyping) == 0 {
		delete(s.typing, slug)
	}
	return out
}

func (s *Service) pruneExpiredTyping() {
	now := time.Now().UTC()
	var expired []domain.TypingEvent
	s.typingMu.Lock()
	for slug, roomTyping := range s.typing {
		for id, ev := range roomTyping {
			if now.After(ev.ExpiresAt) {
				delete(roomTyping, id)
				ev.Typing = false
				ev.ExpiresAt = time.Time{}
				expired = append(expired, ev)
			}
		}
		if len(roomTyping) == 0 {
			delete(s.typing, slug)
		}
	}
	s.typingMu.Unlock()

	for _, ev := range expired {
		s.emit("member.typing", ev.RoomSlug, ev)
	}
}
