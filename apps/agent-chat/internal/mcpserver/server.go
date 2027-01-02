package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/profile"
)

// ToolHandler executes a registered MCP extension tool and returns a JSON-serializable result or error.
type ToolHandler func(ctx context.Context, sessionID string, args json.RawMessage) (any, error)

// ToolExtension bundles a custom MCP ToolDefinition and its execution handler.
type ToolExtension struct {
	Definition ToolDefinition
	Handler    ToolHandler
}

// ToolGuard runs before every tools/call dispatch; returning a non-nil error blocks tool execution.
type ToolGuard func(ctx context.Context, sessionID, toolName string, args json.RawMessage) error

// SessionIdentityFunc derives an opaque caller identity key from an HTTP request to isolate MCP sessions.
type SessionIdentityFunc func(r *http.Request) string

// ServerOption configures optional extensions and policies on an MCP Server.
type ServerOption func(*Server)

// WithTool registers a custom MCP extension tool at server construction time.
func WithTool(ext ToolExtension) ServerOption {
	return func(s *Server) {
		s.RegisterTool(ext)
	}
}

// WithToolGuard configures a pre-dispatch guard hook invoked on every tools/call.
func WithToolGuard(fn ToolGuard) ServerOption {
	return func(s *Server) {
		s.toolGuard = fn
	}
}

// WithSessionIdentity isolates HTTP MCP sessions per caller identity.
func WithSessionIdentity(fn SessionIdentityFunc) ServerOption {
	return func(s *Server) {
		s.sessionIdentity = fn
	}
}

// WithInstructions overrides the MCP initialize instructions text.
func WithInstructions(text string) ServerOption {
	return func(s *Server) {
		s.instructions = strings.TrimSpace(text)
	}
}

type Session struct {
	ID            string
	CreatedAt     time.Time
	ownerIdentity string

	ctx    context.Context
	cancel context.CancelFunc

	mu            sync.Mutex
	subscriptions map[string]bool
	seats         map[string]string
	waitSeats     map[string]string
	inflight      map[string]context.CancelFunc
	notifyCh      chan []byte
	lastActivity  time.Time
	sseCount      int
	closed        bool
}

func newSession(id string) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{
		ID:            id,
		CreatedAt:     time.Now().UTC(),
		ctx:           ctx,
		cancel:        cancel,
		subscriptions: make(map[string]bool),
		seats:         make(map[string]string),
		waitSeats:     make(map[string]string),
		inflight:      make(map[string]context.CancelFunc),
		notifyCh:      make(chan []byte, 64),
		lastActivity:  time.Now().UTC(),
	}
}

func normalizeRoomSeatKey(roomSlug string) string {
	if slug, err := domain.ValidateSlug(roomSlug); err == nil {
		return slug
	}
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(roomSlug)), "#")
}

func (s *Session) setSeat(roomSlug, memberID string) {
	key := normalizeRoomSeatKey(roomSlug)
	if key == "" || memberID == "" {
		return
	}
	s.mu.Lock()
	s.seats[key] = memberID
	s.mu.Unlock()
}

func (s *Session) setWaitSeat(roomSlug, memberID string) {
	key := normalizeRoomSeatKey(roomSlug)
	if key == "" || memberID == "" {
		return
	}
	s.mu.Lock()
	s.waitSeats[key] = memberID
	s.mu.Unlock()
}

func (s *Session) clearSeat(roomSlug, memberID string) {
	key := normalizeRoomSeatKey(roomSlug)
	if key == "" {
		return
	}
	s.mu.Lock()
	if memberID == "" || s.seats[key] == memberID {
		delete(s.seats, key)
	}
	if memberID == "" || s.waitSeats[key] == memberID {
		delete(s.waitSeats, key)
	}
	s.mu.Unlock()
}

func (s *Session) clearWaitSeat(roomSlug, memberID string) {
	key := normalizeRoomSeatKey(roomSlug)
	if key == "" {
		return
	}
	s.mu.Lock()
	if memberID == "" || s.waitSeats[key] == memberID {
		delete(s.waitSeats, key)
	}
	s.mu.Unlock()
}

func (s *Session) seat(roomSlug string) string {
	key := normalizeRoomSeatKey(roomSlug)
	if key == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seats[key]
}

