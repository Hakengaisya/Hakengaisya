package api

import (
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) Delivery(w http.ResponseWriter, r *http.Request) {
	chat, id := r.PathValue("slug"), r.PathValue("id")
	member := domain.Scope(r.Context()) != nil
	if !member && r.Context().Value(ownerContextKey{}) != true {
		denied(w)
		return
	}
	var card domain.DeliveryCard
	var err error
	if r.Method == http.MethodGet {
		card, err = h.svc.Delivery(r.Context(), chat, id)
	} else {
		if !localBoardRequest(r, member) {
			denied(w)
			return
		}
		var d domain.DeliveryDecision
		if err = decodeJSON(r, &d); err == nil {
			card, err = h.svc.DecideDelivery(r.Context(), domain.DeliveryWrite{Chat: chat, QuestionID: id, Decision: d})
		}
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}
