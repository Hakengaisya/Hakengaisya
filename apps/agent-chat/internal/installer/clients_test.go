package installer

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/pelletier/go-toml/v2"
)

func mockHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"USERPROFILE", "HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(k, home)
	}
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	return home
}

func TestSelectedRegistrationPreservesOtherSettings(t *testing.T) {
	home := mockHome(t)
	bin := filepath.Join(home, "Program Files", programName())
	codex := filepath.Join(home, ".codex", "config.toml")
	previous := `# personal settings
model = "my-model"
[mcp_servers.hakengaisya-room]
command = "old"
args = ["mcp-stdio", "--auto-start"]
startup_timeout_sec = 7
[mcp_servers.hakengaisya-room.env]
SAMPLE = "yes"
[mcp_servers.other]
command = "elsewhere"
[settings]
test = true
`
	if err := writeAtomic(codex, []byte(previous), 0600); err != nil {
		t.Fatal(err)
	}
	var u updates
	var result InstallResult
	if err := u.client(home, bin, "codex", &result); err != nil {
		t.Fatal(err)
	}
	if err := u.commit(); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(codex)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Servers map[string]struct {
			Command string
			Args    []string
			Timeout int `toml:"startup_timeout_sec"`
			Env     map[string]string
		} `toml:"mcp_servers"`
	}
	if err = toml.Unmarshal(saved, &doc); err != nil {
		t.Fatal(err)
	}
	m := doc.Servers[profile.Current.ServiceName]
	if m.Command != bin || m.Timeout != 7 || m.Env["SAMPLE"] != "yes" || !strings.Contains(strings.Join(m.Args, " "), "--client codex") || doc.Servers["other"].Command != "elsewhere" || !bytes.HasPrefix(saved, []byte("# personal settings")) {
		t.Fatal("configuration lost")
	}
	if _, err = os.Stat(filepath.Join(home, ".omp")); !os.IsNotExist(err) {
		t.Fatal("changed an unselected client")
	}
	var repeat updates
	if err = repeat.client(home, bin, "codex", &result); err != nil || len(repeat) != 0 {
		t.Fatalf("non-idempotent registration: %v (%d files)", err, len(repeat))
	}
	if _, err = repeat.codexRegistration([]byte("bad = ["), bin); err == nil {
		t.Fatal("malformed TOML was accepted")
	}
	for _, bad := range []string{"null", "bad", "{\"mcpServers\":false}"} {
		if _, err = repeat.jsonRegistration([]byte(bad), bin, "cursor"); err == nil {
			t.Fatal("malformed JSON was accepted")
		}
	}
}

func TestRegistrationMigratesOnlyPersonalKeys(t *testing.T) {
	mockHome(t)
	first, second := domain.NewKey("hkw_"), domain.NewKey("hkw_")
	t.Setenv(profile.Current.TokenEnvVar(), domain.NewKey("hko_"))
	var u updates
	for name, key := range map[string]string{"claude": first, "omp": second} {
		entry := map[string]any{"args": []string{"mcp-stdio", "--token", key}}
		if name == "claude" {
			entry = map[string]any{"env": map[string]string{profile.Current.TokenEnvVar(): key}}
		}
		before, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{profile.Current.ServiceName: entry, "untouched": map[string]any{"command": "keep"}}})
		after, err := u.jsonRegistration(before, "app.exe", name)
		if err != nil || bytes.Contains(after, []byte(key)) || bytes.Contains(after, []byte("--token")) || !bytes.Contains(after, []byte("untouched")) {
			t.Fatal("bad migration", err)
		}
	}
	if err := u.commit(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"claude": first, "omp": second} {
		got, err := ClientToken(name)
		if err != nil || got != want {
			t.Fatal("wrong client key", err)
		}
	}
	if _, err := ClientToken("cursor"); err == nil {
		t.Fatal("unpaired client inherited a key")
	}
	if _, err := credentialPath("../outside"); err == nil {
		t.Fatal("invalid client path accepted")
	}
	if _, err := memberKey(domain.NewKey("hko_")); err == nil {
		t.Fatal("accepted owner key")
	}
	if runtime.GOOS == "windows" {
		path, _ := credentialPath("omp")
		data, err := os.ReadFile(path)
		if err != nil || bytes.Contains(data, []byte(second)) {
			t.Fatal("credential not encrypted")
		}
		if _, err = protect(data, "claude", true); err == nil {
			t.Fatal("client label mismatch")
		}
	}
}

func TestFailureRollsBackWithoutClobberingConcurrentEdits(t *testing.T) {
	home := mockHome(t)
	a, b, c := filepath.Join(home, "old"), filepath.Join(home, "new"), filepath.Join(home, "concurrent")
	if err := os.WriteFile(a, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	var u updates
	for _, name := range []string{a, b, c} {
		if err := u.put(name, []byte("update"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(c, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if u.commit() == nil {
		t.Fatal("expected concurrent update failure")
	}
	if _, err := os.Stat(b); !os.IsNotExist(err) {
		t.Fatal("new file not rolled back")
	}
	for name, want := range map[string]string{a: "before", c: "other"} {
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Fatal("incorrect rollback")
		}
	}
	if _, err := versionDir(home, "../evil"); err == nil {
		t.Fatal("invalid version accepted")
	}
	if _, err := Install("missing", "invalid", false, nil); err == nil {
		t.Fatal("invalid clients accepted")
	}
}
