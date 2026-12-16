package hub

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// One invitation holds a seat in every channel it is granted. A join or an all-channel wait
// brings all of them online on the same connection; messages, read and delivery cursors stay
// per channel, and a seat that left or went offline in its own channel stays out until it
// joins that channel again.

// siblingDone ends the other channel waits of an all-channel wait. It carries the status the
// finished wait leads to, so the other seats settle the same way instead of going idle.
type siblingDone struct {
	status   domain.MemberStatus
	debounce time.Duration
}

func (siblingDone) Error() string { return "another channel wait finished" }

var errNoChannel = domain.NewError(domain.ErrMemberOffline, "None of this invitation's channels is joined.", "Call join_room first.")

type channelSeat struct {
	room   string
	member domain.Member
}

// stayedOut reports a seat that left or went offline in its own channel.
func stayedOut(m domain.Member) bool {
	return m.Status == domain.StatusOffline && (m.StatusReason == domain.StatusReasonLeftRoom || m.StatusReason == domain.StatusReasonExplicitOffline)
}

// invitationSeats lists the invitation's current seats in channel order, except seats that
// stayed out of their channel. The returned context carries the current grants, since store
// reads only see the channels of the access in their context.
func (s *Service) invitationSeats(ctx context.Context, a *domain.Access) (context.Context, []channelSeat, error) {
	fresh, err := s.store.ResolveAccess(ctx, a.Digest)
	if err != nil {
		return ctx, nil, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
	}
	fresh.Digest = a.Digest
	ctx = domain.WithAccess(ctx, fresh)
	rooms := make([]string, 0, len(fresh.Seats))
	for room := range fresh.Seats {
		rooms = append(rooms, room)
	}
	slices.Sort(rooms)
	out := make([]channelSeat, 0, len(rooms))
	for _, room := range rooms {
		m, err := s.store.GetMember(ctx, room, fresh.Seats[room])
		if err != nil {
			if de, ok := domain.AsError(err); ok && de.Code == domain.ErrMemberNotFound {
				continue
			}
			return ctx, nil, err
		}
		if !m.Removed && !stayedOut(m) {
			out = append(out, channelSeat{room, m})
		}
	}
	return ctx, out, nil
}

// channelNews lists the invitation's channel seats and reports whether they differ from what
// the client of seat memberID last learned. The first call for a seat only records them.
func (s *Service) channelNews(ctx context.Context, a *domain.Access, memberID string) ([]domain.ChannelSeat, bool) {
	_, seats, err := s.invitationSeats(ctx, a)
	if err != nil {
		return nil, false
	}
	channels := seatList(seats)
	return channels, s.toldOf(channels, []domain.ChannelSeat{{MemberID: memberID}})
}

func seatList(seats []channelSeat) []domain.ChannelSeat {
	channels := make([]domain.ChannelSeat, len(seats))
	for i, seat := range seats {
		channels[i] = domain.ChannelSeat{Room: seat.room, MemberID: seat.member.MemberID}
	}
	return channels
}

// toldOf records channels as known to the clients of the given seats and reports whether any
// of them had learned of a different set.
func (s *Service) toldOf(channels, seats []domain.ChannelSeat) bool {
	var b strings.Builder
	for _, c := range channels {
		b.WriteString(c.Room + "=" + c.MemberID + ";")
	}
	key := b.String()
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	changed := false
	for _, seat := range seats {
		if prev, ok := s.toldChannels[seat.MemberID]; ok && prev != key {
			changed = true
		}
		s.toldChannels[seat.MemberID] = key
	}
	return changed
}

// seatJoin joins one invitation seat. A board position pins the seat's session, so that seat
// joins without the first client binding; fellBack reports it.
func (s *Service) seatJoin(ctx context.Context, in domain.JoinRoomInput, unbound *domain.JoinRoomInput) (res domain.JoinRoomResult, fellBack bool, err error) {
	res, err = s.store.JoinRoom(ctx, in)
	if de, ok := domain.AsError(err); ok && de.Code == domain.ErrSeatInUse && unbound != nil {
		res, err = s.store.JoinRoom(ctx, *unbound)
		fellBack = true
	}
	return res, fellBack, err
}

