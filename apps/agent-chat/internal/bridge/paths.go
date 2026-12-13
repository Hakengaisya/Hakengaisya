package bridge

import (
	"path/filepath"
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
	return profile.Current.DataDir()
}

// DefaultDBPath returns the default SQLite database file path.
func DefaultDBPath() string {
	if env := profile.Current.Getenv("DB"); env != "" {
		return env
	}
	return filepath.Join(DefaultDataDir(), profile.Current.DBFileName)
}
