package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
)

func (h *Handlers) TaskUsageSources(w http.ResponseWriter, r *http.Request) {
	if h.meta.AllowNonLoopback || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	slug := r.PathValue("slug")
	if r.Method == http.MethodPatch {
		var in domain.TaskUsageSetting
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			writeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Check the usage source fields.", "")
			return
		}
		if err := h.svc.SetTaskUsage(r.Context(), slug, in); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	sources, err := h.svc.TaskUsageSources(r.Context(), slug)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

func (h *Handlers) LocalCLI(w http.ResponseWriter, r *http.Request) {
	if h.meta.AllowNonLoopback || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"clients": hub.LocalClients()})
		return
	}
	var in hub.CLIRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Check the CLI connection fields.", "")
		return
	}
	result, err := h.svc.LocalCLI(r.Context(), r.PathValue("slug"), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