// boundSeat returns a seat of the invitation whose client binding is set, if any.
func boundSeat(seats []channelSeat) *domain.Member {
	for i := range seats {
		if c := seats[i].member.ClientType; c != invitedClient && c != "" {
			return &seats[i].member
		}
	}
	return nil
}

// attachSeat joins another seat of the invitation on the same connection. With no client
// binding of its own in the request, a still unbound seat takes the binding of the
// invitation's bound seat, so a channel granted later can wake the same conversation.
func (s *Service) attachSeat(ctx context.Context, a *domain.Access, name string, seat channelSeat, reported domain.JoinRoomInput, bound *domain.Member) (domain.JoinRoomResult, error) {
	reported.Room, reported.ContextLimit = seat.room, 1
	in, unbound := scopedJoin(a, seat.member.MemberID, name, reported)
	if unbound == nil && bound != nil && seat.member.ClientType == invitedClient {
		in, unbound = scopedJoin(a, seat.member.MemberID, name, domain.JoinRoomInput{
			Room: seat.room, MCPSessionID: reported.MCPSessionID, ContextLimit: 1,
			ClientType: bound.ClientType, ConversationRef: bound.ConversationRef, Workspace: bound.Workspace, AutoWake: bound.AutoWake,
		})
	}
	res, _, err := s.seatJoin(ctx, in, unbound)
	if err != nil {
		return res, err
	}
	if !managedClient(res.Member.ClientType) || !res.Member.AutoWake {
		s.closeWorker(res.Member.MemberID)
	}
	s.emit("member.joined", res.Room.Slug, res.Member)
	s.emit("room.updated", res.Room.Slug, res.Room)
	return res, nil
}

// joinChannels brings the invitation's other seats online with the same client after a
// successful join of one channel.
func (s *Service) joinChannels(ctx context.Context, a *domain.Access, name string, reported domain.JoinRoomInput, joined domain.Member) []domain.ChannelSeat {
	out := []domain.ChannelSeat{{Room: joined.RoomSlug, MemberID: joined.MemberID}}
	ctx, seats, err := s.invitationSeats(ctx, a)
	if err != nil {
		return out
	}
	a = domain.Scope(ctx)
	// The join result lists the channels, so every seat's client knows them from here on.
	s.toldOf(seatList(seats), seatList(seats))
	bound := boundSeat([]channelSeat{{joined.RoomSlug, joined}})
	if bound == nil {
		bound = boundSeat(seats)
	}
	for _, seat := range seats {
		if seat.room == joined.RoomSlug {
			continue
		}
		if res, err := s.attachSeat(ctx, a, name, seat, reported, bound); err == nil {
			out = append(out, domain.ChannelSeat{Room: res.Room.Slug, MemberID: res.Member.MemberID})
		}
	}
	return out
}

// SetOwnFeeds switches a project channel between Work feeds of its own and the pair its
// server shares, and returns the feed channels it opened, restored or archived.
func (s *Service) SetOwnFeeds(ctx context.Context, slug string, own bool) ([]domain.Room, error) {
	changed, err := s.store.SetOwnFeeds(ctx, slug, own)
	if err != nil {
		return nil, err
	}
	rooms := make([]domain.Room, 0, len(changed))
	for _, feed := range changed {
		if feed.Created {
			s.emit("room.created", feed.Room.Slug, feed.Room)
		} else {
			s.emit("room.updated", feed.Room.Slug, feed.Room)
		}
		rooms = append(rooms, feed.Room)
	}
	if len(rooms) > 0 {
		s.emit("workspace.changed", "", struct{}{})
	}
	return rooms, nil
}

// WorkFeedKeyPrefix marks channel keys the Work controller keeps for its feeds; clients
// cannot ensure those channels themselves.
const WorkFeedKeyPrefix = domain.WorkFeedKeyPrefix

