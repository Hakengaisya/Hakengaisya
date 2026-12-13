package api

import (
	"encoding/json"
	"net/http"
)

func (h *Handlers) CompanyBoard(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.CompanyBoard(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handlers) CompanyAction(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackHost(r.Host) || !isLoopbackHost(r.RemoteAddr) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) || r.Header.Get("X-Hakengaisya-Owner") != "board" {
		writeAPIError(w, http.StatusForbidden, "FORBIDDEN", "Use the local project board.", "")
		return
	}
	var change json.RawMessage
	if err := decodeJSON(r, &change); err != nil {
		writeDomainError(w, err)
		return
	}
	view, err := h.svc.CompanyAction(r.Context(), r.PathValue("slug"), "", "", true, change)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
