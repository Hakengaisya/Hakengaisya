package profile

import "testing"

func TestLauncherExamples(t *testing.T) {
	p := Profile{CLIName: "local-chat", DataDirName: "Company Room"}
	t.Setenv("LOCALAPPDATA", "private-user")
	if got := p.cliExample("windows"); got != `& "$env:LOCALAPPDATA\Programs\Company Room\local-chat.exe"` {
		t.Fatalf("unexpected PowerShell command %q", got)
	}
	for _, platform := range []string{"linux", "darwin"} {
		if got := p.cliExample(platform); got != p.CLIName {
			t.Fatalf("unexpected %s command %q", platform, got)
		}
	}
}

func TestCurrentDefaults(t *testing.T) {
	if Current.ServiceName != "hakengaisya-room" || Current.CLIName != "hakengaisya-room" {
		t.Fatalf("service/CLI = %q/%q, want hakengaisya-room", Current.ServiceName, Current.CLIName)
	}
	if Current.SkillName != "company-room" {
		t.Fatalf("SkillName = %q, want company-room", Current.SkillName)
	}
	if Current.DefaultAddr != "127.0.0.1:47292" || Current.DBFileName != "company.db" {
		t.Fatalf("addr/db = %q/%q", Current.DefaultAddr, Current.DBFileName)
	}
	if Current.TokenEnvVar() != "HAKENGAISYA_TOKEN" {
		t.Fatalf("TokenEnvVar = %q, want HAKENGAISYA_TOKEN", Current.TokenEnvVar())
	}
}

// The company hub must coexist with a standalone AgentChat hub on the same machine:
// it must not read AGENTCHAT_* settings or treat an AgentChat health response as its own.
func TestCurrentIgnoresStandaloneAgentChat(t *testing.T) {
	t.Setenv("AGENTCHAT_HUB", "http://127.0.0.1:47291")
	t.Setenv("AGENTROOM_HUB", "http://127.0.0.1:47291")
	if got := Current.Getenv("HUB"); got != "" {
		t.Fatalf("Getenv(HUB) read a standalone variable: %q", got)
	}
	if Current.AcceptsService("agent-chat") || Current.AcceptsService("agentroom") {
		t.Fatalf("company hub accepted a standalone AgentChat service name")
	}
	if !Current.AcceptsService("hakengaisya-room") {
		t.Fatalf("company hub rejected its own service name")
	}
}

func TestEnvPrecedenceAndHelpers(t *testing.T) {
	p := Profile{
		ServiceName:        "agent-chat",
		LegacyServiceNames: []string{"agentroom"},
		EnvPrefix:          "AGENTCHAT",
		LegacyEnvPrefix:    "AGENTROOM",
		TokenHeader:        "X-AgentChat-Token",
		LegacyTokenHeader:  "X-AgentRoom-Token",
		PromptName:         "agent_chat_etiquette",
		LegacyPromptName:   "agentroom_etiquette",
	}
	keys := p.EnvKeys("HUB")
	if len(keys) != 2 || keys[0] != "AGENTCHAT_HUB" || keys[1] != "AGENTROOM_HUB" {
		t.Fatalf("EnvKeys(HUB) = %#v, want [AGENTCHAT_HUB AGENTROOM_HUB]", keys)
	}

	t.Setenv("AGENTROOM_HUB", "http://127.0.0.1:49991")
	if got := p.Getenv("HUB"); got != "http://127.0.0.1:49991" {
		t.Fatalf("legacy fallback Getenv(HUB) = %q", got)
	}

	t.Setenv("AGENTCHAT_HUB", "http://127.0.0.1:49992")
	if got := p.Getenv("HUB"); got != "http://127.0.0.1:49992" {
		t.Fatalf("primary override Getenv(HUB) = %q", got)
	}

	headers := p.TokenHeaders()
	if len(headers) != 2 || headers[0] != "X-AgentChat-Token" || headers[1] != "X-AgentRoom-Token" {
		t.Fatalf("TokenHeaders() = %#v", headers)
	}

	if !p.AcceptsService("agent-chat") || !p.AcceptsService("agentroom") || p.AcceptsService("other") {
		t.Fatalf("unexpected AcceptsService behavior")
	}
	if !p.AcceptsPrompt("agent_chat_etiquette") || !p.AcceptsPrompt("agentroom_etiquette") || p.AcceptsPrompt("other") {
		t.Fatalf("unexpected AcceptsPrompt behavior")
	}
}