// EnsureChannel creates or reuses a keyed channel. The owner may seat anyone on the server; an
// invited Lead creates channels on its own server, is seated itself, may seat only colleagues
// from channels it shares, and reuses a keyed channel only when it already holds a seat there.
func (s *Service) EnsureChannel(ctx context.Context, in domain.EnsureChannelInput) (domain.EnsureChannelResult, error) {
	if strings.HasPrefix(strings.TrimSpace(in.Key), WorkFeedKeyPrefix) {
		return domain.EnsureChannelResult{}, domain.NewError(domain.ErrInvalidArgument, "Keys starting with "+WorkFeedKeyPrefix+" belong to Work feeds.", "Choose another key.")
	}
	in.Creator, in.Within = "", nil
	a := domain.Scope(ctx)
	if a != nil {
		fresh, err := s.store.ResolveAccess(ctx, a.Digest)
		if err != nil {
			return domain.EnsureChannelResult{}, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
		}
		if domain.Rank(fresh.Role) < domain.Rank("lead") {
			return domain.EnsureChannelResult{}, domain.NewError(domain.ErrPermissionDenied, "Only Leads and the owner create channels.", "Ask your Lead for a channel.")
		}
		in.ServerID, in.Creator = fresh.ServerID, fresh.ID
		for room := range fresh.Seats {
			in.Within = append(in.Within, room)
		}
	} else if in.ServerID == "" {
		in.ServerID = "home"
	}
	slug, created, seat, err := s.store.EnsureChannel(ctx, in)
	if err != nil {
		return domain.EnsureChannelResult{}, err
	}
	readCtx := ctx
	if a != nil {
		// Read the channel as the caller now sees it, with its new seat in scope.
		fresh, err := s.store.ResolveAccess(ctx, a.Digest)
		if err != nil {
			return domain.EnsureChannelResult{}, domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")
		}
		fresh.Digest = a.Digest
		readCtx = domain.WithAccess(ctx, fresh)
	}
	room, err := s.store.GetRoom(readCtx, slug)
	if err != nil {
		return domain.EnsureChannelResult{}, err
	}
	if created {
		s.emit("room.created", room.Slug, room)
	}
	// New seats end the seated invitations' all-channel waits. The event carries no server, so
	// member tabs on the server are not all reloaded; a seated member's tab notices its own
	// change.
	s.emit("workspace.changed", "", struct{}{})
	return domain.EnsureChannelResult{Room: room, Created: created, Seat: seat}, nil
}

type channelOutcome struct {
	room string
	res  domain.WaitForMessagesResult
	err  error
}