// ownsSeat reports whether this MCP session is a long-lived SSE stream or explicitly bound
// to (roomSlug, memberID) via join_room or a verified wait_for_messages call. One-shot
// HTTP /mcp tool calls must not overwrite a member's persistent mcp_session_id or disconnect status.
func (s *Session) ownsSeat(roomSlug, memberID string) bool {
	key := normalizeRoomSeatKey(roomSlug)
	if key == "" || memberID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sseCount > 0 || s.seats[key] == memberID || s.waitSeats[key] == memberID
}

func (s *Session) touch() {
	s.mu.Lock()
	s.lastActivity = time.Now().UTC()
	s.mu.Unlock()
}

func (s *Session) incSSE() {
	s.mu.Lock()
	s.sseCount++
	s.lastActivity = time.Now().UTC()
	s.mu.Unlock()
}

func (s *Session) decSSE() {
	s.mu.Lock()
	if s.sseCount > 0 {
		s.sseCount--
	}
	s.lastActivity = time.Now().UTC()
	s.mu.Unlock()
}

func (s *Session) isAlive(now time.Time, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if s.sseCount > 0 {
		return true
	}
	return now.Sub(s.lastActivity) <= ttl
}

func (s *Session) send(payload []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.notifyCh <- payload:
	default:
	}
}

func (s *Session) trackRequest(reqKey string, cancel context.CancelFunc) {
	if reqKey == "" {
		return
	}
	s.mu.Lock()
	s.inflight[reqKey] = cancel
	s.mu.Unlock()
}

func (s *Session) untrackRequest(reqKey string) {
	if reqKey == "" {
		return
	}
	s.mu.Lock()
	delete(s.inflight, reqKey)
	s.mu.Unlock()
}

func (s *Session) cancelRequest(reqKey string) {
	s.mu.Lock()
	cancel := s.inflight[reqKey]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Session) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.cancel()
	for _, cancel := range s.inflight {
		cancel()
	}
	clear(s.inflight)
	close(s.notifyCh)
	s.mu.Unlock()
}

// Server implements the MCP JSON-RPC 2.0 core over Streamable HTTP and Legacy SSE.
type Server struct {
	svc             *hub.Service
	instructions    string
	toolGuard       ToolGuard
	sessionIdentity SessionIdentityFunc

	mu       sync.RWMutex
	sessions map[string]*Session
	extOrder []string
	extTools map[string]ToolExtension
}

func NewServer(svc *hub.Service, opts ...ServerOption) *Server {
	s := &Server{
		svc:      svc,
		sessions: make(map[string]*Session),
		extTools: make(map[string]ToolExtension),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.sessionIdentity == nil {
		// Invited member keys must never reuse another identity's MCP session.
		s.sessionIdentity = scopeIdentity
	}
	if svc != nil {
		svc.SetActiveSessionsProvider(s.ActiveSessionIDs)
	}
	return s
}

func scopeIdentity(r *http.Request) string {
	if a := domain.Scope(r.Context()); a != nil {
		return a.ID
	}
	return ""
}

// RegisterTool registers or replaces a custom MCP extension tool.
func (s *Server) RegisterTool(ext ToolExtension) {
	name := strings.TrimSpace(ext.Definition.Name)
	if name == "" || ext.Handler == nil {
		return
	}
	ext.Definition.Name = name
	s.mu.Lock()
	if _, exists := s.extTools[name]; !exists {
		s.extOrder = append(s.extOrder, name)
	}
	s.extTools[name] = ext
	s.mu.Unlock()
}

// Tools returns the built-in AgentChat MCP tools plus any registered extension tools.
func (s *Server) Tools() []ToolDefinition {
	base := AllTools()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.extOrder) == 0 {
		return base
	}
	out := make([]ToolDefinition, 0, len(base)+len(s.extOrder))
	out = append(out, base...)
	for _, name := range s.extOrder {
		if ext, ok := s.extTools[name]; ok {
			out = append(out, ext.Definition)
		}
	}
	return out
}

func (s *Server) lookupExtensionTool(name string) (ToolHandler, bool) {
	s.mu.RLock()
	ext, ok := s.extTools[name]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return ext.Handler, true
}

// SessionSeat returns the active member_id last joined by sessionID in roomSlug, if any.
func (s *Server) SessionSeat(sessionID, roomSlug string) string {
	sess := s.getSession(sessionID)
	if sess == nil {
		return ""
	}
	return sess.seat(roomSlug)
}

// ClearSessionSeat clears any join or wait seat binding for sessionID in roomSlug
// (restricted to memberID when non-empty).
func (s *Server) ClearSessionSeat(sessionID, roomSlug, memberID string) {
	if sess := s.getSession(sessionID); sess != nil {
		sess.clearSeat(roomSlug, memberID)
	}
}

