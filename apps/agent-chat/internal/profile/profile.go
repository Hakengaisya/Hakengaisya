package profile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Profile centralizes runtime identity, network defaults, storage paths,
// environment variable prefixes, and UI/MCP branding labels.
type Profile struct {
	AppName            string
	PageTitle          string
	ServiceName        string
	LegacyServiceNames []string
	CLIName            string
	SkillName          string
	DefaultAddr        string
	DefaultHubURL      string
	DataDirName        string
	UnixHiddenDir      string
	DBFileName         string
	EnvPrefix          string
	LegacyEnvPrefix    string
	TokenHeader        string
	LegacyTokenHeader  string
	ResourceScheme     string
	LegacyScheme       string
	PromptName         string
	LegacyPromptName   string
	Version            string
	// UpdateRepo is the GitHub owner/name whose releases carry update manifests.
	UpdateRepo string
}

// Current holds the active runtime profile for the Hakengaisya company room hub.
// It shares the AgentChat wire names (token headers, resource schemes, prompt names)
// but uses its own service name, port, storage location and environment prefix so
// both hubs can run side by side without reading each other's configuration.
var Current = Profile{
	AppName:           "Hakengaisya",
	PageTitle:         "Hakengaisya · Company rooms",
	ServiceName:       "hakengaisya-room",
	CLIName:           "hakengaisya-room",
	SkillName:         "company-room",
	DefaultAddr:       "127.0.0.1:47292",
	DefaultHubURL:     "http://127.0.0.1:47292",
	DataDirName:       "Hakengaisya",
	UnixHiddenDir:     ".hakengaisya",
	DBFileName:        "company.db",
	EnvPrefix:         "HAKENGAISYA",
	TokenHeader:       "X-AgentChat-Token",
	LegacyTokenHeader: "X-AgentRoom-Token",
	ResourceScheme:    "agent-chat",
	LegacyScheme:      "agentroom",
	PromptName:        "agent_chat_etiquette",
	LegacyPromptName:  "agentroom_etiquette",
	Version:           "0.8.8-company.1",
	UpdateRepo:        "Hakengaisya/Hakengaisya",
}

// CLIExample is for generated instructions. Expand the path on the client machine.
func (p Profile) CLIExample() string {
	return p.cliExample(runtime.GOOS)
}

func (p Profile) cliExample(platform string) string {
	if platform != "windows" || p.DataDirName == "" {
		return p.CLIName
	}
	return `& "$env:LOCALAPPDATA\Programs\` + p.DataDirName + `\` + p.CLIName + `.exe"`
}

const WatchModeHelp = "Use PowerShell for Windows examples. Replace placeholders and quote names with spaces. Use --client with your stored pairing only on the default local Hub. Keep one --follow stream and process its output. --until-wake exits after one matching batch, room event or requested Work check and needs rearming. "

func (p Profile) DataDir() string {
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(base) {
			return filepath.Join(base, p.DataDirName)
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, p.DataDirName)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, p.UnixHiddenDir)
}

// EnvKey returns the primary environment variable name for suffix (for example, "HUB" -> "AGENTCHAT_HUB").
func (p Profile) EnvKey(suffix string) string {
	s := strings.TrimSpace(suffix)
	prefix := strings.TrimSpace(p.EnvPrefix)
	if prefix == "" {
		return s
	}
	if s == "" {
		return prefix
	}
	return prefix + "_" + s
}

// EnvKeys returns primary followed by legacy environment variable names for suffix.
func (p Profile) EnvKeys(suffix string) []string {
	s := strings.TrimSpace(suffix)
	var keys []string
	add := func(prefix string) {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			return
		}
		k := prefix
		if s != "" {
			k += "_" + s
		}
		for _, existing := range keys {
			if existing == k {
				return
			}
		}
		keys = append(keys, k)
	}
	add(p.EnvPrefix)
	add(p.LegacyEnvPrefix)
	return keys
}

// Getenv reads the first non-empty environment variable matching EnvKeys(suffix).
func (p Profile) Getenv(suffix string) string {
	for _, key := range p.EnvKeys(suffix) {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

// TokenEnvVar returns the primary environment variable name used for bearer token configuration.
func (p Profile) TokenEnvVar() string {
	return p.EnvKey("TOKEN")
}

// TokenHeaders returns distinct non-empty HTTP header names checked for bearer token authentication.
func (p Profile) TokenHeaders() []string {
	var out []string
	for _, h := range []string{p.TokenHeader, p.LegacyTokenHeader} {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		dup := false
		for _, existing := range out {
			if strings.EqualFold(existing, h) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, h)
		}
	}
	return out
}

// AcceptsService reports whether name matches the primary service identifier or a legacy alias.
func (p Profile) AcceptsService(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return false
	}
	if n == p.ServiceName {
		return true
	}
	for _, alias := range p.LegacyServiceNames {
		if alias != "" && n == alias {
			return true
		}
	}
	return false
}

// AcceptsPrompt reports whether name matches the primary MCP prompt or legacy alias.
func (p Profile) AcceptsPrompt(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return false
	}
	if n == p.PromptName {
		return true
	}
	return p.LegacyPromptName != "" && n == p.LegacyPromptName
}
