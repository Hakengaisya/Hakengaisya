package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	agentchat "github.com/agent-chat/agent-chat"
	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/installer"
	"github.com/agent-chat/agent-chat/internal/profile"
)

type ServerMeta struct {
	Version          string
	Addr             string
	DBPath           string
	TokenRequired    bool
	AllowNonLoopback bool
	AllowedOrigins   []string
}

type Handlers struct {
	svc  *hub.Service
	meta ServerMeta
}

func NewHandlers(svc *hub.Service, meta ServerMeta) *Handlers {
	return &Handlers{svc: svc, meta: meta}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg, hint string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
			"hint":    hint,
		},
	})
}

func writeDomainError(w http.ResponseWriter, err error) {
	if strings.Contains(err.Error(), "company seat in use") {
		writeAPIError(w, http.StatusConflict, "SEAT_IN_USE", "Release this employee or replace their leadership position before changing the session. Use offline to pause.", "")
		return
	}
	if de, ok := domain.AsError(err); ok {
		status := http.StatusBadRequest
		switch de.Code {
		case domain.ErrRoomNotFound, domain.ErrMemberNotFound, domain.ErrReplyTargetNotFound, domain.ErrQuestionNotFound, domain.ErrMessageNotFound:
			status = http.StatusNotFound
		case domain.ErrPermissionDenied:
			status = http.StatusForbidden
		case domain.ErrDeliveryChanged, domain.ErrHistoryChanged, domain.ErrTaskCancelled, domain.ErrGroupConflict, domain.ErrRoomAlreadyExists, domain.ErrQuestionClosed, domain.ErrRoomMismatch, domain.ErrSeatInUse, domain.ErrMessageImmutable:
			status = http.StatusConflict
		case domain.ErrRoomPaused, domain.ErrMemberMuted, domain.ErrMemberOffline, domain.ErrMemberRemoved, domain.ErrAutoTurnLimitReached:
			status = http.StatusConflict
		case domain.ErrInternal:
			status = http.StatusInternalServerError
		}
		writeJSON(w, status, map[string]any{"error": de})
		return
	}
	if errors.Is(err, os.ErrNotExist) {
		writeAPIError(w, http.StatusNotFound, "NOT_FOUND", err.Error(), "")
		return
	}
	writeAPIError(w, http.StatusInternalServerError, string(domain.ErrInternal), err.Error(), "")
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	if err := dec.Decode(dst); err != nil {
		return domain.NewError(domain.ErrInvalidArgument, "invalid JSON body: "+err.Error(), "")
	}
	return nil
}

func (h *Handlers) Healthz(w http.ResponseWriter, r *http.Request) {
	exe, _ := os.Executable()
	build := installer.CurrentBuild()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"setup_handover": !h.meta.AllowNonLoopback && h.meta.TokenRequired,
		"service":        profile.Current.ServiceName,
		"version":        h.meta.Version,
		"build_id":       build.BuildID,
		"commit":         build.Commit,
		"pid":            os.Getpid(),
		"addr":           h.meta.Addr,
		"executable":     exe,
		"token_required": h.meta.TokenRequired,
	})
}

func (h *Handlers) Meta(w http.ResponseWriter, r *http.Request) {
	if domain.Scope(r.Context()) != nil {
		writeJSON(w, 200, map[string]any{
			"service":        profile.Current.ServiceName,
			"app_name":       profile.Current.AppName,
			"page_title":     profile.Current.PageTitle,
			"version":        h.meta.Version,
			"token_required": true,
		})
		return
	}
	exe, _ := os.Executable()
	baseURL := "http://" + r.Host
	if r.Host == "" {
		baseURL = "http://" + h.meta.Addr
	}
	build := installer.CurrentBuild()
	writeJSON(w, http.StatusOK, map[string]any{
		"service":        profile.Current.ServiceName,
		"app_name":       profile.Current.AppName,
		"page_title":     profile.Current.PageTitle,
		"cli_name":       profile.Current.CLIName,
		"skill_name":     profile.Current.SkillName,
		"token_env_var":  profile.Current.TokenEnvVar(),
		"version":        h.meta.Version,
		"build_id":       build.BuildID,
		"commit":         build.Commit,
		"addr":           h.meta.Addr,
		"base_url":       baseURL,
		"mcp_http_url":   baseURL + "/mcp",
		"mcp_sse_url":    baseURL + "/mcp/sse",
		"executable":     installer.StableEntry(exe),
		"db_path":        h.meta.DBPath,
		"token_required": h.meta.TokenRequired,
		"pid":            os.Getpid(),
	})
}

