package hub

import (
	"context"
	"encoding/json"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (s *Service) withDeliveryReceipts(ctx context.Context, slug, seat string, board, inbox json.RawMessage) (json.RawMessage, error) {
	if len(board) == 0 {
		return inbox, nil
	}
	cards, err := s.store.DeliveryBoard(ctx, slug, board)
	if err != nil {
		return nil, err
	}
	for id, card := range cards {
		if card.QuestionID == "" || seat != card.Worker && seat != card.Reviewer {
			delete(cards, id)
		}
	}
	if len(cards) == 0 {
		return inbox, nil
	}
	var result map[string]json.RawMessage
	if err = json.Unmarshal(inbox, &result); err != nil {
		return nil, err
	}
	result["approvals"], err = json.Marshal(cards)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (s *Service) emitDelivery(ctx context.Context, id string) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if q, e := s.store.GetQuestion(readCtx, id); e == nil {
		s.emit("question.updated", q.RoomSlug, q)
		if room, e := s.store.GetRoom(readCtx, q.RoomSlug); e == nil {
			s.emit("room.updated", room.Slug, room)
		}
		s.broker.NotifyQuestion(id)
	}
}

func (s *Service) Delivery(ctx context.Context, chat, id string) (domain.DeliveryCard, error) {
	return s.store.Delivery(ctx, chat, id)
}

// A review writes its decision in the board's transaction. A permission-only answer never starts a board action.
func (s *Service) DecideDelivery(ctx context.Context, w domain.DeliveryWrite) (domain.DeliveryCard, error) {
	card, reused, err := s.store.DeliveryReplay(ctx, w)
	if err != nil || reused {
		return card, err
	}
	d := w.Decision
	if d.DeliveryRef != card.DeliveryRef || card.Stale || card.Closed {
		return domain.DeliveryCard{}, domain.NewError(domain.ErrDeliveryChanged, "Refresh this delivery before deciding.", "")
	}
	if d.Review != "" && !card.CanReview || d.Merge != "" && !card.CanMerge {
		return domain.DeliveryCard{}, domain.NewError(domain.ErrPermissionDenied, "This decision belongs to a different person.", "")
	}
	if d.Review == "accept" || d.Review == "return" {
		change, _ := json.Marshal(map[string]any{"op": d.Review, "id": card.Task, "version": card.Version, "note": d.Note, "evidence": d.Evidence, "review_revision": d.ReviewRevision})
		actor, owner, member := "", true, false
		if a := domain.Scope(ctx); a != nil {
			actor, owner, member = a.Seats[card.Project], false, true
		}
		_, err = s.companyAction(ctx, card.Project, actor, "", owner, member, change, nil, &w, false)
	} else {
		err = s.store.RecordDeliveryChoice(ctx, w)
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil {
		if current, ok, retryErr := s.store.DeliveryReplay(readCtx, w); retryErr == nil && ok {
			return current, nil
		}
		return domain.DeliveryCard{}, err
	}
	if d.Review != "accept" && d.Review != "return" {
		s.emitDelivery(readCtx, w.QuestionID)
		if view, e := s.store.Company(readCtx, card.Project); e == nil {
			s.emit("company.updated", card.Project, map[string]any{"revision": view.Revision})
		}
	}
	return s.store.Delivery(readCtx, w.Chat, w.QuestionID)
}
