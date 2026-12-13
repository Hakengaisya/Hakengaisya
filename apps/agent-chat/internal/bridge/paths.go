package bridge

import (
	"os"
	"path/filepath"
	"runtime"
)

const (
	DefaultAddr   = "127.0.0.1:47292"
	DefaultHubURL = "http://127.0.0.1:47292"
)

// DefaultDataDir returns the platform-standard local data directory for AgentChat.
func DefaultDataDir() string {
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "Hakengaisya")
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "Hakengaisya")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".hakengaisya")
}

// DefaultDBPath returns the default SQLite database file path.
func DefaultDBPath() string {
	if env := os.Getenv("HAKENGAISYA_DB"); env != "" {
		return env
	}
	return filepath.Join(DefaultDataDir(), "company.db")
}
