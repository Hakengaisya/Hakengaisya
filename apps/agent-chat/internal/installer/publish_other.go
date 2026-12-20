//go:build !windows

package installer

import "os"

func publishVersion(dir, dest, _ string) error {
	return os.Rename(dir, dest)
}
