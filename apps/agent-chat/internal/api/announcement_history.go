package api

import (
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) ChangeAnnouncementHistory(w http.ResponseWriter, r *http.Request) {
	var in domain.AnnouncementHistoryChange
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	room, err := h.svc.ChangeAnnouncementHistory(r.Context(), r.PathValue("slug"), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": room})
}
