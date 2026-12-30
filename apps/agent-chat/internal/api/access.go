package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const memberKeyRequired = "A valid access key is required."

// memberKeyPolicy authorizes invited member keys against their explicit channel grants.
func memberKeyPolicy(resolve func(context.Context, string) (*domain.Access, error)) AccessPolicy {
	return AccessPolicyFunc(func(r *http.Request, token string) AccessResult {
		if !strings.HasPrefix(token, "hkw_") {
			return AccessResult{Decision: AuthUnauthorized, Message: memberKeyRequired}
		}
		a, _ := resolve(r.Context(), domain.KeyHash(token))
		if a == nil {
			return AccessResult{Decision: AuthUnauthorized, Message: memberKeyRequired}
		}
		if !granted(r, a) {
			return AccessResult{Decision: AuthForbidden}
		}
		return AccessResult{Decision: AuthAllowed, Request: r.WithContext(domain.WithAccess(r.Context(), a))}
	})
}

func (h *Handlers) Directory(w http.ResponseWriter, r *http.Request) {
	if h.meta.TokenRequired && r.Context().Value(ownerContextKey{}) != true && domain.Scope(r.Context()) == nil {
		denied(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	d, err := h.svc.Directory(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, d)
}

func (h *Handlers) SaveServer(w http.ResponseWriter, r *http.Request) {
	if h.meta.TokenRequired && r.Context().Value(ownerContextKey{}) != true {
		denied(w)
		return
	}
	var in domain.ServerSettings
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	server, err := h.svc.ConfigureServer(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, server)
}

func (h *Handlers) SaveAccess(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired || r.Context().Value(ownerContextKey{}) != true {
		writeAPIError(w, 403, "AUTH_REQUIRED", "Enable owner authentication before inviting members.", "")
		return
	}
	var in domain.Access
	if r.Method == "DELETE" {
		id := r.PathValue("id")
		preview, err := h.svc.PreviewDismissal(r.Context(), "", id)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		req := domain.DismissalRequest{Server: preview.Server, Invitation: id}
		for _, row := range preview.Seats {
			if row.Former {
				continue
			}
			req.Selected = append(req.Selected, domain.DismissalSelection{Member: row.Member, Stamp: row.Stamp})
		}
		if err = h.svc.Dismiss(r.Context(), req); err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"token": ""})
		return
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	key, handoffs, err := h.svc.SaveAccessWithHandoffs(r.Context(), r.PathValue("id"), in, false)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, struct {
		Token        string   `json:"token"`
		HandoffRooms []string `json:"handoff_rooms,omitempty"`
	}{key, handoffs})
}

func (h *Handlers) Dismissal(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired || h.meta.AllowNonLoopback || r.Context().Value(ownerContextKey{}) != true || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		view, err := h.svc.PreviewDismissal(r.Context(), r.URL.Query().Get("server"), r.URL.Query().Get("invitation"))
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, view)
		return
	}
	var input domain.DismissalRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Server == "" || input.Selected == nil {
		writeAPIError(w, 400, "INVALID_ARGUMENT", "Select a current preview.", "")
		return
	}
	if err := h.svc.Dismiss(r.Context(), input); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, map[string]int{"released": len(input.Selected)})
}

func (h *Handlers) SaveGroup(w http.ResponseWriter, r *http.Request) {
	if !h.meta.TokenRequired || r.Context().Value(ownerContextKey{}) != true || domain.Scope(r.Context()) != nil {
		denied(w)
		return
	}
	var g domain.AccessGroup
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&g); err != nil || dec.Decode(new(any)) != io.EOF || (g.ID != "" && g.ID != r.PathValue("id")) {
		writeDomainError(w, domain.NewError(domain.ErrInvalidArgument, "Invalid group or permission fields.", ""))
		return
	}
	saved, err := h.svc.SaveGroup(r.Context(), r.PathValue("id"), g, r.Method == http.MethodDelete)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, saved)
}

func denied(w http.ResponseWriter) {
	writeAPIError(w, 403, "FORBIDDEN", "You do not have access to this action.", "")
}

// A scoped client must match an explicit route and channel, even if it knows a join code.
func granted(r *http.Request, a *domain.Access) bool {
	if r.URL.EscapedPath() != r.URL.Path {
		return false
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /ws", "GET /api/v1/meta", "GET /api/v1/directory", "GET /api/v1/rooms", "GET /api/v1/wait", "GET /api/v1/tasks", "GET /api/v1/work-history", "GET /api/v1/work-topology", "GET /api/v1/usage", "POST /api/v1/channels", "POST /api/v1/join", "POST /mcp", "GET /mcp", "DELETE /mcp":
		return true
	}
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/v1/attachments/") {
		return !strings.Contains(strings.TrimPrefix(r.URL.Path, "/api/v1/attachments/"), "/")
	}
	prefix := "/api/v1/rooms/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	slug, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, prefix), "/")
	id := a.Seats[slug]
	if id == "" {
		return false
	}
	if supplied := r.URL.Query().Get("member_id"); supplied != "" && supplied != id {
		return false
	}
	if r.Method == "GET" {
		switch action {
		case "upcoming-work":
			return a.Writable[slug] && a.May(domain.WorkPlan) && a.May(domain.WorkDispatch)
		case "", "wait", "messages", "questions", "members", "search", "company", "export.md", "roadmap":
			return true
		}
	}
	if card, ok := strings.CutPrefix(action, "delivery/"); ok && card != "" && !strings.Contains(card, "/") {
		return r.Method == "GET" || r.Method == "POST" && a.Writable[slug] && a.May(domain.WorkReview)
	}
	if item, ok := strings.CutSuffix(strings.TrimPrefix(action, "roadmap/"), "/tasks"); r.Method == "POST" && ok && strings.HasPrefix(action, "roadmap/") && item != "" && !strings.Contains(item, "/") {
		return a.Writable[slug]
	}
	if r.Method == "POST" && action == "roadmap" {
		return a.Writable[slug]
	}
	if seq, recall := strings.CutSuffix(strings.TrimPrefix(action, "messages/"), "/recall"); strings.HasPrefix(action, "messages/") && isSeq(seq) {
		// Edit and recall act on the member's own messages only; the handler pins the seat.
		return a.Writable[slug] && (r.Method == "PATCH" && !recall || r.Method == "POST" && recall)
	}
	if r.Method == "POST" {
		switch action {
		case "members", "members/" + id + "/heartbeat", "members/" + id + "/read", "members/" + id + "/status", "members/" + id + "/leave":
			return true
		case "comments":
			return true
		case "company", "work-notes":
			return a.Writable[slug] && r.Header.Get("X-Hakengaisya-Member") == "board" && r.Header.Get("X-Hakengaisya-Owner") == ""
		case "messages", "typing", "attachments", "questions":
			return a.Writable[slug]
		}
	}
	// Own name and position only; the service rejects any other member field.
	return r.Method == "PATCH" && action == "members/"+id
}

func isSeq(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
