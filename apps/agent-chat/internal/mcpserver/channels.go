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
	return s.waitResult(ctx, sessionID, res.Room, res)
}

func (s *Server) waitResult(ctx context.Context, session, room string, res domain.WaitForMessagesResult) CallToolResult {
	if len(res.Messages) > 0 && res.RoomEvent == "" && !res.TimedOut && !res.ChannelsChanged {
		return toolJSONResult(withQuestionRoute(res, s.questionRoute(ctx, session, room)), false)
	}
	return toolJSONResult(res, false)
}

func continuationPriority(step *domain.Continuation) int {
	if step == nil {
		return -1
	}
	switch step.Action {
	case "assigned":
		return 7
	case "current":
		return 6
	case "dispatch_existing":
		if step.NeedsStaff {
			return 4
		}
		return 5
	}
	if len(step.Candidates) > 0 {
		if step.Action == "held" {
			return 3
		}
		return 2
	}
	if step.Action == "held" {
		return 1
	}
	return 0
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
		if continuationPriority(next) > continuationPriority(result.Continuation) {
			result.Continuation = next
		}
		if next.Action == "assigned" {
			return
		}
	}
}
