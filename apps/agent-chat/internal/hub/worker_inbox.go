package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
)

// The worker receives only wake-eligible text. The Hub controls the destination,
// identity and reply sequence; the model never supplies any of those.
func (s *Service) workerInbox(ctx context.Context, m domain.Member, seq int64) (string, error) {
	fresh, err := s.store.GetMember(ctx, m.RoomSlug, m.MemberID)
	if err != nil {
		return "", err
	}
	if fresh.LastReadSeq >= seq {
		return "", nil
	}
	if fresh.Removed || fresh.Muted || !fresh.AutoWake || fresh.Status == domain.StatusOffline ||
		fresh.ConversationRef != m.ConversationRef || fresh.Workspace != m.Workspace || fresh.ClientType != m.ClientType || !managedClient(fresh.ClientType) {
		return "", errors.New("worker is no longer eligible")
	}
	after := fresh.LastReadSeq
	var b strings.Builder
	for after < seq {
		part, err := s.store.ReadMessages(ctx, domain.ReadMessagesInput{Room: m.RoomSlug, AfterSeq: after, Limit: domain.MaxReadLimit})
		if err != nil {
			return "", err
		}
		if len(part.Messages) == 0 {
			return "", errors.New("missing wake trigger")
		}
		for _, msg := range part.Messages {
			if msg.Seq > seq {
				return "", errors.New("missing wake trigger")
			}
			after = msg.Seq
			if msg.Kind != domain.KindPass && msg.Kind != domain.KindSystem && domain.MessageWakesMember(msg, fresh) {
				payload, err := json.Marshal(map[string]any{"seq": msg.Seq, "author": msg.AuthorName, "human": msg.AuthorIsHuman, "text": msg.Content})
				if err != nil {
					return "", err
				}
				if b.Len()+len(payload) > 256*1024 {
					return "", fmt.Errorf("pending wake messages exceed 256 KiB; review them in %s", profile.Current.AppName)
				}
				b.Write(payload)
				b.WriteByte('\n')
			}
			if after == seq {
				return b.String(), nil
			}
		}
	}
	return b.String(), nil
}

func parseWorkerReply(seq int64, answer string) (string, error) {
	var result struct {
		Seq   *int64  `json:"seq"`
		Reply *string `json:"reply"`
	}
	if json.Unmarshal([]byte(answer), &result) != nil || result.Seq == nil || *result.Seq != seq || result.Reply == nil {
		return "", fmt.Errorf("agent did not return a valid response for trigger #%d", seq)
	}
	if seq == 0 && *result.Reply != "" {
		return "", errors.New("invalid readiness reply")
	}
	return *result.Reply, nil
}

func (s *Service) deliverWorkerReply(ctx context.Context, m domain.Member, seq int64, answer string) error {
	reply, err := parseWorkerReply(seq, answer)
	if err != nil {
		return err
	}
	if seq == 0 {
		return nil
	}
	if strings.TrimSpace(reply) == "" {
		updated, err := s.store.AcknowledgeWorker(ctx, m, seq)
		if err == nil {
			s.emit("member.updated", m.RoomSlug, updated)
		}
		return err
	}
	_, err = s.PostMessage(ctx, domain.PostMessageInput{
		Room: m.RoomSlug, MemberID: m.MemberID, Content: reply, Kind: domain.KindChat,
		ReplyToSeq: &seq, ExpectedLastSeq: &seq, WorkerBinding: &m,
	})
	return err
}
