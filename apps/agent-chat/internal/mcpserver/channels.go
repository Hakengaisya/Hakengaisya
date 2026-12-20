package mcpserver

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// waitChannels runs an all-channel wait for an invitation key. The watched seats become wait
// bindings of the session only: Work actions in a channel still need join_room there.
func (s *Server) waitChannels(ctx context.Context, sessionID string, timeoutSec int, onlyMentions bool, after map[string]int64, advance bool, wrap func(error) CallToolResult) CallToolResult {
	res, err := s.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{
		AllChannels:  true,
		AfterSeqs:    after,
		TimeoutSec:   timeoutSec,
		OnlyMentions: onlyMentions,
		MCPSessionID: sessionID,
	})
	if err != nil {
		return wrap(err)
	}
	sess := s.getSession(sessionID)
	if sess == nil || res.ChannelsChanged {
		return toolJSONResult(res, false)
	}
	for _, c := range res.Channels {
		if c.Room != res.Room {
			sess.setWaitSeat(c.Room, c.MemberID)
			continue
		}
		switch res.RoomEvent {
		case domain.RoomEventKicked:
			sess.clearSeat(c.Room, c.MemberID)
		case domain.RoomEventOffline:
			sess.clearWaitSeat(c.Room, c.MemberID)
		default:
			sess.setWaitSeat(c.Room, c.MemberID)
		}
	}
	if advance && res.TimedOut {
		s.continueAfterWait(ctx, sessionID, &res, res.Channels)
	}
	return toolJSONResult(res, false)
}

func (s *Server) continueAfterWait(ctx context.Context, session string, result *domain.WaitForMessagesResult, seats []domain.ChannelSeat) {
	a := domain.Scope(ctx)
	if a == nil || !a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) {
		return
	}
	for _, seat := range seats {
		if seat.MemberID == "" || s.SessionSeat(session, seat.Room) != seat.MemberID {
			continue
		}
		next := s.svc.ContinueOnDuty(ctx, seat.Room, seat.MemberID, session)
		if next == nil {
			continue
		}
		if result.Continuation == nil || next.Action == "assigned" || next.PlanID != "" {
			result.Continuation = next
		}
		if next.Action == "assigned" {
			return
		}
	}
}
