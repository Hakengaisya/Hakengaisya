package api

import (
	"net/http"

	"github.com/agent-chat/agent-chat"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/webui"
)

func NewRouter(svc *hub.Service, mcp *mcpserver.Server, meta ServerMeta, sec SecurityConfig) http.Handler {
	meta.TokenRequired = sec.Token != ""
	h := NewHandlers(svc, meta)
	sec.resolve = svc.ResolveAccess
	mux := http.NewServeMux()

	for route, text := range map[string]string{"GET /license.txt": agentchat.License, "GET /notice.txt": agentchat.Notice} {
		mux.HandleFunc(route, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write([]byte(text))
		})
	}

	// Health & Meta
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /api/v1/meta", h.Meta)

	mux.HandleFunc("GET /api/v1/directory", h.Directory)
	mux.HandleFunc("POST /api/v1/servers", h.SaveServer)
	mux.HandleFunc("PATCH /api/v1/servers/{id}", h.SaveServer)
	mux.HandleFunc("POST /api/v1/access", h.SaveAccess)
	mux.HandleFunc("PATCH /api/v1/access/{id}", h.SaveAccess)
	mux.HandleFunc("DELETE /api/v1/access/{id}", h.SaveAccess)
	// Rooms
	mux.HandleFunc("GET /api/v1/rooms", h.ListRooms)
	mux.HandleFunc("POST /api/v1/rooms", h.CreateRoom)
	mux.HandleFunc("GET /api/v1/rooms/{slug}", h.GetRoom)
	mux.HandleFunc("PATCH /api/v1/rooms/{slug}", h.UpdateRoom)
	mux.HandleFunc("DELETE /api/v1/rooms/{slug}", h.DeleteRoom)

	mux.HandleFunc("GET /api/v1/rooms/{slug}/company", h.CompanyBoard)
	mux.HandleFunc("POST /api/v1/rooms/{slug}/company", h.CompanyAction)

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
	mux.HandleFunc("GET /api/v1/rooms/{slug}/export.md", h.ExportMarkdown)

	// WebSocket
	mux.HandleFunc("GET /ws", h.WebSocket)

	// MCP Streamable HTTP + Legacy SSE
	mux.HandleFunc("/mcp", mcp.ServeStreamableHTTP)
	mux.HandleFunc("/mcp/sse", mcp.ServeLegacySSE)
	mux.HandleFunc("/mcp/messages", mcp.ServeLegacyMessages)

	// Embedded Web UI SPA
	mux.Handle("/", webui.Handler())

	return SecurityMiddleware(sec, mux)
}
