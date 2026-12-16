package api

import (
	"encoding/json"
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) CompanyBoard(w http.ResponseWriter, r *http.Request) {
	if task := r.URL.Query().Get("compare_task"); task != "" {
		result, err := h.svc.CompareAssignments(r.Context(), r.PathValue("slug"), task)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, result)
		return
	}
	view, err := h.svc.CompanyBoard(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func localBoardRequest(r *http.Request, member bool) bool {
	allowed := r.Header.Get("X-Hakengaisya-Owner") == "board" && r.Header.Get("X-Hakengaisya-Member") == ""
	if member {
		allowed = r.Header.Get("X-Hakengaisya-Member") == "board" && r.Header.Get("X-Hakengaisya-Owner") == ""
	}
	return isLoopbackHost(r.Host) && isLoopbackHost(r.RemoteAddr) && (r.Header.Get("Origin") == "" || r.Header.Get("Origin") == "http://"+r.Host) && allowed
}

func (h *Handlers) CompanyAction(w http.ResponseWriter, r *http.Request) {
	member := domain.Scope(r.Context()) != nil
	if !localBoardRequest(r, member) {
		writeAPIError(w, http.StatusForbidden, "FORBIDDEN", "Use the local project board.", "")
		return
	}
	var change json.RawMessage
	if err := decodeJSON(r, &change); err != nil {
		writeDomainError(w, err)
		return
	}
	var view domain.CompanyView
	var err error
	if member {
		view, err = h.svc.CompanyMemberAction(r.Context(), r.PathValue("slug"), change)
	} else {
		view, err = h.svc.CompanyAction(r.Context(), r.PathValue("slug"), "", "", true, change)
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
