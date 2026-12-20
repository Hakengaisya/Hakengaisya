package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// Use an atomic move without MOVEFILE_REPLACE_EXISTING, including after a retry.
func moveNewVersion(from, to string) error {
	path := func(name string) (*uint16, error) {
		name = filepath.Clean(name)
		if !filepath.IsAbs(name) {
			return nil, os.ErrInvalid
		}
		if !strings.HasPrefix(name, `\\?\`) {
			if strings.HasPrefix(name, `\\`) {
				name = `\\?\UNC\` + name[2:]
			} else {
				name = `\\?\` + name
			}
		}
		return windows.UTF16PtrFromString(name)
	}
	src, err := path(from)
	if err != nil {
		return err
	}
	dst, err := path(to)
	if err != nil {
		return err
	}
	if err = windows.MoveFileEx(src, dst, 0); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

func publishVersion(dir, dest, id string) error {
	return publishWithRetry(dir, dest, id, time.Sleep)
}

func publishWithRetry(dir, dest, id string, pause func(time.Duration)) error {
	for attempt := 0; ; attempt++ {
		err := moveNewVersion(dir, dest)
		if err == nil {
			return nil
		}
		if attempt >= 5 || !(errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
			errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)) {
			return err
		}
		if _, statErr := os.Lstat(dest); !os.IsNotExist(statErr) {
			return err
		}
		pause(50 * time.Millisecond << attempt)
		if err = verifyPayload(dir, id); err != nil {
			return fmt.Errorf("recheck staged bundle: %w", err)
		}
	}
}
