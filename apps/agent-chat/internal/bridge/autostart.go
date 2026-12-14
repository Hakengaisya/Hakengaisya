package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/profile"
)

type AutoStartConfig struct {
	HubURL string
	Token  string
	DBPath string
}

// CheckHealth returns true if an AgentRoom Hub is healthy and reachable at hubURL.
func CheckHealth(ctx context.Context, hubURL string) bool {
	c := &http.Client{Timeout: 800 * time.Millisecond}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(hubURL, "/")+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Status  string `json:"status"`
		Service string `json:"service"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.Status == "ok" && profile.Current.AcceptsService(payload.Service)
}

// LockHubStartup serializes client auto-start with a desktop installation on the same port.
func LockHubStartup(dataDir, port string) (func(), error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	lf, err := os.OpenFile(filepath.Join(dataDir, fmt.Sprintf("hub-%s.lock", port)), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open auto-start lock: %w", err)
	}
	if err := lockFile(lf); err != nil {
		lf.Close()
		return nil, fmt.Errorf("acquire auto-start lock: %w", err)
	}
	return func() { _ = unlockFile(lf); _ = lf.Close() }, nil
}

// EnsureHubRunning verifies the local Hub is reachable, or safely launches a single detached
// Hub daemon using an OS-level lockfile to prevent multi-process startup races.
func EnsureHubRunning(ctx context.Context, cfg AutoStartConfig) error {
	if CheckHealth(ctx, cfg.HubURL) {
		return nil
	}

	if strings.HasPrefix(cfg.Token, "hkw_") {
		return fmt.Errorf("ask the owner to start the hub")
	}
	u, err := url.Parse(cfg.HubURL)
	if err != nil {
		return fmt.Errorf("invalid hub url %q: %w", cfg.HubURL, err)
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return fmt.Errorf("auto-start is only allowed for loopback hub addresses, got %q", cfg.HubURL)
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	listenAddr := net.JoinHostPort(host, port)

	dataDir := DefaultDataDir()
	if cfg.DBPath != "" && cfg.DBPath != ":memory:" {
		dataDir = filepath.Dir(cfg.DBPath)
	}
	release, err := LockHubStartup(dataDir, port)
	if err != nil {
		return err
	}
	defer release()

	// Double-check after acquiring lock in case another process just started the Hub.
	if CheckHealth(ctx, cfg.HubURL) {
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate executable: %w", err)
	}

	args := []string{"serve", "--addr", listenAddr}
	if cfg.DBPath != "" {
		args = append(args, "--db", cfg.DBPath)
	}

	logPath := filepath.Join(dataDir, "hub.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		logFile = nil
	}

	cmd := exec.Command(exe, args...)
	if cfg.Token != "" {
		cmd.Env = append(os.Environ(), "HAKENGAISYA_TOKEN="+cfg.Token)
	}
	configureDetached(cmd)
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return fmt.Errorf("start background hub: %w", err)
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	_ = cmd.Process.Release()

	// Wait up to 6 seconds for the Hub to become healthy.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		if CheckHealth(ctx, cfg.HubURL) {
			return nil
		}
	}
	return fmt.Errorf("timed out waiting for auto-started %s Hub at %s (check %s)", profile.Current.AppName, cfg.HubURL, logPath)
}
