package installer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/pelletier/go-toml/v2"
)

// Inspect registration without opening the personal key or starting the CLI.
func ClientRegistration(name string) (registered, paired bool) {
	key, err := credentialPath(name)
	if err != nil {
		return false, false
	}
	info, err := os.Lstat(key)
	paired = err == nil && info.Mode().IsRegular() && info.Size() > 0
	home, err := os.UserHomeDir()
	if err != nil {
		return false, paired
	}
	file, _, err := clientFiles(home, name)
	if err != nil {
		return false, paired
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return false, paired
	}
	type registration struct {
		Command  string
		Args     []string
		Enabled  *bool
		Disabled bool
		Type     string
		URL      string
	}
	var doc struct {
		Servers map[string]registration `json:"mcpServers" toml:"mcp_servers"`
	}
	if name == "codex" {
		err = toml.Unmarshal(raw, &doc)
	} else {
		err = json.Unmarshal(raw, &doc)
	}
	entry, ok := doc.Servers[profile.Current.ServiceName]
	if err != nil || !ok || entry.Disabled || entry.Enabled != nil && !*entry.Enabled ||
		entry.URL != "" || entry.Type != "" && entry.Type != "stdio" || !slices.Equal(entry.Args, clientArgs(name)) {
		return false, paired
	}
	root, err := installRoot(home)
	if err != nil || !filepath.IsAbs(entry.Command) {
		return false, paired
	}
	want := filepath.Join(root, programName())
	match := filepath.Clean(entry.Command) == want
	if runtime.GOOS == "windows" {
		match = strings.EqualFold(filepath.Clean(entry.Command), want)
	}
	info, err = os.Stat(want)
	return match && err == nil && info.Mode().IsRegular(), paired
}
