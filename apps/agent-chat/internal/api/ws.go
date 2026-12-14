package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"time"

	"github.com/coder/websocket"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) WebSocket(w http.ResponseWriter, r *http.Request) {
	opts := &websocket.AcceptOptions{
		OriginPatterns: []string{"127.0.0.1:*", "localhost:*", "[::1]:*"},
	}
	if h.meta.AllowNonLoopback {
		opts.InsecureSkipVerify = true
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
		if err != nil || !reflect.DeepEqual(a, scope) {
			_ = writeEvent(domain.WSEvent{Type: "workspace.changed", TS: time.Now().UTC(), Payload: struct{}{}})
			return false
		}
		return true
	}
	// Subscribe BEFORE snapshot so no event is missed between snapshot and stream start.
	subID, evCh := h.svc.Broker().SubscribeEvents()
	defer h.svc.Broker().UnsubscribeEvents(subID)

	if rooms, err := h.svc.ListRooms(readCtx, true); err == nil {
		if !refresh() {
			return
		}
		if err := writeEvent(domain.WSEvent{
			Type:    "snapshot",
			TS:      time.Now().UTC(),
			Payload: map[string]any{"rooms": rooms},
		}); err != nil {
			return
		}
	}

	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-readCtx.Done():
			return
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
		case ev, open := <-evCh:
			if !open {
				return
			}
			if room, ok := ev.Payload.(domain.Room); scope == nil && ok && room.JoinCode == "" {
				fresh, err := h.svc.GetRoom(readCtx, room.Slug)
				if err != nil {
					continue
				}
				ev.Payload = fresh
			}
			if scope != nil {
				serverEvent := ev.Type == "workspace.changed" || ev.Type == "groups.changed"
				if !serverEvent && scope.Seats[ev.RoomSlug] == "" {
					continue
				}
				if !refresh() {
					return
				}
				if serverEvent {
					if ev.Payload != scope.ServerID {
						continue
					}
					ev.Payload = struct{}{}
				}
				if _, ok := ev.Payload.(domain.Room); ok {
					room, err := h.svc.GetRoom(readCtx, ev.RoomSlug)
					if err != nil {
						continue
					}
					ev.Payload = room
				}
			}
			if err := writeEvent(ev); err != nil {
				return
			}
		}
	}
}
