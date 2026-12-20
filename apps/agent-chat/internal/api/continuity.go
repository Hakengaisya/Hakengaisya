package api

import (
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) hasWorkViewer(r *http.Request) bool {
	ctx := r.Context()
	return h.meta.TokenRequired && (ctx.Value(ownerContextKey{}) == true || domain.Scope(ctx) != nil)
}

func (h *Handlers) UpcomingWork(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.hasWorkViewer(r) {
		denied(w)
		return
	}
	result, err := h.svc.UpcomingWork(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}
