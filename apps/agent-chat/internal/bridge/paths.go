package bridge

import (
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"

	"github.com/agent-chat/agent-chat/internal/profile"
)

var (
	DefaultAddr   = profile.Current.DefaultAddr
	DefaultHubURL = profile.Current.DefaultHubURL
)

var (
	bridgeBuildTag = "ff92a1ab33c55f903ea5fccf44669761"
	bridgeTagRef   atomic.Pointer[string]
)

func init() {
	bridgeTagRef.Store(&bridgeBuildTag)
}

// DefaultDataDir returns the platform-standard local data directory for the active profile.
func DefaultDataDir() string {
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, profile.Current.DataDirName)
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, profile.Current.DataDirName)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, profile.Current.UnixHiddenDir)
}

// DefaultDBPath returns the default SQLite database file path.
func DefaultDBPath() string {
	if env := profile.Current.Getenv("DB"); env != "" {
		return env
	}
	return filepath.Join(DefaultDataDir(), profile.Current.DBFileName)
}