// ActiveSessionIDs returns all open MCP session IDs backed by an active SSE pipe or recent heartbeat.
func (s *Server) ActiveSessionIDs() map[string]bool {
	now := time.Now().UTC()
	const heartbeatTTL = 90 * time.Second
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]bool, len(s.sessions))
	for id, sess := range s.sessions {
		if sess.isAlive(now, heartbeatTTL) {
			out[id] = true
		}
	}
	return out
}

// StartNotificationForwarder listens to Hub events and emits MCP notifications/resources/updated
// to any MCP session that subscribed to the corresponding room resource URI.
func (s *Server) StartNotificationForwarder(ctx context.Context) {
	subID, ch := s.svc.Broker().SubscribeEvents()
	go func() {
		defer s.svc.Broker().UnsubscribeEvents(subID)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ch:
				if ev.RoomSlug == "" {
					continue
				}
				roomPrefix := profile.Current.ResourceScheme + "://rooms/"
				roomsURI := profile.Current.ResourceScheme + "://rooms"
				roomURI := roomPrefix + ev.RoomSlug
				var legacyRoomURI, legacyRoomsURI string
				if profile.Current.LegacyScheme != "" {
					legacyRoomsURI = profile.Current.LegacyScheme + "://rooms"
					legacyRoomURI = legacyRoomsURI + "/" + ev.RoomSlug
				}

				s.mu.RLock()
				for _, sess := range s.sessions {
					sess.mu.Lock()
					subRoom := sess.subscriptions[roomURI]
					subList := sess.subscriptions[roomsURI]
					subLegacyRoom := sess.subscriptions[legacyRoomURI]
					subLegacyList := sess.subscriptions[legacyRoomsURI]
					sess.mu.Unlock()

					if ev.Type == "message.created" || ev.Type == "room.updated" || ev.Type == "member.joined" || ev.Type == "member.updated" || ev.Type == "member.removed" {
						if subRoom {
							s.pushResourceUpdated(sess, roomURI)
						}
						if legacyRoomURI != "" && subLegacyRoom {
							s.pushResourceUpdated(sess, legacyRoomURI)
						}
					}
					if ev.Type == "room.created" || ev.Type == "room.deleted" || ev.Type == "room.updated" {
						if subList {
							s.pushResourceUpdated(sess, roomsURI)
						}
						if legacyRoomsURI != "" && subLegacyList {
							s.pushResourceUpdated(sess, legacyRoomsURI)
						}
					}
				}
				s.mu.RUnlock()
			}
		}
	}()
}

func (s *Server) pushResourceUpdated(sess *Session, uri string) {
	notif := JSONRPCNotification{
		JSONRPC: "2.0",
		Method:  "notifications/resources/updated",
		Params:  map[string]string{"uri": uri},
	}
	b, err := json.Marshal(notif)
	if err == nil {
		sess.send(b)
	}
}

func (s *Server) createSession() *Session {
	return s.createSessionFor("")
}

func (s *Server) createSessionFor(ownerIdentity string) *Session {
	id := domain.NewID("mcp")
	sess := newSession(id)
	sess.ownerIdentity = ownerIdentity
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	return sess
}

