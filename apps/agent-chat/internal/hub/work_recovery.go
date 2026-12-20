package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/store"
)

type workRecovery struct {
	revision int64
	role     string
}

// RunWorkRecovery checks only undelivered Work events. The normal wake path owns
// new messages, active timers, retries and human confirmation of interrupted runs.
func (s *Service) RunWorkRecovery(ctx context.Context, interval time.Duration) {
	if interval <= 0 || domain.Scope(ctx) != nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.wakeMu.Lock()
			stopping := s.stopping
			s.wakeMu.Unlock()
			if stopping {
				return
			}
			check, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.recoverWork(check, interval)
			cancel()
			if err != nil && ctx.Err() == nil {
				fmt.Fprintln(os.Stderr, "Work recovery could not finish. Inspect the client and current notice.")
			}
		}
	}
}

// Attempt at most one eligible notice per pass, leaving all task and read cursors alone.
func (s *Service) recoverWork(ctx context.Context, interval time.Duration) error {
	pending, err := s.store.PendingWakes(ctx)
	if err != nil {
		return err
	}
	for _, item := range pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		if item.State != "" || item.Attempt != "" {
			continue
		}
		room, err := s.store.GetRoom(ctx, item.Room)
		if err != nil {
			return err
		}
		if roomHeld(room) || checkWorkChannel(room) != nil {
			continue
		}
		m, err := s.store.GetMember(ctx, item.Room, item.MemberID)
		if err != nil {
			return err
		}
		harness, _, supported := SupportsAutoResume(m.ClientType)
		if !supported || managedClient(m.ClientType) || !realSession(m.ConversationRef) || !m.AutoWake ||
			m.Status != domain.StatusIdle || m.Muted || m.IsHuman || m.Removed || m.LastDeliveredSeq >= item.Seq {
			continue
		}
		if s.recoveryBusy(sessionWakeKey(harness, m.ConversationRef)) {
			continue
		}
		view, err := s.store.Company(ctx, item.Room)
		if err != nil {
			return err
		}
		var board taskBoard
		if len(view.Board) == 0 {
			continue
		}
		if err := json.Unmarshal(view.Board, &board); err != nil {
			return err
		}
		notices, err := s.store.TaskNotices(ctx, item.Room)
		if err != nil {
			return err
		}
		role := recoveryRole(&board, notices, item, time.Now().Add(-interval))
		roles, invited := view.WorkRoles[m.MemberID]
		if role == "" || !invited || role != "stop" && !slices.Contains(roles, role) {
			continue
		}
		page, err := s.store.ReadMessages(ctx, domain.ReadMessagesInput{Room: room.Slug, AfterSeq: item.Seq - 1, Limit: 1})
		if err != nil {
			return err
		}
		if len(page.Messages) != 1 || page.Messages[0].Seq != item.Seq || !messageMatchesWakeTarget(page.Messages[0], m) {
			continue
		}
		if harness == "antigravity" && s.resumeRunner == nil && diagnoseAntigravityDesktopSession(m.ConversationRef, "") != "" {
			continue
		}
		opts := resumeOptions{recovery: &workRecovery{revision: view.Revision, role: role}}
		result, err := s.launchResume(ctx, room, m, &page.Messages[0], "work_recovery", opts)
		if err != nil || result.Pending || result.Woken {
			return err
		}
	}
	return nil
}

func recoveryRole(board *taskBoard, notices map[string]store.TaskNotice, item store.PendingWake, before time.Time) string {
	for _, j := range board.Jobs {
		notice, ok := notices[j.ID]
		if !ok || notice.Seq != item.Seq || notice.At.IsZero() || notice.At.After(before) || j.Dispute != "" {
			continue
		}
		switch {
		case j.State == "stopping" && j.Worker == item.MemberID:
			// An employee must be able to acknowledge a stop after losing execution rights.
			return "stop"
		case j.State == "assigned" && j.Worker == item.MemberID:
			return domain.WorkExecute
		case j.State == "review" && j.Worker != item.MemberID && j.Reviewer == item.MemberID && !j.ReviewPolicy.PeerSignoff(j.Reviewer, item.Room):
			return domain.WorkReview
		}
	}
	return ""
}

func (s *Service) recoveryBusy(key string) bool {
	s.wakeMu.Lock()
	defer s.wakeMu.Unlock()
	return s.recoveryBusyLocked(key)
}

func (s *Service) recoveryBusyLocked(key string) bool {
	return s.stopping || s.wakeInFlight[key] || s.wakeTimers[key] != nil || s.wakeConflictRetries[key] != 0 ||
		time.Since(s.wakeLastRun[key]) < s.wakeCooldown
}

func (s *Service) claimRecovery(ctx context.Context, m domain.Member, seq int64, attempt string, r *workRecovery) (bool, error) {
	siblings, err := s.store.ListMembersByConversationRef(ctx, m.ConversationRef)
	if err != nil || len(siblings) == 0 {
		return false, err
	}
	sessions := s.snapshotActiveSessions()
	if sessions == nil {
		return false, nil
	}
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	for _, sib := range siblings {
		if sib.Status.IsActive() || s.waiterCounts[sib.MemberID] > 0 || sessions[sib.MCPSessionID] {
			return false, nil
		}
	}
	s.wakeMu.Lock()
	stopping := s.stopping
	s.wakeMu.Unlock()
	if stopping || ctx.Err() != nil {
		return false, nil
	}
	return s.store.ClaimWorkRecovery(ctx, m, seq, r.revision, r.role, attempt)
}
