package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (h *Handlers) hasWorkViewer(r *http.Request) bool {
	ctx := r.Context()
	return h.meta.TokenRequired && (ctx.Value(ownerContextKey{}) == true || domain.Scope(ctx) != nil)
}

func (h *Handlers) OwnerUpcoming(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired || h.meta.AllowNonLoopback || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	slug := r.PathValue("slug")
	if r.Method == http.MethodGet {
		rows, err := h.svc.OwnerUpcoming(r.Context(), slug)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": rows})
		return
	}
	var in struct {
		Reference string `json:"reference"`
		Hold      *bool  `json:"hold"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || len(in.Reference) != 64 || in.Hold == nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Choose a current plan and pause state.", "")
		return
	}
	if err := h.svc.SetOwnerPlanHold(r.Context(), slug, in.Reference, *in.Hold); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"owner_held": *in.Hold})
}

type ownerPlanQuery struct {
	Reference string `json:"reference"`
	Revision  int64  `json:"revision"`
}

func (h *Handlers) readOwnerPlan(w http.ResponseWriter, r *http.Request) (ownerPlanQuery, bool) {
	var in ownerPlanQuery
	if !h.meta.TokenRequired || h.meta.AllowNonLoopback || !localBoardRequest(r, false) {
		denied(w)
		return in, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || len(in.Reference) != 64 || in.Revision < 1 {
		writeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Choose a current plan and board revision.", "")
		return in, false
	}
	return in, true
}

func (h *Handlers) CurrentOwnerTodo(w http.ResponseWriter, r *http.Request) {
	in, ok := h.readOwnerPlan(w, r)
	if !ok {
		return
	}
	target, err := h.svc.CurrentOwnerTodo(r.Context(), r.PathValue("slug"), in.Reference, in.Revision)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, target)
}

func (h *Handlers) CompareOwnerPlan(w http.ResponseWriter, r *http.Request) {
	in, ok := h.readOwnerPlan(w, r)
	if !ok {
		return
	}
	report, err := h.svc.CompareOwnerPlan(r.Context(), r.PathValue("slug"), in.Reference, in.Revision)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handlers) ReassignOwnerPlan(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired || h.meta.AllowNonLoopback || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	var in struct {
		Reference string `json:"reference"`
		Worker    string `json:"worker"`
		Revision  int64  `json:"revision"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || len(in.Reference) != 64 || in.Worker == "" || in.Revision < 1 {
		writeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Choose a current plan and a different employee.", "")
		return
	}
	if err := h.svc.ReassignOwnerPlan(r.Context(), r.PathValue("slug"), in.Reference, in.Worker, in.Revision); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"worker": in.Worker})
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
