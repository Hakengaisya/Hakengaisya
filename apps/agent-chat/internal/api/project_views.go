package api

import (
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) SaveProjectView(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	var input domain.ProjectViewInput
	if err := decodeJSON(r, &input); err != nil {
		writeDomainError(w, err)
		return
	}
	saved, err := h.svc.SaveProjectView(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
