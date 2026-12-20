package hub

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPolicyLowerPath(t *testing.T) {
	marks := strings.Repeat("\u0301", 60)
	for _, tc := range []struct{ input, want string }{
		{"Docs/NOTE.TXT", "docs/note.txt"},
		{"Specs/\u0130.TXT", "specs/i\u0307.txt"},
		{"\u03a3", "\u03c3"},
		{"A\u03a3", "a\u03c2"},
		{"A\u03a3B", "a\u03c3b"},
		{"A\u03a3.txt", "a\u03c3.txt"},
		{"A\u03a3/More", "a\u03c2/more"},
		{"A" + marks + "\u03a3" + marks, "a" + marks + "\u03c2" + marks},
		{"A\u03a3" + marks + "B", "a\u03c3" + marks + "b"},
		{"A/\u03a3", "a/\u03c3"},
		{"\U00010400\u03a3", "\U00010428\u03c2"},
		{"Stra\u00dfe", "stra\u00dfe"},
	} {
		if got := policyLowerPath(tc.input); got != tc.want {
			t.Errorf("lower(%+q) = %+q, want %+q", tc.input, got, tc.want)
		}
	}
}

func TestQueueUsesControllerPathKeys(t *testing.T) {
	var board taskBoard
	if err := json.Unmarshal([]byte(`{"jobs":[
		{"id":"T1","department":"D1","state":"review","title":"Proof","writes":["Specs/\u0130"]},
		{"id":"T2","department":"D1","state":"queued","title":"Proof","writes":["specs/i\u0307"]},
		{"id":"T3","department":"D1","state":"queued","title":"Part","writes":["specs/i\u0307/page"]},
		{"id":"T4","department":"D1","state":"queued","title":"Proof","writes":["specs/i"]}
	]}`), &board); err != nil {
		t.Fatal(err)
	}
	holds := board.queueStatus()
	if len(holds) != 2 || holds["T2"].DuplicateOf != "T1" || holds["T3"].BlockedBy != "T1" {
		t.Fatalf("unexpected case holds: %+v", holds)
	}
}

func TestPolicyPathsShareTaskReservationAndBriefIdentity(t *testing.T) {
	for _, tc := range []struct{ upper, lower, distinct string }{
		{"Specs/\u0130", "specs/i\u0307", "specs/i"},
		{"Specs/\u039f\u03a3", "specs/\u03bf\u03c2", "specs/\u03bf\u03c3"},
		{"X/\u00c9", "x/\u00e9", "x/e\u0301"},
		{"X/\u1e9e", "x/\u00df", "x/ss"},
	} {
		key := func(path string) string { return taskScopeKey("Read", "Proof", []string{path}) }
		if key(tc.upper) != key(tc.lower) || key(tc.upper) == key(tc.distinct) {
			t.Errorf("task identity changed for %+q", tc.upper)
		}
		if !writePathsOverlap([]string{tc.upper}, []string{tc.lower + "/child"}) ||
			writePathsOverlap([]string{tc.upper}, []string{tc.distinct + "/child"}) {
			t.Errorf("unexpected path overlap for %+q", tc.upper)
		}
		if _, err := normalizeBriefPaths([]string{tc.upper, tc.lower}); err == nil {
			t.Errorf("accepted duplicate paths for %+q", tc.upper)
		}
		paths, err := normalizeBriefPaths([]string{tc.upper, tc.distinct})
		if err != nil || len(paths) != 2 || paths[0] != tc.upper || paths[1] != tc.distinct {
			t.Errorf("changed distinct paths for %+q", tc.upper)
		}
	}
}
