package installer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

var clients = []string{"agy", "claude", "codex", "omp", "cursor"}

// parseClients accepts "installed" for the clients that already register this server.
func parseClients(home, names string) ([]string, error) {
	if names == "all" {
		return slices.Clone(clients), nil
	}
	if names == "installed" {
		var found []string
		for _, name := range clients {
			ok, err := registered(home, name)
			if err != nil {
				return nil, err
			}
			if ok {
				found = append(found, name)
			}
		}
		return found, nil
	}
	var result []string
	if names == "" || names == "none" {
		return result, nil
	}
	for _, name := range strings.Split(names, ",") {
		name = strings.TrimSpace(name)
		if !slices.Contains(clients, name) {
			return nil, errors.New("choose agy, claude, codex, omp, cursor, all, installed or none")
		}
		if !slices.Contains(result, name) {
			result = append(result, name)
		}
	}
	return result, nil
}

func clientArgs(client string) []string {
	return []string{"mcp-stdio", "--client", client, "--hub", profile.Current.DefaultHubURL}
}

func (u *updates) updateEntry(entry map[string]any, bin, name string) error {
	if _, ok := entry["url"]; ok {
		return errors.New("an HTTP connection already uses the service name")
	}
	if _, ok := entry["type"]; ok && entry["type"] != "stdio" {
		return errors.New("unexpected client transport")
	}
	var priorKey string
	var args []string
	if raw, ok := entry["args"]; ok {
		b, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(b, &args) != nil {
			return errors.New("invalid MCP arguments")
		}
	}
	for i, arg := range args {
		if arg == "--token" && i+1 < len(args) {
			priorKey = args[i+1]
		}
		if value, ok := strings.CutPrefix(arg, "--token="); ok {
			priorKey = value
		}
	}
	entry["command"] = bin
	entry["args"] = clientArgs(name)
	if name == "omp" && entry["timeout"] == nil {
		entry["timeout"] = 10000
	}
	if name == "claude" {
		entry["type"] = "stdio"
	}
	if v, ok := entry["env"]; ok {
		env, ok := v.(map[string]any)
		if !ok {
			return errors.New("unsupported MCP environment")
		}
		for k := range env {
			if strings.EqualFold(k, profile.Current.TokenEnvVar()) {
				key, ok := env[k].(string)
				if !ok || (key != "" && priorKey != "" && key != priorKey) {
					return errors.New("conflicting personal keys in the existing entry")
				}
				if key != "" {
					priorKey = key
				}
				delete(env, k)
			}
		}
		if len(env) == 0 {
			delete(entry, "env")
		}
	}
	if priorKey != "" {
		key, err := memberKey(priorKey)
		if err != nil {
			return errors.New("existing entry has a non-member credential. Remove it or deselect this client")
		}
		path, err := credentialPath(name)
		if err != nil {
			return err
		}
		if _, err = os.Stat(path); err == nil {
			saved, err := ClientToken(name)
			if err != nil || saved != key {
				return errors.New("existing invitation differs from the paired key. Resolve it before updating")
			}
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		protected, err := protect([]byte(key), name, false)
		if err != nil {
			return err
		}
		return u.put(path, protected, 0600)
	}
	return nil
}

func (u *updates) jsonRegistration(raw []byte, bin, name string) ([]byte, error) {
	root := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) != 0 {
		if json.Unmarshal(raw, &root) != nil || root == nil {
			return nil, errors.New("expected a JSON object")
		}
	}
	servers := map[string]json.RawMessage{}
	if b, ok := root["mcpServers"]; ok && (json.Unmarshal(b, &servers) != nil || servers == nil) {
		return nil, errors.New("invalid mcpServers object")
	}
	key := profile.Current.ServiceName
	entry := map[string]any{}
	if b, ok := servers[key]; ok {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		if d.Decode(&entry) != nil || entry == nil {
			return nil, errors.New("invalid existing server entry")
		}
	}
	if err := u.updateEntry(entry, bin, name); err != nil {
		return nil, err
	}
	var err error
	if servers[key], err = json.Marshal(entry); err != nil {
		return nil, err
	}
	if root["mcpServers"], err = json.Marshal(servers); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(root, "", "  ")
	return append(b, '\n'), err
}

