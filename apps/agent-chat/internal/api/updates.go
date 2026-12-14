package api

import (
	"errors"
	"net/http"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/updater"
)

// WithUpdater mounts the owner's update routes: status, check and apply.
func WithUpdater(u *updater.Manager) RouterOption {
	return func(mux *http.ServeMux) {
		if u == nil {
			return
		}
		mux.HandleFunc("GET /api/v1/updates", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, u.Status())
		}))
		mux.HandleFunc("POST /api/v1/updates/check", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
			status, err := u.Check(r.Context())
			if err != nil {
				writeUpdateError(w, err, status)
				return
			}
			writeJSON(w, http.StatusOK, status)
		}))
		mux.HandleFunc("POST /api/v1/updates/setup-handover", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
			if !isLoopbackHost(r.Host) || !isLoopbackHost(r.RemoteAddr) || r.Header.Get("Origin") != "" {
				denied(w)
				return
			}
			var request struct {
				PID     int    `json:"pid"`
				BuildID string `json:"build_id"`
			}
			if err := decodeJSON(r, &request); err != nil {
				writeDomainError(w, err)
				return
			}
			if err := u.SetupHandover(request.PID, request.BuildID); err != nil {
				writeUpdateError(w, err, u.Status())
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting"})
		}))
		mux.HandleFunc("POST /api/v1/updates/apply", ownerOnly(func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				BuildID string `json:"build_id"`
			}
			if err := decodeJSON(r, &in); err != nil {
				writeDomainError(w, err)
				return
			}
			status, err := u.Apply(in.BuildID)
			if err != nil {
				writeUpdateError(w, err, status)
				return
			}
			writeJSON(w, http.StatusAccepted, status)
		}))
	}
}

// Updates replace the owner's program, so invited members and unauthenticated hubs never reach them.
func ownerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(ownerContextKey{}) != true || domain.Scope(r.Context()) != nil {
			denied(w)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func writeUpdateError(w http.ResponseWriter, err error, status updater.Status) {
	code, httpStatus := "UPDATE_SOURCE", http.StatusBadGateway
	switch {
	case errors.Is(err, updater.ErrBusy):
		code, httpStatus = "UPDATE_BUSY", http.StatusConflict
	case errors.Is(err, updater.ErrStale):
		code, httpStatus = "UPDATE_STALE", http.StatusConflict
	case errors.Is(err, updater.ErrNotNewer):
		code, httpStatus = "UPDATE_NOT_NEWER", http.StatusConflict
	case errors.Is(err, updater.ErrUnsupported):
		code, httpStatus = "UPDATE_UNSUPPORTED", http.StatusConflict
	}
	writeJSON(w, httpStatus, map[string]any{
		"error":  map[string]string{"code": code, "message": err.Error()},
		"status": status,
	})
}
