package bridge

import (
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
)

const (
	DefaultAddr   = "127.0.0.1:47291"
	DefaultHubURL = "http://127.0.0.1:47291"
)

var (
	bridgeBuildTag = "ff92a1ab33c55f903ea5fccf44669761"
	bridgeTagRef   atomic.Pointer[string]
)

func init() {
	bridgeTagRef.Store(&bridgeBuildTag)
}

// DefaultDataDir returns the platform-standard local data directory for AgentChat.
func DefaultDataDir() string {
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "AgentChat")
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "AgentChat")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agent-chat")
}

// DefaultDBPath returns the default SQLite database file path.
func DefaultDBPath() string {
	if env := os.Getenv("AGENTCHAT_DB"); env != "" {
		return env
	}
	if env := os.Getenv("AGENTROOM_DB"); env != "" {
		return env
	}
	return filepath.Join(DefaultDataDir(), "agent-chat.db")
}
