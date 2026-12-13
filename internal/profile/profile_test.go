package profile

import "testing"

func TestCurrentDefaults(t *testing.T) {
	if Current.AppName != "AgentChat" {
		t.Fatalf("AppName = %q, want AgentChat", Current.AppName)
	}
	if Current.ServiceName != "agent-chat" {
		t.Fatalf("ServiceName = %q, want agent-chat", Current.ServiceName)
	}
	if Current.CLIName != "agent-chat" {
		t.Fatalf("CLIName = %q, want agent-chat", Current.CLIName)
	}
	if Current.SkillName != "groupchat" {
		t.Fatalf("SkillName = %q, want groupchat", Current.SkillName)
	}
	if Current.DefaultAddr != "127.0.0.1:47291" {
		t.Fatalf("DefaultAddr = %q, want 127.0.0.1:47291", Current.DefaultAddr)
	}
	if Current.TokenEnvVar() != "AGENTCHAT_TOKEN" {
		t.Fatalf("TokenEnvVar = %q, want AGENTCHAT_TOKEN", Current.TokenEnvVar())
	}
}

func TestEnvPrecedenceAndHelpers(t *testing.T) {
	keys := Current.EnvKeys("HUB")
	if len(keys) != 2 || keys[0] != "AGENTCHAT_HUB" || keys[1] != "AGENTROOM_HUB" {
		t.Fatalf("EnvKeys(HUB) = %#v, want [AGENTCHAT_HUB AGENTROOM_HUB]", keys)
	}

	t.Setenv("AGENTROOM_HUB", "http://127.0.0.1:49991")
	if got := Current.Getenv("HUB"); got != "http://127.0.0.1:49991" {
		t.Fatalf("legacy fallback Getenv(HUB) = %q", got)
	}

	t.Setenv("AGENTCHAT_HUB", "http://127.0.0.1:49992")
	if got := Current.Getenv("HUB"); got != "http://127.0.0.1:49992" {
		t.Fatalf("primary override Getenv(HUB) = %q", got)
	}

	headers := Current.TokenHeaders()
	if len(headers) != 2 || headers[0] != "X-AgentChat-Token" || headers[1] != "X-AgentRoom-Token" {
		t.Fatalf("TokenHeaders() = %#v", headers)
	}

	if !Current.AcceptsService("agent-chat") || !Current.AcceptsService("agentroom") || Current.AcceptsService("other") {
		t.Fatalf("unexpected AcceptsService behavior")
	}
	if !Current.AcceptsPrompt("agent_chat_etiquette") || !Current.AcceptsPrompt("agentroom_etiquette") || Current.AcceptsPrompt("other") {
		t.Fatalf("unexpected AcceptsPrompt behavior")
	}
}
