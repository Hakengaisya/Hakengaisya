package mcpserver

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// waitChannels runs an all-channel wait for an invitation key. The watched seats become wait
// bindings of the session only: Work actions in a channel still need join_room there.
func (s *Server) waitChannels(ctx context.Context, sessionID string, timeoutSec int, onlyMentions bool, after map[string]int64, wrap func(error) CallToolResult) CallToolResult {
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
	return toolJSONResult(res, false)
}
