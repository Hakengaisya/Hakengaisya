package api

import (
	"net/http"

	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/webui"
)

// RouterOption registers additional HTTP handlers before the Web UI fallback route.
type RouterOption func(mux *http.ServeMux)

// WithRoutes invokes fn to mount custom routes on the Hub HTTP mux.
func WithRoutes(fn func(mux *http.ServeMux)) RouterOption {
	return func(mux *http.ServeMux) {
		if fn != nil {
			fn(mux)
		}
	}
}

func NewRouter(svc *hub.Service, mcp *mcpserver.Server, meta ServerMeta, sec SecurityConfig, opts ...RouterOption) http.Handler {
	meta.TokenRequired = sec.Token != ""
	meta.AllowNonLoopback, meta.AllowedOrigins = sec.AllowNonLoopback, sec.AllowedOrigins
	h := NewHandlers(svc, meta)
	if sec.AccessPolicy == nil {
		sec.AccessPolicy = memberKeyPolicy(svc.ResolveAccess)
	}
	mux := http.NewServeMux()
	if sec.Token != "" && !sec.AllowNonLoopback {
		sec.desktop = &desktopLogins{key: sec.Token}
		mux.HandleFunc("POST /desktop-session", sec.desktop.handler())
	}

	// Health, Meta & Embedded Legal Notices
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /api/v1/meta", h.Meta)
	mux.HandleFunc("GET /license.txt", h.LicenseText)
	mux.HandleFunc("GET /notice.txt", h.NoticeText)

	mux.HandleFunc("GET /api/v1/rooms/{slug}/task-usage-sources", ownerOnly(h.TaskUsageSources))
	mux.HandleFunc("PATCH /api/v1/rooms/{slug}/task-usage-sources", ownerOnly(h.TaskUsageSources))
	mux.HandleFunc("GET /api/v1/cli-clients", ownerOnly(h.LocalCLI))
	mux.HandleFunc("POST /api/v1/rooms/{slug}/cli-clients", ownerOnly(h.LocalCLI))
	mux.HandleFunc("GET /api/v1/directory", h.Directory)
	mux.HandleFunc("GET /api/v1/model-directory", ownerOnly(h.ModelDirectory))
	mux.HandleFunc("POST /api/v1/servers", h.SaveServer)
	mux.HandleFunc("PATCH /api/v1/servers/{id}", h.SaveServer)
	mux.HandleFunc("POST /api/v1/groups", h.SaveGroup)
	mux.HandleFunc("PATCH /api/v1/groups/{id}", h.SaveGroup)
	mux.HandleFunc("DELETE /api/v1/groups/{id}", h.SaveGroup)
	mux.HandleFunc("GET /api/v1/dismissal", ownerOnly(h.Dismissal))
	mux.HandleFunc("POST /api/v1/dismissal", ownerOnly(h.Dismissal))
	mux.HandleFunc("POST /api/v1/access", h.SaveAccess)
	mux.HandleFunc("PATCH /api/v1/access/{id}", h.SaveAccess)
	mux.HandleFunc("DELETE /api/v1/access/{id}", h.SaveAccess)
	// Rooms
	mux.HandleFunc("GET /api/v1/rooms", h.ListRooms)
	mux.HandleFunc("POST /api/v1/rooms", h.CreateRoom)
	mux.HandleFunc("POST /api/v1/channels", h.EnsureChannel)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/roadmap", h.Roadmap)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/roadmap", h.Roadmap)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/roadmap/{item}/tasks", h.RoadmapToTask)
	mux.HandleFunc("GET /api/v1/tasks", h.Tasks)
	mux.HandleFunc("GET /api/v1/work-history", h.WorkHistory)
	mux.HandleFunc("GET /api/v1/work-topology", h.WorkTopology)
	mux.HandleFunc("POST /api/v1/project-views", ownerOnly(h.SaveProjectView))
	mux.HandleFunc("PATCH /api/v1/project-views/{id}", ownerOnly(h.SaveProjectView))
	mux.HandleFunc("GET /api/v1/rooms/{slug}/upcoming-work", h.UpcomingWork)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/upcoming-work/owner", ownerOnly(h.OwnerUpcoming))
	mux.HandleFunc("POST /api/v1/rooms/{slug}/upcoming-work/owner", ownerOnly(h.OwnerUpcoming))
	mux.HandleFunc("POST /api/v1/rooms/{slug}/upcoming-work/todo", ownerOnly(h.CurrentOwnerTodo))
	mux.HandleFunc("POST /api/v1/rooms/{slug}/upcoming-work/compare", ownerOnly(h.CompareOwnerPlan))
	mux.HandleFunc("POST /api/v1/rooms/{slug}/upcoming-work/reassign", ownerOnly(h.ReassignOwnerPlan))
	mux.HandleFunc("POST /api/v1/rooms/{slug}/work-notes", h.WriteWorkNote)
	mux.HandleFunc("GET /api/v1/usage", h.Usage)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/session-usage-sources", ownerOnly(h.SessionUsageSources))
	mux.HandleFunc("PATCH /api/v1/rooms/{slug}/session-usage-sources", ownerOnly(h.SessionUsageSources))
	mux.HandleFunc("GET /api/v1/rooms/{slug}", h.GetRoom)
	mux.HandleFunc("PATCH /api/v1/rooms/{slug}", h.UpdateRoom)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/work-feeds", ownerOnly(h.SetOwnFeeds))
	mux.HandleFunc("GET /api/v1/rooms/{slug}/deletion", ownerOnly(h.PreviewDeletion))
	mux.HandleFunc("DELETE /api/v1/rooms/{slug}", ownerOnly(h.DeleteRoom))

	mux.HandleFunc("GET /api/v1/rooms/{slug}/company", h.CompanyBoard)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/company", h.CompanyAction)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/delivery/{id}", h.Delivery)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/delivery/{id}", h.Delivery)

	// Members
	mux.HandleFunc("POST /api/v1/join", h.JoinRoom)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/members", h.ListMembers)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/members", h.JoinRoom)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/human", h.SetHumanProfile)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/invite", h.InviteAgent)
	mux.HandleFunc("PATCH /api/v1/rooms/{slug}/members/{member_id}", h.UpdateMember)
	mux.HandleFunc("DELETE /api/v1/rooms/{slug}/members/{member_id}", h.RemoveMember)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/members/{member_id}/status", h.SetMemberStatus)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/members/{member_id}/heartbeat", h.HeartbeatMember)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/members/{member_id}/wake", h.WakeMember)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/members/{member_id}/leave", h.LeaveMember)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/members/{member_id}/read", h.MarkMemberRead)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/typing", h.SetTyping)

	// Messages, Attachments, Search, Wait & Export
	mux.HandleFunc("GET /api/v1/messages/search", h.SearchMessages)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/search", h.SearchMessages)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/messages", h.ReadMessages)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/messages", h.PostMessage)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/comments", h.PostMessage)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/announcement-history", ownerOnly(h.ChangeAnnouncementHistory))
	mux.HandleFunc("PATCH /api/v1/rooms/{slug}/messages/{seq}", h.EditMessage)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/messages/{seq}/recall", h.RecallMessage)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/attachments", h.UploadAttachments)
	mux.HandleFunc("POST /api/v1/attachments/gc", h.GCAttachments)
	mux.HandleFunc("GET /api/v1/attachments/{id}", h.ServeAttachment)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/messages/{seq}/decision", h.ToggleDecision)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/questions", h.ListQuestions)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/questions", h.AskUser)
	mux.HandleFunc("GET /api/v1/questions/{id}", h.GetQuestion)
	mux.HandleFunc("POST /api/v1/questions/{id}/answer", h.AnswerQuestion)
	mux.HandleFunc("POST /api/v1/questions/{id}/cancel", h.CancelQuestion)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/wait", h.WaitForMessages)
	mux.HandleFunc("GET /api/v1/wait", h.WaitChannels)
	mux.HandleFunc("GET /api/v1/rooms/{slug}/export.md", h.ExportMarkdown)

	// WebSocket
	mux.HandleFunc("GET /ws", h.WebSocket)

	// MCP Streamable HTTP + Legacy SSE
	mux.HandleFunc("/mcp", mcp.ServeStreamableHTTP)
	mux.HandleFunc("/mcp/sse", mcp.ServeLegacySSE)
	mux.HandleFunc("/mcp/messages", mcp.ServeLegacyMessages)

	for _, opt := range opts {
		if opt != nil {
			opt(mux)
		}
	}

	// Embedded Web UI SPA
	mux.Handle("/", webui.Handler())

	return SecurityMiddleware(sec, GzipMiddleware(mux))
}
