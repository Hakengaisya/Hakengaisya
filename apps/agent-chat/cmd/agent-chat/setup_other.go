//go:build !windows

package main

import (
	"errors"
	"github.com/agent-chat/agent-chat/internal/installer"
)

func installDesktop(string, string, map[string]string) (installer.InstallResult, error) {
	return installer.InstallResult{}, errors.New("desktop activation requires Windows setup")
}