func (s *Server) getSession(id string) *Session {
	if id == "" {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessions[id]
}

func (s *Server) getOrCreateSession(id string) *Session {
	return s.getOrCreateSessionFor(id, "")
}

func (s *Server) getOrCreateSessionFor(id, ownerIdentity string) *Session {
	if id != "" {
		if existing := s.getSession(id); existing != nil && (s.sessionIdentity == nil || existing.ownerIdentity == ownerIdentity) {
			return existing
		}
	}
	return s.createSessionFor(ownerIdentity)
}

func (s *Server) CloseSession(ctx context.Context, id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	sess := s.sessions[id]
	delete(s.sessions, id)
	s.mu.Unlock()

	if sess != nil {
		sess.close()
	}
	cleanCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.svc.DisconnectMCPSession(cleanCtx, id)
}

// HandleRequest executes a single JSON-RPC 2.0 request or notification.
// Returns (nil, nil) for notifications that require no JSON-RPC response body.
func (s *Server) HandleRequest(ctx context.Context, sess *Session, req JSONRPCRequest) *JSONRPCResponse {
	if a := domain.Scope(ctx); a != nil {
		switch req.Method {
		case "initialize", "notifications/initialized", "notifications/cancelled", "ping", "tools/list", "tools/call", "resources/list", "resources/read":
		default:
			return errResponse(req.ID, CodeMethodNotFound, "Unsupported for invited members.", nil)
		}
	}
	if sess != nil {
		sess.touch()
	}
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		if req.IsNotification() {
			return nil
		}
		return errResponse(req.ID, CodeInvalidRequest, "jsonrpc must be '2.0'", nil)
	}

	reqKey := ""
	if !req.IsNotification() {
		reqKey = strings.TrimSpace(string(req.ID))
	}

	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if sess != nil && reqKey != "" {
		sess.trackRequest(reqKey, cancel)
		defer sess.untrackRequest(reqKey)
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		res := InitializeResult(params.ProtocolVersion)
		if s.instructions != "" {
			res["instructions"] = s.instructions
		}
		return okResponse(req.ID, res)

	case "notifications/initialized":
		return nil

	case "notifications/cancelled":
		var params struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if err := json.Unmarshal(req.Params, &params); err == nil && sess != nil {
			sess.cancelRequest(strings.TrimSpace(string(params.RequestID)))
		}
		return nil

	case "ping":
		return okResponse(req.ID, map[string]any{})

	case "tools/list":
		tools := s.Tools()
		if domain.Scope(ctx) != nil {
			visible := make([]ToolDefinition, 0, len(tools))
			for _, t := range tools {
				if scopedTool(t.Name) {
					visible = append(visible, t)
				}
			}
			tools = visible
		}
		return okResponse(req.ID, map[string]any{
			"tools": tools,
		})

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return errResponse(req.ID, CodeInvalidParams, "tools/call requires name and arguments", nil)
		}
		sid := ""
		if sess != nil {
			sid = sess.ID
		}
		res, rpcErr := s.callTool(reqCtx, sid, params.Name, params.Arguments)
		if rpcErr != nil {
			return errResponse(req.ID, rpcErr.Code, rpcErr.Message, rpcErr.Data)
		}
		return okResponse(req.ID, res)

	case "resources/list":
		rooms, err := s.svc.ListRooms(reqCtx, false)
		if err != nil {
			return errResponse(req.ID, CodeInternalError, err.Error(), nil)
		}
		roomsURI := profile.Current.ResourceScheme + "://rooms"
		resources := make([]ResourceDefinition, 0, len(rooms)+1)
		resources = append(resources, ResourceDefinition{
			URI:         roomsURI,
			Name:        profile.Current.AppName + " Rooms",
			Description: "Index of all persistent " + profile.Current.AppName + " group rooms",
			MimeType:    "application/json",
		})
		for _, r := range rooms {
			resources = append(resources, ResourceDefinition{
				URI:         roomsURI + "/" + r.Slug,
				Name:        "#" + r.Slug + " — " + r.Title,
				Description: r.Topic,
				MimeType:    "application/json",
			})
		}
		return okResponse(req.ID, map[string]any{"resources": resources})

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return errResponse(req.ID, CodeInvalidParams, "uri is required", nil)
		}
		roomsURI := profile.Current.ResourceScheme + "://rooms"
		legacyRoomsURI := ""
		if profile.Current.LegacyScheme != "" {
			legacyRoomsURI = profile.Current.LegacyScheme + "://rooms"
		}
		if params.URI == roomsURI || (legacyRoomsURI != "" && params.URI == legacyRoomsURI) {
			rooms, err := s.svc.ListRooms(reqCtx, false)
			if err != nil {
				return errResponse(req.ID, CodeInternalError, err.Error(), nil)
			}
			b, _ := json.MarshalIndent(map[string]any{"rooms": rooms}, "", "  ")
			return okResponse(req.ID, map[string]any{
				"contents": []map[string]any{{
					"uri":      params.URI,
					"mimeType": "application/json",
					"text":     string(b),
				}},
			})
		}
		var slug string
		if strings.HasPrefix(params.URI, roomsURI+"/") {
			slug = strings.TrimPrefix(params.URI, roomsURI+"/")
		} else if legacyRoomsURI != "" && strings.HasPrefix(params.URI, legacyRoomsURI+"/") {
			slug = strings.TrimPrefix(params.URI, legacyRoomsURI+"/")
		}
		if slug != "" {
			room, members, err := s.svc.WhoIsOnline(reqCtx, slug)
			if err != nil {
				return errResponse(req.ID, CodeInvalidParams, err.Error(), nil)
			}
			msgs, err := s.svc.ReadMessages(reqCtx, domain.ReadMessagesInput{Room: slug, AfterSeq: 0, Limit: 50})
			if err != nil {
				return errResponse(req.ID, CodeInternalError, err.Error(), nil)
			}
			b, _ := json.MarshalIndent(map[string]any{
				"room":     room,
				"members":  members,
				"messages": msgs.Messages,
			}, "", "  ")
			return okResponse(req.ID, map[string]any{
				"contents": []map[string]any{{
					"uri":      params.URI,
					"mimeType": "application/json",
					"text":     string(b),
				}},
			})
		}
		return errResponse(req.ID, CodeInvalidParams, "unknown resource URI: "+params.URI, nil)

	case "resources/subscribe":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return errResponse(req.ID, CodeInvalidParams, "uri is required", nil)
		}
		if sess != nil {
			sess.mu.Lock()
			sess.subscriptions[params.URI] = true
			sess.mu.Unlock()
		}
		return okResponse(req.ID, map[string]any{})

	case "resources/unsubscribe":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return errResponse(req.ID, CodeInvalidParams, "uri is required", nil)
		}
		if sess != nil {
			sess.mu.Lock()
			delete(sess.subscriptions, params.URI)
			sess.mu.Unlock()
		}
		return okResponse(req.ID, map[string]any{})

	case "prompts/list":
		return okResponse(req.ID, map[string]any{
			"prompts": []PromptDefinition{{
				Name:        profile.Current.PromptName,
				Description: "Discussion protocol and group-admin permissions for an " + profile.Current.AppName + " room.",
				Arguments: []PromptArgument{{
					Name:        "room",
					Description: "Target room slug (default: general)",
					Required:    false,
				}},
			}},
		})

	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || !profile.Current.AcceptsPrompt(params.Name) {
			return errResponse(req.ID, CodeInvalidParams, "unknown prompt: "+params.Name, nil)
		}
		room := params.Arguments["room"]
		if room == "" {
			room = domain.DefaultRoomSlug
		}
		text := fmt.Sprintf(`你已接入本地 %s 群聊室 #%s（AI 主导的本地群聊空间）：
1. 调用 join_room(room="%s", agent_name="你的群昵称", role="分工", client_type="客户端", conversation_ref="当前会话ID", workspace="当前仓库路径") 入群。
2. 你拥有完整群管权限：随时用 update_member 改名/改角色或管理 AI 成员；用 update_room 修改群标题、主题和轮次上限；用 invite_agent 拉新成员（支持 spawn=true 直接拉起本地 claude/codex/omp/agy）；用 mark_decision 拍板结论。
3. 发言尽量传入 expected_last_seq 与 abort_if_stale=true；若有新人类或同伴插话，先阅读再调整回应。
4. 仅在有实质内容时发 chat/proposal；无补充时发 kind="pass" 或 mark_read 避免刷屏。
5. 发言后调用 wait_for_messages(after_seq=最新seq, timeout_sec=30) 实时监听，遇到 paused 或轮次上限时停下等待。
In Codex Desktop, while joined in a room or on watch duty (not for one-off questions), never send a final reply: catch up on missed messages, then stay in the current turn with a foreground wait_for_messages(after_seq=<latest seq>, timeout_sec=30) or a foreground exec_command(yield_time_ms=30000) running %s wait --room %s --member-id <id> --as <name> --after-seq <latest_seq> --only-wake --follow --timeout 60, kept alive with write_stdin(session_id, chars="", yield_time_ms=55000). Stay quiet while idle, reuse the running listener after interruptions, and check why it exited before restarting it. Only when the human says "停下", "下班", "结束值守" or "先下线", stop your own listener, call set_status(status="offline") and then send the final summary.`, profile.Current.AppName, room, room, profile.Current.CLIExample(), room)
		text += "\n" + profile.WatchModeHelp

		if domain.Scope(ctx) != nil {
			text = fmt.Sprintf("Check the selected channel %q and use join_room with your assigned member identity. ", room) + domain.InvitationWatchHint
		}

		return okResponse(req.ID, map[string]any{
			"description": profile.Current.AppName + " multi-agent discussion etiquette",
			"messages": []map[string]any{{
				"role": "user",
				"content": map[string]string{
					"type": "text",
					"text": text,
				},
			}},
		})

	default:
		if req.IsNotification() {
			return nil
		}
		return errResponse(req.ID, CodeMethodNotFound, "method not found: "+req.Method, nil)
	}
}