// waitChannels long-polls every channel seat of the caller's invitation. It brings offline
// seats back online first, so a channel granted since the last wait joins in, and restarts
// when the invitation's channels change while waiting. It returns the first channel with
// messages or a room event, or a timeout once every channel timed out. Only the returned
// channel's cursor moves; the others keep theirs.
func (s *Service) waitChannels(ctx context.Context, in domain.WaitForMessagesInput) (domain.WaitForMessagesResult, error) {
	a := domain.Scope(ctx)
	if a == nil {
		return domain.WaitForMessagesResult{}, domain.NewError(domain.ErrInvalidArgument, "all_channels needs an invitation key.", "Wait on one room with member_id and after_seq.")
	}
	// Subscribe before listing the channels so a grant in between is not missed.
	evID, events := s.broker.SubscribeEvents()
	defer s.broker.UnsubscribeEvents(evID)

	callerCtx := ctx
	ctx, seats, err := s.invitationSeats(ctx, a)
	if err != nil {
		return domain.WaitForMessagesResult{}, err
	}
	if len(seats) == 0 {
		return domain.WaitForMessagesResult{}, errNoChannel
	}
	a = domain.Scope(ctx)
	bound := boundSeat(seats)
	channels := make([]domain.ChannelSeat, len(seats))
	after := make(map[string]int64, len(seats))
	for i, seat := range seats {
		attached := false
		if bound != nil && seat.member.ClientType == invitedClient {
			_, err := s.attachSeat(ctx, a, a.Name, seat, domain.JoinRoomInput{MCPSessionID: in.MCPSessionID}, bound)
			attached = err == nil
		}
		if !attached && seat.member.Status == domain.StatusOffline {
			s.TouchMember(ctx, seat.room, seat.member.MemberID, in.MCPSessionID)
		}
		channels[i] = domain.ChannelSeat{Room: seat.room, MemberID: seat.member.MemberID}
		cursor, ok := in.AfterSeqs[seat.room]
		if !ok || cursor < 0 {
			cursor = seat.member.LastReadSeq
		}
		after[seat.room] = cursor
	}
	s.toldOf(channels, channels)

	waitCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan channelOutcome, len(channels))
	for _, c := range channels {
		cursor := after[c.Room]
		go func() {
			res, err := s.waitRoom(waitCtx, domain.WaitForMessagesInput{
				Room:         c.Room,
				MemberID:     c.MemberID,
				AfterSeq:     cursor,
				TimeoutSec:   in.TimeoutSec,
				OnlyMentions: in.OnlyMentions,
				MCPSessionID: in.MCPSessionID,
			}, false)
			done <- channelOutcome{c.Room, res, err}
		}()
	}

	var (
		firstErr error
		timeout  *channelOutcome
	)
	for pending := len(channels); pending > 0; {
		select {
		case <-ctx.Done():
			return domain.WaitForMessagesResult{}, ctx.Err()
		case ev := <-events:
			if ev.Type != "workspace.changed" && ev.Type != "room.created" {
				continue
			}
			_, now, err := s.invitationSeats(callerCtx, a)
			if err == nil && sameChannels(now, channels) {
				continue
			}
			cancel(siblingDone{domain.StatusOnline, 1500 * time.Millisecond})
			return domain.WaitForMessagesResult{Messages: []domain.Message{}, ChannelsChanged: true, Channels: channels, AfterSeqs: after}, nil
		case o := <-done:
			pending--
			switch {
			case o.err != nil:
				// One channel failing (left, removed, set offline) leaves the others watched.
				if firstErr == nil && !errors.Is(o.err, context.Canceled) {
					firstErr = o.err
				}
				continue
			case o.res.TimedOut:
				// Every channel times out together; each cursor moves past what it scanned.
				after[o.room] = s.scannedTo(ctx, o.room, seatOf(channels, o.room), after[o.room], in.OnlyMentions)
				if timeout == nil {
					timeout = &o
				}
				continue
			}
			if n := len(o.res.Messages); n > 0 {
				if fresh, err := s.store.ResolveAccess(ctx, a.Digest); err != nil || fresh.Seats[o.room] != seatOf(channels, o.room) {
					// The invitation lost this channel while waiting: withhold its messages.
					cancel(siblingDone{domain.StatusOnline, 1500 * time.Millisecond})
					return domain.WaitForMessagesResult{Messages: []domain.Message{}, ChannelsChanged: true, Channels: channels, AfterSeqs: after}, nil
				}
				after[o.room] = max(after[o.room], o.res.Messages[n-1].Seq)
			}
			cancel(siblingDone{domain.StatusWorking, 250 * time.Millisecond})
			return withChannels(o, channels, after), nil
		}
	}
	if timeout != nil {
		return withChannels(*timeout, channels, after), nil
	}
	if firstErr == nil {
		firstErr = errNoChannel
	}
	return domain.WaitForMessagesResult{}, firstErr
}

// scannedTo moves a timed-out channel's cursor to the end of the window a waiter scans, unless
// a message in that window would wake the seat: a message that arrived as the wait timed out
// is then returned by the next wait instead of skipped. Moving past the window keeps a channel
// with many messages that do not wake the seat from hiding later ones.
func (s *Service) scannedTo(ctx context.Context, room, memberID string, cursor int64, onlyMentions bool) int64 {
	end, err := s.store.WaiterScanEnd(ctx, room, cursor)
	if err != nil || end <= cursor {
		return cursor
	}
	m, err := s.store.GetMember(ctx, room, memberID)
	if err != nil {
		return cursor
	}
	msgs, _, err := s.store.ReadMessagesForWaiter(ctx, m, cursor, onlyMentions)
	if err != nil || len(msgs) > 0 && msgs[0].Seq <= end {
		return cursor
	}
	return end
}

func seatOf(channels []domain.ChannelSeat, room string) string {
	for _, c := range channels {
		if c.Room == room {
			return c.MemberID
		}
	}
	return ""
}

func sameChannels(seats []channelSeat, channels []domain.ChannelSeat) bool {
	return slices.EqualFunc(seats, channels, func(s channelSeat, c domain.ChannelSeat) bool {
		return s.room == c.Room && s.member.MemberID == c.MemberID
	})
}

func withChannels(o channelOutcome, channels []domain.ChannelSeat, after map[string]int64) domain.WaitForMessagesResult {
	o.res.Room = o.room
	o.res.Channels = channels
	o.res.AfterSeqs = after
	return o.res
}
