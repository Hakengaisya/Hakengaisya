package hub

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

func (s *Service) PreviewDismissal(ctx context.Context, server, invitation string) (domain.DismissalPreview, error) {
	preview, _, err := s.store.PreviewDismissal(ctx, server, invitation)
	return preview, err
}

func (s *Service) Dismiss(ctx context.Context, in domain.DismissalRequest) error {
	if domain.Scope(ctx) != nil || in.Server == "" {
		return domain.NewError(domain.ErrPermissionDenied, "Use the owner account on this server.", "")
	}
	preview, rows, err := s.store.PreviewDismissal(ctx, in.Server, in.Invitation)
	if err != nil {
		return err
	}
	stale := domain.NewError(domain.ErrRoomMismatch, "The selected positions or assignments changed. Refresh the preview.", "")
	lookup := map[string]store.DismissalSnapshot{}
	for _, row := range rows {
		lookup[row.Preview.Member] = row
	}
	selected := map[string]bool{}
	for _, choice := range in.Selected {
		row, ok := lookup[choice.Member]
		if !ok || selected[choice.Member] || row.Preview.Stamp != choice.Stamp {
			return stale
		}
		selected[choice.Member] = true
	}
	for _, seat := range preview.Seats {
		if !seat.Former && !selected[seat.Member] {
			return stale
		}
	}
	var changes []store.DismissalChange
	boards := map[string]json.RawMessage{}
	for _, choice := range in.Selected {
		row := lookup[choice.Member]
		p := row.Preview
		roles := choice.Successors
		if roles == nil {
			roles = map[string]string{}
		}
		for key, id := range roles {
			if selected[id] || !slices.ContainsFunc(p.Positions, func(pos domain.DismissalRole) bool {
				return pos.ID == key && slices.ContainsFunc(pos.Candidates, func(candidate domain.DismissalCandidate) bool { return candidate.ID == id })
			}) {
				return stale
			}
		}
		change := store.DismissalChange{Member: choice.Member, Stamp: choice.Stamp}
		if len(row.Board) > 0 {
			board := boards[p.Room]
			if board == nil {
				board = row.Board
			}
			action := map[string]any{"op": "dismiss", "member": p.Member, "title": "Dismiss " + p.Name}
			result, err := applyCompanyPolicy(ctx, map[string]any{
				"actor": "human_" + p.Room, "human": true, "room": p.Room, "board": board, "change": action,
				"dismissal": map[string]any{"member": p.Member, "successors": roles},
				"roster":    row.Roster, "workRoles": row.Work, "invitedSeats": row.Invited,
			})
			if err != nil {
				return err
			}
			boards[p.Room] = result.Board
			action["successors"] = roles
			raw, err := json.Marshal(action)
			if err != nil {
				return err
			}
			change.Commit = &domain.CompanyCommit{Action: raw, Revision: result.Revision, Board: result.Board, Roster: row.Roster, ID: result.ID}
			change.Notice = result.Message
		}
		changes = append(changes, change)
	}
	result, err := s.store.ApplyDismissal(ctx, in.Server, in.Invitation, changes)
	if err != nil {
		return err
	}
	s.stopDetachedSeats(result.Detached)
	s.emit("workspace.changed", "", struct{}{})
	for _, seat := range result.Detached {
		s.emit("roster.changed", seat.Room, struct{}{})
	}
	for _, notice := range result.Notices {
		msg := notice.Message
		s.emit("message.created", msg.RoomSlug, msg)
		s.emit("company.updated", msg.RoomSlug, map[string]any{"revision": notice.Revision})
		s.broker.NotifyRoom(msg.RoomSlug, WaitSignal{})
	}
	for _, slug := range result.Roadmaps {
		s.emit("roadmap.updated", slug, []domain.RoadmapItem{})
	}
	for _, id := range result.Deliveries {
		s.emitDelivery(ctx, id)
	}
	return nil
}