// Replace only this server's TOML tables. Keep comments, ordering and unrelated settings.
func (u *updates) codexRegistration(raw []byte, bin string) ([]byte, error) {
	var doc struct {
		Servers map[string]map[string]any `toml:"mcp_servers"`
	}
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, errors.New("unable to parse Codex TOML")
	}
	service := profile.Current.ServiceName
	entry, exists := doc.Servers[service]
	if !exists {
		entry = map[string]any{}
	}
	if err := u.updateEntry(entry, bin, "codex"); err != nil {
		return nil, err
	}
	var p unstable.Parser
	p.Reset(raw)
	var out bytes.Buffer
	start, skip, found := 0, false, false
	for p.NextExpression() {
		expr := p.Expression()
		if expr.Kind != unstable.Table && expr.Kind != unstable.ArrayTable {
			continue
		}
		it := expr.Key()
		if !it.Next() {
			return nil, errors.New("missing TOML table key")
		}
		pos := bytes.LastIndexByte(raw[:it.Node().Raw.Offset], '\n') + 1
		if !skip {
			out.Write(raw[start:pos])
		}
		start = pos
		skip = string(it.Node().Data) == "mcp_servers" && it.Next() && string(it.Node().Data) == service
		found = found || skip
	}
	if p.Error() != nil || exists && !found {
		return nil, errors.New("use a standard Codex MCP server table")
	}
	if !skip {
		out.Write(raw[start:])
	}
	block, err := toml.Marshal(map[string]any{"mcp_servers": map[string]any{service: entry}})
	if err != nil {
		return nil, err
	}
	// Encoding a nested map may emit a parent table already declared by the host.
	block = bytes.TrimPrefix(block, []byte("[mcp_servers]\n"))
	result := append(bytes.TrimRight(out.Bytes(), "\r\n"), '\n', '\n')
	result = append(result, bytes.TrimLeft(block, "\r\n")...)
	var verify map[string]any
	if toml.Unmarshal(result, &verify) != nil {
		return nil, errors.New("Codex settings cannot be updated safely")
	}
	return result, nil
}

// clientFiles returns a client's MCP settings file and the directories receiving the skill.
func clientFiles(home, name string) (string, []string, error) {
	config := map[string]string{
		"agy": ".gemini/config/mcp_config.json", "claude": ".claude.json",
		"codex": ".codex/config.toml", "omp": ".omp/agent/mcp.json", "cursor": ".cursor/mcp.json",
	}[name]
	paths := map[string][]string{
		"agy":    {".gemini/config/skills"},
		"claude": {".claude/commands", ".claude/skills"},
		"codex":  {".codex/prompts", ".codex/skills"},
		"omp":    {".omp/agent/commands", ".omp/agent/skills", ".agents/commands", ".agents/skills"},
		"cursor": {".cursor/commands", ".cursor/skills"},
	}[name]
	if name == "codex" && os.Getenv("CODEX_HOME") != "" {
		dir := os.Getenv("CODEX_HOME")
		if !filepath.IsAbs(dir) {
			return "", nil, errors.New("CODEX_HOME must be absolute")
		}
		home = dir
		config = "config.toml"
		paths = []string{"prompts", "skills"}
	}
	dirs := make([]string, len(paths))
	for i, p := range paths {
		dirs[i] = filepath.Join(home, p)
	}
	return filepath.Join(home, config), dirs, nil
}

// registered reports whether a client's settings already contain this server's entry.
func registered(home, name string) (bool, error) {
	config, _, err := clientFiles(home, name)
	if err != nil {
		return false, err
	}
	raw, err := os.ReadFile(config)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if name == "codex" {
		var doc struct {
			Servers map[string]any `toml:"mcp_servers"`
		}
		if toml.Unmarshal(raw, &doc) != nil {
			return false, nil
		}
		_, ok := doc.Servers[profile.Current.ServiceName]
		return ok, nil
	}
	var doc struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return false, nil
	}
	_, ok := doc.Servers[profile.Current.ServiceName]
	return ok, nil
}

