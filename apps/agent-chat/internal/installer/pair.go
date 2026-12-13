package installer

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/profile"
)

func credentialPath(name string) (string, error) {
	if !slices.Contains(clients, name) {
		return "", errors.New("choose one client from agy, claude, codex, omp or cursor")
	}
	return filepath.Join(profile.Current.DataDir(), "clients", name+".key"), nil
}

func memberKey(input string) (string, error) {
	key := strings.TrimSpace(input)
	if !strings.HasPrefix(key, "hkw_") || len(key) != 68 {
		return "", errors.New("use a personal member key from an invitation")
	}
	if _, err := hex.DecodeString(key[4:]); err != nil {
		return "", errors.New("invalid personal key")
	}
	return key, nil
}

// Read a single member key without echo. The MCP entry stores only the client label.
func Pair(name string, input *os.File) error {
	path, err := credentialPath(name)
	if err != nil {
		return err
	}
	restore, err := privateInput(input)
	if err != nil {
		return err
	}
	defer restore()
	fmt.Fprintf(os.Stderr, "Personal access key for %s: ", name)
	line, err := bufio.NewReader(io.LimitReader(input, 256)).ReadString('\n')
	fmt.Fprintln(os.Stderr)
	if err != nil && err != io.EOF {
		return err
	}
	key, err := memberKey(line)
	if err != nil {
		return err
	}
	data, err := protect([]byte(key), name, false)
	if err != nil {
		return err
	}
	return writeAtomic(path, data, 0600)
}

func ClientToken(name string) (string, error) {
	path, err := credentialPath(name)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("pair %s with a member invitation using %s pair --client %s", name, programName(), name)
	}
	data, err := protect(raw, name, true)
	if err != nil {
		return "", fmt.Errorf("re-pair %s with its own member invitation", name)
	}
	defer clear(data)
	return memberKey(string(bytes.TrimSpace(data)))
}
