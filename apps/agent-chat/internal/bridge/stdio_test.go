package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A client started without its key must get an error for each request instead of
// waiting for a reply that never names its request id.
func TestStdioBridgeAnswersUnauthorizedHubWithRequestErrors(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":"UNAUTHORIZED","message":"A valid access key is required."}}`)
	}))
	defer hub.Close()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunStdioBridge(ctx, StdioConfig{HubURL: hub.URL, Stdin: inR, Stdout: outW, Stderr: io.Discard})
		_ = outW.Close()
	}()

	lines := bufio.NewScanner(outR)
	read := func() map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatalf("bridge closed stdout: %v", lines.Err())
		}
		var msg map[string]any
		if err := json.Unmarshal(lines.Bytes(), &msg); err != nil {
			t.Fatalf("bridge wrote non-JSON line %q", lines.Text())
		}
		return msg
	}

	// io.Pipe is unbuffered and the bridge answers initialize inline, so write from another goroutine.
	go func() {
		_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`+"\n"+
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"+
			`{"jsonrpc":"2.0","id":"list-2","method":"tools/list"}`+"\n")
	}()
	seen := map[string]bool{}
	for range 2 {
		msg := read()
		errObj, _ := msg["error"].(map[string]any)
		text, _ := errObj["message"].(string)
		if msg["jsonrpc"] != "2.0" || errObj == nil || !strings.Contains(text, "HAKENGAISYA_TOKEN") {
			t.Fatalf("unauthorized reply is not a JSON-RPC error naming the key variable: %v", msg)
		}
		raw, _ := json.Marshal(msg["id"])
		seen[string(raw)] = true
	}
	if !seen[`1`] || !seen[`"list-2"`] {
		t.Fatalf("errors did not carry both request ids: %v", seen)
	}
	_ = inW.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("bridge did not exit after stdin closed")
	}
}
