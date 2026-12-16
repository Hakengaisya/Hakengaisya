package api_test

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestSessionUsageSourcesRequireLocalOwner(t *testing.T) {
	const owner = "local-owner"
	ts, svc := newGatewayTestServer(t, owner, false, nil)
	remote, _ := newGatewayTestServer(t, owner, true, nil)
	lead, err := svc.SaveAccess(t.Context(), "", domain.Access{ServerID: "home", Role: "lead", Name: "Manager", Channels: []string{"general"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	check := func(base, method, key, origin, body string, header bool, want int) {
		t.Helper()
		r, err := http.NewRequest(method, base+"/api/v1/rooms/general/session-usage-sources", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Origin", origin)
		if header {
			r.Header.Set("X-Hakengaisya-Owner", "board")
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: status %d, expected %d", method, body, res.StatusCode, want)
		}
		if want == 200 && (string(bytes.TrimSpace(data)) != `{"sources":[]}` || res.Header.Get("Cache-Control") != "no-store") {
			t.Fatalf("unexpected source list: %s", data)
		}
	}
	const seat = `"member_id":"unlinked","client_type":"codex","conversation_ref":"01234567-89ab-4cde-8123-456789abcdef"`
	for _, method := range []string{http.MethodGet, http.MethodPatch} {
		body := `{` + seat + `,"enabled":false}`
		check(ts.URL, method, lead, ts.URL, body, true, 403)
		check(ts.URL, method, owner, ts.URL, body, false, 403)
		check(ts.URL, method, owner, "http://localhost:9", body, true, 403)
		check(remote.URL, method, owner, remote.URL, body, true, 403)
	}
	check(ts.URL, http.MethodGet, owner, ts.URL, "", true, 200)
	for _, body := range []string{
		`{}`,
		`{` + seat + `,"enabled":false}{}`,
		`{` + seat + `,"enabled":false,"unexpected":1}`,
		// No seat of this channel is connected to that session, whatever is asked of it.
		`{` + seat + `,"enabled":true}`,
		`{` + seat + `,"enabled":false}`,
		`{` + seat + `,"enabled":false,"forget":true}`,
		`{` + seat + `,"enabled":true,"forget":true}`,
	} {
		check(ts.URL, http.MethodPatch, owner, ts.URL, body, true, 400)
	}
}
