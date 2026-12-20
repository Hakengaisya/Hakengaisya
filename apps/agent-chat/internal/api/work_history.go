package api

import (
	"net/http"
	"strconv"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) WorkHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	input := domain.HistoryQuery{Project: q.Get("project"), IncludeProjects: q.Get("include_projects") == "true", Server: q.Get("server_id"), Room: q.Get("room"), Task: q.Get("task"), Department: q.Get("department"), Member: q.Get("member"), View: q.Get("view"), NotesOnly: q.Get("notes_only") == "true"}
	var err error
	if q.Has("before") {
		input.Before, err = strconv.ParseInt(q.Get("before"), 10, 64)
	}
	if err == nil && q.Has("limit") {
		input.Limit, err = strconv.Atoi(q.Get("limit"))
	}
	if err != nil {
		writeAPIError(w, 400, "INVALID_ARGUMENT", "Invalid history cursor or limit.", "")
		return
	}
	result, err := h.svc.WorkHistory(r.Context(), input, "", "")
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (h *Handlers) WriteWorkNote(w http.ResponseWriter, r *http.Request) {
	if !localBoardRequest(r, domain.Scope(r.Context()) != nil) {
		denied(w)
		return
	}
	var in domain.NoteInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	result, err := h.svc.AppendWorkNote(r.Context(), r.PathValue("slug"), "", "", in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}
