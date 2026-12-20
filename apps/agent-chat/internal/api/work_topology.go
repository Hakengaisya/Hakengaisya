package api

import "net/http"

func (h *Handlers) WorkTopology(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	result, err := h.svc.WorkTopologyView(r.Context(), r.URL.Query().Get("server_id"), h.hasWorkViewer(r))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
