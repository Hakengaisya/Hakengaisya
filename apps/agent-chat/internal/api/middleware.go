package api

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/agent-chat/agent-chat/internal/profile"
)

type ownerContextKey struct{}

// AuthDecision represents the outcome of evaluating a non-owner request against AccessPolicy.
type AuthDecision int

const (
	AuthUnauthorized AuthDecision = iota
	AuthForbidden
	AuthAllowed
)

// AccessResult carries the authorization decision and optional enriched request or error message.
type AccessResult struct {
	Decision AuthDecision
	Request  *http.Request // Optional replacement request carrying auth scope context when Decision == AuthAllowed.
	Message  string        // Optional error message for 401/403 responses.
}

// AccessPolicy authorizes non-owner credentials on protected HTTP, WebSocket, and MCP routes.
type AccessPolicy interface {
	Authorize(r *http.Request, token string) AccessResult
}

// AccessPolicyFunc adapts an authorization function to AccessPolicy.
type AccessPolicyFunc func(r *http.Request, token string) AccessResult

func (f AccessPolicyFunc) Authorize(r *http.Request, token string) AccessResult {
	return f(r, token)
}

type SecurityConfig struct {
	Token            string
	AllowNonLoopback bool
	AccessPolicy     AccessPolicy
	desktop          *desktopLogins
}

func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	h := host
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		h = parsedHost
	}
	h = strings.Trim(strings.ToLower(h), "[]")
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func requiresAuthPath(path string) bool {
	return strings.HasPrefix(path, "/api/") ||
		strings.HasPrefix(path, "/mcp") ||
		path == "/ws"
}

func extractToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if q := r.URL.Query().Get("token"); q != "" {
		return q
	}
	for _, hdr := range profile.Current.TokenHeaders() {
		if h := r.Header.Get(hdr); h != "" {
			return h
		}
	}
	return ""
}

func allowHeadersValue() string {
	parts := append([]string{"Authorization", "Content-Type", "Mcp-Session-Id"}, profile.Current.TokenHeaders()...)
	return strings.Join(parts, ", ")
}

// SecurityMiddleware enforces DNS-rebinding Host checks, browser Origin checks,
// CORS for local loopback origins, and optional Bearer token authentication.
func SecurityMiddleware(cfg SecurityConfig, next http.Handler) http.Handler {
	allowHeaders := allowHeadersValue()
	authRealm := fmt.Sprintf("Bearer realm=%q", profile.Current.AppName)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !cfg.AllowNonLoopback {
			if r.Host != "" && !isLoopbackHost(r.Host) {
				http.Error(w, "forbidden host: loopback only", http.StatusForbidden)
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				if !isLoopbackOrigin(origin) {
					http.Error(w, "forbidden origin: loopback only", http.StatusForbidden)
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
			}
		} else if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if cfg.Token != "" && requiresAuthPath(r.URL.Path) {
			got := extractToken(r)
			w.Header().Set("Cache-Control", "private, no-store")
			desktop := (r.URL.Path == "/ws" || strings.HasPrefix(r.URL.Path, "/api/")) && cfg.desktop.valid(got)
			if desktop || subtle.ConstantTimeCompare([]byte(got), []byte(cfg.Token)) == 1 {
				r = r.WithContext(context.WithValue(r.Context(), ownerContextKey{}, true))
			} else {
				if cfg.AccessPolicy != nil {
					res := cfg.AccessPolicy.Authorize(r, got)
					switch res.Decision {
					case AuthAllowed:
						if res.Request != nil {
							r = res.Request
						}
					case AuthForbidden:
						msg := strings.TrimSpace(res.Message)
						if msg == "" {
							msg = "You do not have access to this action."
						}
						writeAPIError(w, http.StatusForbidden, "FORBIDDEN", msg, "")
						return
					default:
						msg := strings.TrimSpace(res.Message)
						if msg == "" {
							msg = "valid bearer token required"
						}
						w.Header().Set("WWW-Authenticate", authRealm)
						writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", msg, "")
						return
					}
				} else {
					w.Header().Set("WWW-Authenticate", authRealm)
					writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "valid bearer token required", "")
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}
