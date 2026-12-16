package hub

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVerdictCardListsMetricValuesAndWins(t *testing.T) {
	var board verdictBoard
	raw := `{"jobs":[{"id":"T4a","title":"Regex"},{"id":"T4b","title":"Scanner"}],"disputes":[{"id":"X4","version":9,"state":"decision","title":"Parse",
	 "package":{"stop":"converged","round":1,"digest":"d","recommendation":{"outcome":"adopt","proposal":"T4b","reason":"Highest score"},
	 "proposals":[{"job":"T4a","commit":"aaaaaaa","counts":{"supported":3},"metric_wins":0,"score":3},{"job":"T4b","commit":"bbbbbbb","counts":{"supported":3},"metric_wins":1,"score":4}],
	 "metrics":[{"check":"bench","metric":"ops","better":"higher","values":[{"job":"T4a","value":15034884,"run":"R6"},{"job":"T4b","value":70438514,"run":"R12"}],"leader":"T4b"},
	            {"check":"size","metric":"bytes","values":[{"job":"T4a","value":1.5,"run":"R7"}]}]}}]}`
	if err := json.Unmarshal([]byte(raw), &board); err != nil {
		t.Fatal(err)
	}
	body := verdictQuestion("delivery", "human_delivery", board, board.Disputes[0]).Description
	for _, want := range []string{
		"- T4b Scanner @bbbbbbb: score 4; 3 supported, 1 metric win(s)\n",
		"- bench ops (higher is better): T4a 15034884, T4b 70438514; point to T4b\n",
		"- size bytes: T4a 1.5\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the card lacks %q:\n%s", want, body)
		}
	}
}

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
