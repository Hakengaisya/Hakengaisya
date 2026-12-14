package api

import (
	"net"
	"net/url"
	"strings"
)

func allowedBrowserOrigin(origin string, remote bool, allowed []string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return false
	}
	if isLoopbackHost(u.Hostname()) {
		return true
	}
	if !remote {
		return false
	}
	for _, raw := range allowed {
		p := strings.TrimSuffix(strings.TrimSpace(raw), "/")
		scheme, host, ok := strings.Cut(p, "://")
		if !ok {
			host, scheme = p, ""
		} else if !strings.EqualFold(u.Scheme, scheme) {
			continue
		}
		if host == "" || host == "*" || strings.ContainsAny(host, "/@?#") {
			continue
		}
		if matchOriginHostPort(u, scheme, host) {
			return true
		}
	}
	return false
}

func canonicalOriginPort(scheme, rawPort string) string {
	p := strings.TrimSpace(rawPort)
	if (strings.EqualFold(scheme, "https") && p == "443") ||
		(strings.EqualFold(scheme, "http") && p == "80") {
		return ""
	}
	return p
}

func matchOriginHostPort(u *url.URL, patScheme, pattern string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	patHost := pattern
	patPort := ""
	if h, port, err := net.SplitHostPort(pattern); err == nil {
		patHost = h
		patPort = port
	} else if !strings.HasPrefix(pattern, "[") && strings.Count(pattern, ":") == 1 {
		h, port, _ := strings.Cut(pattern, ":")
		patHost = h
		patPort = port
	}

	if patPort != "*" {
		effectiveScheme := patScheme
		if effectiveScheme == "" {
			effectiveScheme = u.Scheme
		}
		if canonicalOriginPort(u.Scheme, u.Port()) != canonicalOriginPort(effectiveScheme, patPort) {
			return false
		}
	}

	actualHost := strings.Trim(strings.ToLower(u.Hostname()), "[]")
	targetHost := strings.Trim(strings.ToLower(patHost), "[]")
	if targetHost == "" {
		return false
	}
	if actualHost == targetHost {
		return true
	}
	if strings.HasPrefix(targetHost, "*.") {
		suffix := targetHost[1:]
		return strings.HasSuffix(actualHost, suffix) && len(actualHost) > len(suffix)
	}
	return false
}

// The websocket library parses host patterns as globs, including IPv6 brackets.
// Only hand it a literal host after checking the same policy as the REST endpoints.
func websocketOrigins(origin string, remote bool, allowed []string) []string {
	if origin == "" || !allowedBrowserOrigin(origin, remote, allowed) {
		return nil
	}
	u, _ := url.Parse(origin)
	host := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "*", `\*`, "?", `\?`).Replace(u.Host)
	return []string{host}
}