func (u *updates) client(home, bin, name string, res *InstallResult) error {
	config, paths, err := clientFiles(home, name)
	if err != nil {
		return err
	}
	err = u.plan(config, 0600, func(raw []byte) ([]byte, error) {
		if name == "codex" {
			return u.codexRegistration(raw, bin)
		}
		return u.jsonRegistration(raw, bin, name)
	})
	if err != nil {
		return err
	}
	res.Configured = append(res.Configured, name)
	for _, dir := range paths {
		file := filepath.Join(dir, profile.Current.SkillName+".md")
		content := groupchatCommandDoc()
		if filepath.Base(dir) == "skills" {
			file = filepath.Join(dir, profile.Current.SkillName, "SKILL.md")
			content = groupchatSkillDoc(name == "cursor")
		}
		if err := u.put(file, []byte(content), 0600); err != nil {
			return err
		}
		res.Commands = append(res.Commands, file)
	}
	return nil
}

func Install(current, selection string, preview bool, pairings map[string]string) (InstallResult, error) {
	return InstallWithActivation(current, selection, preview, pairings, nil)
}

// InstallWithActivation retains the old client settings and version pointers until the new build is serving.
func InstallWithActivation(current, selection string, preview bool, pairings map[string]string, activate func(InstallResult) error) (InstallResult, error) {
	var res InstallResult
	home, err := os.UserHomeDir()
	if err != nil {
		return res, err
	}
	chosen, err := parseClients(home, selection)
	if err != nil {
		return res, err
	}
	root, err := installRoot(home)
	if err != nil {
		return res, err
	}
	res.BinaryPath = filepath.Join(root, programName())
	res.Preview = preview
	if LauncherConflict(res.BinaryPath) {
		res.Warnings = append(res.Warnings, "PATH selects another copy of "+programName()+". Use the full installed launcher path for new watches. Verify the build with version --json. Setup leaves other files and PATH unchanged.")
	}
	for name := range pairings {
		if !slices.Contains(chosen, name) {
			return res, errors.New("pairings require a selected client")
		}
	}
	var u updates
	for _, client := range chosen {
		if err = u.client(home, res.BinaryPath, client, &res); err != nil {
			return res, err
		}
		if key := pairings[client]; key != "" {
			validated, err := memberKey(key)
			if err != nil {
				return res, err
			}
			path, err := credentialPath(client)
			if err != nil {
				return res, err
			}
			data, err := protect([]byte(validated), client, false)
			if err != nil {
				return res, err
			}
			// A new explicit invitation supersedes migration from the old config.
			u = slices.DeleteFunc(u, func(c change) bool { return c.path == path })
			if err = u.put(path, data, 0600); err != nil {
				return res, err
			}
		}
	}
	if preview {
		return res, nil
	}
	current, err = filepath.Abs(current)
	if err != nil {
		return res, err
	}
	if runtime.GOOS == "windows" {
		id, err := stageVersion(root, current)
		if err != nil {
			return res, err
		}
		res.VersionID = id
		var launcher updates
		if err = ensureLauncher(root, current, res.BinaryPath, &launcher); err != nil {
			return res, err
		}
		u = append(launcher, u...)
		if err = u.activate(root, id); err != nil {
			return res, err
		}
	} else {
		data, err := os.ReadFile(current)
		if err != nil {
			return res, err
		}
		if err = u.put(res.BinaryPath, data, 0755); err != nil {
			return res, err
		}
	}
	if err = u.commit(); err != nil {
		return res, fmt.Errorf("installation failed: %w", err)
	}
	if activate != nil {
		if err := activate(res); err != nil {
			return res, errors.Join(err, u.revert())
		}
	}
	return res, nil
}

func ensureLauncher(root, current, target string, u *updates) error {
	if _, err := os.Stat(filepath.Join(root, activeFile)); err == nil {
		if f, err := os.Lstat(target); err == nil && f.Mode().IsRegular() && (hasIcon(target) || !hasIcon(current)) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	data, err := os.ReadFile(current)
	if err != nil {
		return err
	}
	return u.put(target, data, 0700)
}
