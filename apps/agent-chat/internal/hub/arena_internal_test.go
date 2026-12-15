package hub

import (
	"strings"
	"testing"
)

func TestArenaEnvironmentDropsEveryHubAndAgentChatVariable(t *testing.T) {
	t.Setenv("HAKENGAISYA_TOKEN", "secret")
	t.Setenv("HAKENGAISYA_OWNER_KEY", "secret")
	t.Setenv("agentchat_hub_key", "secret")
	t.Setenv("ARENA_KEEP", "kept")
	kept := false
	for _, e := range arenaEnvironment() {
		k, v, _ := strings.Cut(e, "=")
		if v == "secret" {
			t.Fatalf("%s reached the arena runner", k)
		}
		kept = kept || e == "ARENA_KEEP=kept"
	}
	if !kept {
		t.Fatal("ordinary variables must still reach checks")
	}
}
