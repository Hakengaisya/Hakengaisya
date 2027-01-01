package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// LauncherConflict checks the first local executable on the inherited Windows PATH.
// Never execute a candidate or send its path to a client.
func LauncherConflict(launcher string) bool {
	if runtime.GOOS != "windows" || launcher == "" {
		return false
	}
	return launcherConflict(launcher, os.Getenv("PATH"))
}

func launcherConflict(launcher, path string) bool {
	target, _ := os.Stat(launcher)
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) || strings.HasPrefix(dir, "\\\\") || strings.HasPrefix(dir, "//") {
			continue
		}
		file := filepath.Join(dir, filepath.Base(launcher))
		// Setup can run before the first copy has been installed.
		if filepath.Clean(file) == filepath.Clean(launcher) || runtime.GOOS == "windows" && strings.EqualFold(filepath.Clean(file), filepath.Clean(launcher)) {
			return false
		}
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		return target == nil || !os.SameFile(target, info)
	}
	return false
}
