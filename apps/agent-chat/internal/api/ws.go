package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Adding channels leaves every prior seat and write grant intact, so the UI can
// keep the current board and drafts. Removals still invalidate the connection.
func onlyAddedChannels(old, fresh *domain.Access) bool {
	if fresh == nil || old.ID != fresh.ID || old.ServerID != fresh.ServerID || old.Role != fresh.Role || len(fresh.Seats) <= len(old.Seats) {
		return false
	}
	for slug, mid := range old.Seats {
		if fresh.Seats[slug] != mid || fresh.Writable[slug] != old.Writable[slug] {
			return false
		}
	}
	return true
}

func (h *Handlers) WebSocket(w http.ResponseWriter, r *http.Request) {
	opts := &websocket.AcceptOptions{
		OriginPatterns:       websocketOrigins(r.Header.Get("Origin"), h.meta.AllowNonLoopback, h.meta.AllowedOrigins),
		CompressionMode:      websocket.CompressionNoContextTakeover,
		CompressionThreshold: 512,
	}

	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()

	// Drain client read frames in background so close/pong frames are processed cleanly.
	readCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(readCtx); err != nil {
				return
			}
		}
	}()

	writeEvent := func(ev domain.WSEvent) error {
		b, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		wCtx, wCancel := context.WithTimeout(readCtx, 5*time.Second)
		defer wCancel()
		return conn.Write(wCtx, websocket.MessageText, b)
	}

	scope := domain.Scope(readCtx)

	refresh := func() bool {
		if scope == nil {
			return true
		}
		a, err := h.svc.ResolveAccess(readCtx, scope.Digest)
		if err == nil && onlyAddedChannels(scope, a) {
			scope = a
			return writeEvent(domain.WSEvent{Type: "channels.added", TS: time.Now().UTC(), Payload: struct{}{}}) == nil
		}
		if err != nil || !reflect.DeepEqual(a, scope) {
			_ = writeEvent(domain.WSEvent{Type: "workspace.changed", TS: time.Now().UTC(), Payload: struct{}{}})
			return false
		}
		return true
	}
	viewer := func() context.Context {
		if scope != nil {
			return domain.WithAccess(readCtx, scope)
		}
		return readCtx
	}
	send := func(ev domain.WSEvent) bool {
		if scope != nil {
			serverEvent := ev.Type == "workspace.changed" || ev.Type == "groups.changed" || ev.Type == "server.updated"
			if !serverEvent && scope.Seats[ev.RoomSlug] == "" {
				return true
			}
			if !refresh() {
				return false
			}
			if serverEvent {
				if ev.Payload != scope.ServerID {
					return true
				}
				ev.Payload = struct{}{}
			}
			// Global sequence numbers reveal activity outside the viewer's channels.
			ev.Seq = 0
		}
		if room, ok := ev.Payload.(domain.Room); ok && (scope != nil || room.JoinCode == "") {
			fresh, err := h.svc.GetRoom(viewer(), room.Slug)
			if err != nil {
				return true
			}
			ev.Payload = fresh
		}
		if ev.Type == "roadmap.updated" {
			items, err := h.svc.Roadmap(viewer(), ev.RoomSlug)
			if err != nil {
				return true
			}
			ev.Payload = items
		}
		return writeEvent(ev) == nil
	}

	q := r.URL.Query()
	bootID := q.Get("boot_id")
	resync := q.Has("boot_id") || q.Has("after_event_seq")
	after, cursorErr := strconv.ParseUint(q.Get("after_event_seq"), 10, 64)
	if scope != nil || cursorErr != nil {
		bootID = ""
	}

	// Anchor the subscription before reading state. New events queue during bootstrap or replay.
	broker := h.svc.Broker()
	stream := broker.SubscribeEventsFrom(bootID, after)
	defer func() { stream.Subscription.Close() }()
	snapshot := func() bool {
		if !refresh() {
			return false
		}
		rooms, err := h.svc.ListRooms(viewer(), true)
		if err != nil || !refresh() {
			return false
		}
		payload := map[string]any{"rooms": rooms, "resync": resync}
		if scope == nil {
			payload["boot_id"], payload["event_seq"] = stream.BootID, stream.CurrentSeq
		}
		return writeEvent(domain.WSEvent{Type: "snapshot", TS: time.Now().UTC(), Payload: payload}) == nil
	}
	if stream.Resumed {
		replay := CoalescePendingEvents(stream.Replay)
		for _, ev := range replay {
			if !send(ev) {
				return
			}
		}
		// Advance the client cursor past coalesced events only after the last frame was delivered.
		if err := writeEvent(domain.WSEvent{
			Type: "resumed", TS: time.Now().UTC(),
			Payload: map[string]any{"boot_id": stream.BootID, "event_seq": stream.CurrentSeq, "replayed": len(replay)},
		}); err != nil {
			return
		}
		stream.Replay = nil
	} else if !snapshot() {
		return
	}

	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()
	for {
		sub := stream.Subscription
		if sub.TakeOverflow() {
			sub.Close()
			stream = broker.SubscribeEventsFrom("", 0)
			resync = true
			if !snapshot() {
				return
			}
			continue
		}
		select {
		case <-readCtx.Done():
			return
		case <-sub.OverflowNotify():
			continue
		case <-pingTicker.C:
			if !refresh() {
				return
			}
			pCtx, pCancel := context.WithTimeout(readCtx, 5*time.Second)
			err := conn.Ping(pCtx)
			pCancel()
			if err != nil {
				return
			}
		case first := <-sub.Events():
			// Only drain frames already waiting. Keep the latency of a single message unchanged.
			n := min(63, len(sub.Events()))
			batch := make([]domain.WSEvent, 1, n+1)
			batch[0] = first
			for range n {
				batch = append(batch, <-sub.Events())
			}
			for _, ev := range CoalescePendingEvents(batch) {
				if !send(ev) {
					return
				}
			}
		}
	}
}
