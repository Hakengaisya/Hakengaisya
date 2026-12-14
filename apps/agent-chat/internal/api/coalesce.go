package api

import "github.com/agent-chat/agent-chat/internal/domain"

// CoalescePendingEvents collapses redundant idempotent state snapshots within a single queued
// WebSocket burst while preserving chronological ordering and never dropping critical events.
func CoalescePendingEvents(events []domain.WSEvent) []domain.WSEvent {
	if len(events) <= 1 {
		return events
	}
	keep := make([]bool, len(events))
	seen := make(map[string]struct{}, len(events))
	dropped := false

	for i := len(events) - 1; i >= 0; i-- {
		key, coalescible := eventCoalesceKey(events[i])
		if !coalescible {
			keep[i] = true
			continue
		}
		if _, exists := seen[key]; exists {
			dropped = true
			continue
		}
		seen[key] = struct{}{}
		keep[i] = true
	}

	if !dropped {
		return events
	}

	out := make([]domain.WSEvent, 0, len(events))
	for i, ev := range events {
		if keep[i] {
			out = append(out, ev)
		}
	}
	return out
}

func eventCoalesceKey(ev domain.WSEvent) (string, bool) {
	switch ev.Type {
	case "member.typing":
		id := extractEntityKey(ev.Payload, "member_id")
		if id == "" {
			return "", false
		}
		return "member.typing\x00" + ev.RoomSlug + "\x00" + id, true
	case "member.updated":
		id := extractEntityKey(ev.Payload, "member_id")
		if id == "" {
			return "", false
		}
		return "member.updated\x00" + ev.RoomSlug + "\x00" + id, true
	case "room.updated":
		id := extractEntityKey(ev.Payload, "slug")
		if id == "" {
			id = ev.RoomSlug
		}
		if id == "" {
			return "", false
		}
		return "room.updated\x00" + id, true
	default:
		return "", false
	}
}

func extractEntityKey(payload any, field string) string {
	switch v := payload.(type) {
	case domain.Member:
		if field == "member_id" {
			return v.MemberID
		}
	case *domain.Member:
		if v != nil && field == "member_id" {
			return v.MemberID
		}
	case domain.TypingEvent:
		if field == "member_id" {
			return v.MemberID
		}
	case *domain.TypingEvent:
		if v != nil && field == "member_id" {
			return v.MemberID
		}
	case domain.Room:
		if field == "slug" {
			return v.Slug
		}
	case *domain.Room:
		if v != nil && field == "slug" {
			return v.Slug
		}
	case map[string]any:
		if s, ok := v[field].(string); ok {
			return s
		}
	}
	return ""
}
