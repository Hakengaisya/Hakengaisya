package api

import "net/http"

func (h *Handlers) ModelDirectory(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired {
		denied(w)
		return
	}
	result, err := h.svc.ModelDirectory(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