// LicenseText serves the embedded GPL-3.0-only LICENSE text offline.
func (h *Handlers) LicenseText(w http.ResponseWriter, r *http.Request) {
	writePlainText(w, agentchat.LicenseText)
}

// NoticeText serves copyright, historical and third-party notices offline.
func (h *Handlers) NoticeText(w http.ResponseWriter, r *http.Request) {
	writePlainText(w, agentchat.NoticeText)
}

func writePlainText(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (h *Handlers) ListRooms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	includeArchived := q.Get("include_archived") == "true" || q.Get("include_archived") == "1"
	workspace := strings.TrimSpace(q.Get("workspace"))
	res, err := h.svc.ListRoomsWithMatch(r.Context(), includeArchived, workspace)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) CreateRoom(w http.ResponseWriter, r *http.Request) {
	var in domain.CreateRoomInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if len(in.AccessIDs) > 0 && (!h.meta.TokenRequired || r.Context().Value(ownerContextKey{}) != true || domain.Scope(r.Context()) != nil) {
		denied(w)
		return
	}
	room, err := h.svc.CreateRoom(r.Context(), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"room": room})
}

func (h *Handlers) EnsureChannel(w http.ResponseWriter, r *http.Request) {
	var in domain.EnsureChannelInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	res, err := h.svc.EnsureChannel(r.Context(), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	status := http.StatusOK
	if res.Created {
		status = http.StatusCreated
	}
	writeJSON(w, status, res)
}

// RoadmapToTask turns a roadmap item into a Work task: {room, department, title?, acceptance, writes?}.
func (h *Handlers) RoadmapToTask(w http.ResponseWriter, r *http.Request) {
	var in domain.RoadmapTaskInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	res, err := h.svc.RoadmapToTask(r.Context(), r.PathValue("slug"), r.PathValue("item"), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// Usage sums reported task usage within the caller's reading scope.
func (h *Handlers) Usage(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := domain.UsageQuery{
		ServerID: v.Get("server_id"), GroupBy: v.Get("group_by"), Room: v.Get("room"),
		Project: v.Get("project"), IncludeProjects: v.Get("include_projects") == "true",
		Department: v.Get("department"), Member: v.Get("member"), Task: v.Get("task"),
	}
	var err error
	if q.From, err = domain.UsageBound(v.Get("from")); err == nil {
		q.To, err = domain.UsageBound(v.Get("to"))
	}
	var summary domain.UsageSummary
	if err == nil {
		summary, err = h.svc.Usage(r.Context(), q)
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, summary)
}

// SessionUsageSources lists, for the owner on this machine only, a channel's seats connected to a
// CLI session and whether everything that session logs is counted. PATCH {member_id,
// client_type, conversation_ref, enabled, forget?} changes one seat and returns the list.
func (h *Handlers) SessionUsageSources(w http.ResponseWriter, r *http.Request) {
	if h.meta.AllowNonLoopback || !localBoardRequest(r, false) {
		denied(w)
		return
	}
	slug := r.PathValue("slug")
	if r.Method == http.MethodPatch {
		var in domain.UsageSessionSetting
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			writeAPIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Send member_id, client_type, conversation_ref and enabled.", "")
			return
		}
		if err := h.svc.SetUsageSession(r.Context(), slug, in); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	sources, err := h.svc.UsageSessionSources(r.Context(), slug)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

// Tasks lists the Work tasks of a server's channels the caller may see.
func (h *Handlers) Tasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	decisions := q.Get("include_decisions") == "true"
	var body map[string]any
	var err error
	if decisions && q.Get("include_seat_names") == "true" && h.hasWorkViewer(r) {
		body, err = h.svc.DesktopTasks(r.Context(), q.Get("server_id"))
	} else {
		body, err = h.svc.TaskList(r.Context(), q.Get("server_id"), decisions)
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, body)
}

// Roadmap reads a roadmap channel's checklist, or applies {"changes": [...]} when posted.
func (h *Handlers) Roadmap(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var (
		items []domain.RoadmapItem
		err   error
	)
	if r.Method == http.MethodPost {
		var in struct {
			Changes []domain.RoadmapChange `json:"changes"`
		}
		if err := decodeJSON(r, &in); err != nil {
			writeDomainError(w, err)
			return
		}
		items, err = h.svc.UpdateRoadmap(r.Context(), slug, in.Changes)
	} else {
		items, err = h.svc.Roadmap(r.Context(), slug)
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handlers) GetRoom(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	room, members, err := h.svc.WhoIsOnline(r.Context(), slug)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": room, "members": members, "typing": h.svc.ListTyping(room.Slug)})
}

func (h *Handlers) UpdateRoom(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var in domain.UpdateRoomInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	room, handoffs, err := h.svc.UpdateRoomWithHandoffs(r.Context(), slug, in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Room         domain.Room `json:"room"`
		HandoffRooms []string    `json:"handoff_rooms,omitempty"`
	}{room, handoffs})
}

// SetOwnFeeds gives a project channel Work feeds of its own or returns it to the shared pair:
// {"own": bool}.
func (h *Handlers) SetOwnFeeds(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Own *bool `json:"own"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if in.Own == nil {
		writeDomainError(w, domain.NewError(domain.ErrInvalidArgument, "Set own to true or false.", ""))
		return
	}
	rooms, err := h.svc.SetOwnFeeds(r.Context(), r.PathValue("slug"), *in.Own)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms})
}

func (h *Handlers) PreviewDeletion(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.DeletionPreview(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handlers) DeleteRoom(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	expected := r.Header.Get("If-Match")
	if r.Header.Get("Origin") != "" && (expected == "" || !localBoardRequest(r, false)) {
		denied(w)
		return
	}
	if err := h.svc.DeleteRoomAt(r.Context(), slug, expected); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) ListMembers(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	room, members, err := h.svc.WhoIsOnline(r.Context(), slug)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": room, "members": members, "typing": h.svc.ListTyping(room.Slug)})
}

func (h *Handlers) JoinRoom(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	var in domain.JoinRoomInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if slug != "" {
		in.Room = slug
	}
	res, err := h.svc.JoinRoom(r.Context(), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) UpdateMember(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	var in domain.UpdateMemberInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	m, err := h.svc.UpdateMember(r.Context(), slug, memberID, in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m})
}

func (h *Handlers) RemoveMember(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	m, err := h.svc.RemoveMember(r.Context(), slug, memberID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m})
}

func (h *Handlers) InviteAgent(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var in domain.InviteAgentInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	in.Room = slug
	res, err := h.svc.InviteAgent(r.Context(), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) WakeMember(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	var in struct {
		Reason       string `json:"reason"`
		Force        bool   `json:"force"`
		RetryAttempt string `json:"retry_attempt,omitempty"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &in); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	res, err := h.svc.WakeMember(r.Context(), domain.WakeMemberInput{
		Room:         slug,
		MemberID:     memberID,
		Reason:       in.Reason,
		Force:        in.Force,
		RetryAttempt: in.RetryAttempt,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) SetMemberStatus(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	var in struct {
		Status domain.MemberStatus `json:"status"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	m, err := h.svc.SetStatus(r.Context(), slug, memberID, in.Status)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m})
}

func (h *Handlers) HeartbeatMember(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	var in struct {
		MCPSessionID string `json:"mcp_session_id"`
	}
	if r.Body != nil {
		_ = decodeJSON(r, &in)
	}
	if sid == "" {
		sid = strings.TrimSpace(in.MCPSessionID)
	}
	if domain.Scope(r.Context()) != nil {
		sid = ""
	}
	h.svc.TouchMember(r.Context(), slug, memberID, sid)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handlers) SetTyping(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var in struct {
		MemberID    string `json:"member_id"`
		DisplayName string `json:"display_name"`
		IsHuman     bool   `json:"is_human"`
		Typing      bool   `json:"typing"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if a := domain.Scope(r.Context()); a != nil {
		in.MemberID = a.Seats[slug]
		in.DisplayName = a.Name
		in.IsHuman = false
	}
	ev, err := h.svc.SetTyping(r.Context(), slug, in.MemberID, in.DisplayName, in.IsHuman, in.Typing)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"typing": ev})
}

func (h *Handlers) LeaveMember(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	m, err := h.svc.LeaveRoom(r.Context(), slug, memberID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m})
}

func (h *Handlers) MarkMemberRead(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	memberID := r.PathValue("member_id")
	var in struct {
		LastReadSeq int64 `json:"last_read_seq"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	m, err := h.svc.MarkRead(r.Context(), slug, memberID, in.LastReadSeq)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m})
}

func (h *Handlers) SetHumanProfile(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var in struct {
		Nickname string `json:"nickname"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	m, err := h.svc.SetHumanNickname(r.Context(), slug, in.Nickname)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": m})
}

func (h *Handlers) ReadMessages(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	q := r.URL.Query()
	memberID := strings.TrimSpace(q.Get("member_id"))
	markRead := q.Get("mark_read") == "true" || q.Get("mark_read") == "1"
	tail := q.Get("tail") == "true" || q.Get("tail") == "1"
	beforeSeq, _ := strconv.ParseInt(q.Get("before_seq"), 10, 64)
	useCursor := !q.Has("after_seq") && !tail && beforeSeq == 0 && memberID != ""
	afterSeq, _ := strconv.ParseInt(q.Get("after_seq"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	includePasses := q.Get("include_passes") == "true" || q.Get("include_passes") == "1"

	res, err := h.svc.ReadMessages(r.Context(), domain.ReadMessagesInput{
		Room:            slug,
		MemberID:        memberID,
		AfterSeq:        afterSeq,
		BeforeSeq:       beforeSeq,
		Tail:            tail,
		UseMemberCursor: useCursor,
		MarkRead:        markRead,
		Limit:           limit,
		IncludePasses:   includePasses,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) SearchMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	room := r.PathValue("slug")
	if room == "" {
		room = strings.TrimSpace(q.Get("room"))
	}
	queryText := strings.TrimSpace(q.Get("q"))
	if queryText == "" {
		queryText = strings.TrimSpace(q.Get("query"))
	}
	commitSHA := strings.TrimSpace(q.Get("commit_sha"))
	if commitSHA == "" {
		commitSHA = strings.TrimSpace(q.Get("commit"))
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	onlyDecisions := q.Get("only_decisions") == "true" || q.Get("only_decisions") == "1"

	res, err := h.svc.SearchMessages(r.Context(), domain.SearchMessagesInput{
		Room:          room,
		Query:         queryText,
		CommitSHA:     commitSHA,
		ReviewStatus:  domain.ReviewStatus(strings.TrimSpace(q.Get("review_status"))),
		Kind:          domain.MessageKind(strings.TrimSpace(q.Get("kind"))),
		Author:        strings.TrimSpace(q.Get("author")),
		OnlyDecisions: onlyDecisions,
		Limit:         limit,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) PostMessage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var in struct {
		MemberID        string              `json:"member_id"`
		AuthorName      string              `json:"author_name"`
		AsHuman         bool                `json:"as_human"`
		Content         string              `json:"content"`
		Kind            domain.MessageKind  `json:"kind"`
		ReplyToSeq      *int64              `json:"reply_to_seq"`
		Mentions        []string            `json:"mentions"`
		CommitSHA       string              `json:"commit_sha"`
		ReviewStatus    domain.ReviewStatus `json:"review_status"`
		AttachmentIDs   []string            `json:"attachment_ids"`
		ExpectedLastSeq *int64              `json:"expected_last_seq"`
		AbortIfStale    bool                `json:"abort_if_stale"`
		AbortIfHuman    bool                `json:"abort_if_human"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}

	var (
		res domain.PostMessageResult
		err error
	)
	if strings.HasSuffix(r.URL.Path, "/comments") {
		if in.Kind != "" && in.Kind != domain.KindComment {
			denied(w)
			return
		}
		in.Kind = domain.KindComment
	}
	if a := domain.Scope(r.Context()); a != nil {
		if in.MemberID != "" && in.MemberID != a.Seats[slug] || in.Kind == "decision" && a.Role != "lead" {
			denied(w)
			return
		}
		in.AsHuman = false
		in.MemberID = a.Seats[slug]
		in.AuthorName = ""
	}
	if in.AsHuman || (in.MemberID == "" && strings.TrimSpace(in.AuthorName) != "") {
		res, err = h.svc.PostHumanMessage(r.Context(), slug, in.AuthorName, in.Content, in.Kind, in.ReplyToSeq, in.Mentions, in.CommitSHA, in.ReviewStatus, in.AttachmentIDs)
	} else {
		res, err = h.svc.PostMessage(r.Context(), domain.PostMessageInput{
			Room:            slug,
			MemberID:        in.MemberID,
			Content:         in.Content,
			Kind:            in.Kind,
			ReplyToSeq:      in.ReplyToSeq,
			Mentions:        in.Mentions,
			CommitSHA:       in.CommitSHA,
			ReviewStatus:    in.ReviewStatus,
			AttachmentIDs:   in.AttachmentIDs,
			ExpectedLastSeq: in.ExpectedLastSeq,
			AbortIfStale:    in.AbortIfStale,
			AbortIfHuman:    in.AbortIfHuman,
		})
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) UploadAttachments(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	// Cap overall multipart request size cleanly (up to MaxAttachmentsPerMessage files, 64MB each, capped at 128MB per batch).
	r.Body = http.MaxBytesReader(w, r.Body, (128<<20)+1024*1024)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), "invalid multipart upload: "+err.Error(), "")
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		files = r.MultipartForm.File["files"]
	}
	if len(files) == 0 {
		writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), "no files uploaded (expected multipart field 'file')", "")
		return
	}
	if len(files) > domain.MaxAttachmentsPerMessage {
		writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), fmt.Sprintf("too many files (max %d per upload)", domain.MaxAttachmentsPerMessage), "")
		return
	}

	uploaded := make([]domain.Attachment, 0, len(files))
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), "open uploaded file: "+err.Error(), "")
			return
		}
		att, err := h.svc.UploadAttachment(r.Context(), slug, fh.Filename, fh.Header.Get("Content-Type"), f)
		_ = f.Close()
		if err != nil {
			writeDomainError(w, err)
			return
		}
		uploaded = append(uploaded, att)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"attachments": uploaded})
}

func (h *Handlers) ServeAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	att, err := h.svc.GetAttachment(r.Context(), id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if a := domain.Scope(r.Context()); a != nil && a.Seats[att.RoomSlug] == "" {
		denied(w)
		return
	}
	if _, statErr := os.Stat(att.LocalPath); statErr != nil {
		writeAPIError(w, http.StatusNotFound, "ATTACHMENT_NOT_FOUND", "attachment file missing on disk", "")
		return
	}

	_, _, inlineSafe := domain.ClassifyAttachment(att.Name, att.ContentType)
	forceDownload := r.URL.Query().Get("download") == "1" || r.URL.Query().Get("download") == "true" || !inlineSafe

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !h.meta.TokenRequired {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'none'; script-src 'none'")
	if att.ContentType != "" {
		w.Header().Set("Content-Type", att.ContentType)
	}
	encodedName := url.PathEscape(att.Name)
	if forceDownload {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", encodedName))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", encodedName))
	}
	http.ServeFile(w, r, att.LocalPath)
}

func (h *Handlers) GCAttachments(w http.ResponseWriter, r *http.Request) {
	var in domain.GCAttachmentsInput
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &in); err != nil {
			writeDomainError(w, err)
			return
		}
	}
	res, err := h.svc.GCAttachments(r.Context(), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) ToggleDecision(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), "invalid seq", "")
		return
	}
	var in struct {
		IsDecision   bool                 `json:"is_decision"`
		CommitSHA    *string              `json:"commit_sha"`
		ReviewStatus *domain.ReviewStatus `json:"review_status"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	msg, err := h.svc.SetMessageDecision(r.Context(), slug, seq, in.IsDecision, in.CommitSHA, in.ReviewStatus)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (h *Handlers) EditMessage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), "invalid seq", "")
		return
	}
	var in struct {
		MemberID   string `json:"member_id"`
		AuthorName string `json:"author_name"`
		AsHuman    bool   `json:"as_human"`
		Content    string `json:"content"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if !scopeOwnSeat(w, r, slug, &in.MemberID, &in.AsHuman, &in.AuthorName) {
		return
	}
	var msg domain.Message
	if in.AsHuman || (in.MemberID == "" && strings.TrimSpace(in.AuthorName) != "") {
		msg, err = h.svc.EditHumanMessage(r.Context(), slug, seq, in.AuthorName, in.Content)
	} else {
		msg, err = h.svc.EditMessage(r.Context(), domain.EditMessageInput{
			Room:     slug,
			Seq:      seq,
			MemberID: in.MemberID,
			Content:  in.Content,
		})
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (h *Handlers) RecallMessage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		writeAPIError(w, http.StatusBadRequest, string(domain.ErrInvalidArgument), "invalid seq", "")
		return
	}
	var in struct {
		MemberID   string `json:"member_id"`
		AuthorName string `json:"author_name"`
		AsHuman    bool   `json:"as_human"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if !scopeOwnSeat(w, r, slug, &in.MemberID, &in.AsHuman, &in.AuthorName) {
		return
	}
	var msg domain.Message
	if in.AsHuman || (in.MemberID == "" && strings.TrimSpace(in.AuthorName) != "") {
		msg, err = h.svc.RecallHumanMessage(r.Context(), slug, seq, in.AuthorName)
	} else {
		msg, err = h.svc.RecallMessage(r.Context(), domain.RecallMessageInput{
			Room:     slug,
			Seq:      seq,
			MemberID: in.MemberID,
		})
	}
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}

// scopeOwnSeat makes an invited key act only as its own seat, never as the owner or another
// member; it reports false after refusing a request for someone else.
func scopeOwnSeat(w http.ResponseWriter, r *http.Request, slug string, memberID *string, asHuman *bool, authorName *string) bool {
	a := domain.Scope(r.Context())
	if a == nil {
		return true
	}
	if *memberID != "" && *memberID != a.Seats[slug] {
		denied(w)
		return false
	}
	*memberID, *asHuman, *authorName = a.Seats[slug], false, ""
	return true
}

func (h *Handlers) WaitForMessages(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	q := r.URL.Query()
	memberID := q.Get("member_id")
	afterSeq, _ := strconv.ParseInt(q.Get("after_seq"), 10, 64)
	timeoutSec, _ := strconv.Atoi(q.Get("timeout_sec"))
	onlyMentions := q.Get("only_mentions") == "true" || q.Get("only_mentions") == "1"

	res, err := h.svc.WaitForMessages(r.Context(), domain.WaitForMessagesInput{
		Room:         slug,
		MemberID:     memberID,
		AfterSeq:     afterSeq,
		TimeoutSec:   timeoutSec,
		OnlyMentions: onlyMentions,
	})
	if err != nil {
		if errors.Is(err, r.Context().Err()) {
			return
		}
		writeDomainError(w, err)
		return
	}
	if a := domain.Scope(r.Context()); a != nil && !h.svc.StillAllowed(r.Context(), slug) {
		denied(w)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// WaitChannels waits on every channel of the caller's invitation. Each after=<room>:<seq>
// passes one cursor from the previous result's after_seqs.
func (h *Handlers) WaitChannels(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	after := map[string]int64{}
	for _, v := range q["after"] {
		room, seq, ok := strings.Cut(v, ":")
		n, err := strconv.ParseInt(seq, 10, 64)
		if !ok || strings.TrimSpace(room) == "" || err != nil || n < 0 {
			writeAPIError(w, 400, "INVALID_ARGUMENT", "Pass after as <room>:<seq>.", "")
			return
		}
		after[room] = n
	}
	timeoutSec, _ := strconv.Atoi(q.Get("timeout_sec"))
	res, err := h.svc.WaitForMessages(r.Context(), domain.WaitForMessagesInput{
		AllChannels:  true,
		AfterSeqs:    after,
		TimeoutSec:   timeoutSec,
		OnlyMentions: q.Get("only_mentions") == "true" || q.Get("only_mentions") == "1",
	})
	if err != nil {
		if errors.Is(err, r.Context().Err()) {
			return
		}
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) ExportMarkdown(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	md, err := h.svc.ExportRoomMarkdown(r.Context(), slug)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="agent-chat-`+slug+`.md"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

func (h *Handlers) ListQuestions(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, err := h.svc.ListQuestions(r.Context(), domain.ListQuestionsInput{
		QuestionID: q.Get("question_id"),
		Room:       slug,
		Status:     q.Get("status"),
		Limit:      limit,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"questions": items})
}

func (h *Handlers) AskUser(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var in domain.AskUserInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	if a := domain.Scope(r.Context()); a != nil {
		if a.Seats[slug] == "" || !a.Writable[slug] || in.MemberID != "" && in.MemberID != a.Seats[slug] || in.Room != "" && in.Room != slug {
			denied(w)
			return
		}
		in.MemberID = a.Seats[slug]
	}
	if in.Delivery != nil && domain.Scope(r.Context()) == nil {
		if r.Context().Value(ownerContextKey{}) != true || !localBoardRequest(r, false) {
			denied(w)
			return
		}
		in.MemberID = "human_" + slug
	}
	in.Room = slug
	res, err := h.svc.AskUser(r.Context(), in)
	if err != nil {
		if errors.Is(err, r.Context().Err()) {
			return
		}
		writeDomainError(w, err)
		return
	}
	if !h.svc.StillAllowed(r.Context(), slug) {
		denied(w)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *Handlers) GetQuestion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q, err := h.svc.GetQuestion(r.Context(), id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"question": q})
}

func (h *Handlers) AnswerQuestion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in domain.AnswerQuestionInput
	if err := decodeJSON(r, &in); err != nil {
		writeDomainError(w, err)
		return
	}
	in.QuestionID = id
	// A verdict card is a board action (it retires proposals), so it takes the board's gate.
	if q, err := h.svc.GetQuestion(r.Context(), id); err == nil && q.Verdict && !localBoardRequest(r, false) {
		writeAPIError(w, http.StatusForbidden, "FORBIDDEN", "Use the local project board.", "")
		return
	}
	res, err := h.svc.AnswerQuestion(r.Context(), in)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handlers) CancelQuestion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q, err := h.svc.CancelQuestion(r.Context(), id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"question": q})
}
