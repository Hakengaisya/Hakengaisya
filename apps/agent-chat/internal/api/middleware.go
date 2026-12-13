package api

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type SecurityConfig struct {
	resolve          func(context.Context, string) (*domain.Access, error)
	Token            string
	AllowNonLoopback bool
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
	if h := r.Header.Get("X-AgentChat-Token"); h != "" {
		return h
	}
	if h := r.Header.Get("X-AgentRoom-Token"); h != "" {
		return h
	}
	return ""
}

// SecurityMiddleware enforces DNS-rebinding Host checks, browser Origin checks,
// CORS for local loopback origins, and optional Bearer token authentication.
func SecurityMiddleware(cfg SecurityConfig, next http.Handler) http.Handler {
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
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, X-AgentChat-Token, X-AgentRoom-Token")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
			}
		} else if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, X-AgentChat-Token, X-AgentRoom-Token")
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
			if subtle.ConstantTimeCompare([]byte(got), []byte(cfg.Token)) != 1 {
				var a *domain.Access
				if cfg.resolve != nil && strings.HasPrefix(got, "hkw_") {
					a, _ = cfg.resolve(r.Context(), domain.KeyHash(got))
				}
				if a == nil {
					w.Header().Set("WWW-Authenticate", `Bearer realm="Hakengaisya"`)
					writeAPIError(w, http.StatusUnauthorized, "UNAUTHORIZED", "A valid access key is required.", "")
					return
				}
				if !granted(r, a) {
					denied(w)
					return
				}
				r = r.WithContext(domain.WithAccess(r.Context(), a))
			}
		}

		next.ServeHTTP(w, r)
	})
}
