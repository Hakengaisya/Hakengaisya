package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/mcpserver"
	"github.com/agent-chat/agent-chat/internal/profile"
)

func TestRunStdioBridgeWrapsUnauthorizedJSONError(t *testing.T) {
	notifSeen := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/mcp" {
			raw, _ := io.ReadAll(r.Body)
			if strings.Contains(string(raw), `"notifications/initialized"`) {
				select {
				case notifSeen <- struct{}{}:
				default:
				}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAUTHORIZED","message":"valid bearer token required"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	inPr, inPw := io.Pipe()
	outPr, outPw := io.Pipe()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	bridgeDone := make(chan error, 1)
	go func() {
		err := RunStdioBridge(ctx, StdioConfig{
			HubURL:    srv.URL,
			AutoStart: false,
			Stdin:     inPr,
			Stdout:    outPw,
			Stderr:    io.Discard,
		})
		_ = outPw.Close()
		bridgeDone <- err
	}()

	linesCh := make(chan string, 8)
	readErrCh := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(outPr)
		for sc.Scan() {
			linesCh <- sc.Text()
		}
		readErrCh <- sc.Err()
		close(linesCh)
	}()

	writeReq := func(line string) {
		t.Helper()
		if _, err := io.WriteString(inPw, line+"\n"); err != nil {
			t.Fatalf("write stdin failed: %v", err)
		}
	}

	writeReq(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	writeReq(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

	select {
	case <-notifSeen:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for notifications/initialized on test server")
	}

	writeReq(`{"jsonrpc":"2.0","id":"req-2","method":"tools/list"}`)

	got := make(map[string]mcpserver.JSONRPCResponse)
	for len(got) < 2 {
		select {
		case line, ok := <-linesCh:
			if !ok {
				t.Fatalf("stdout closed prematurely with %d responses", len(got))
			}
			var resp mcpserver.JSONRPCResponse
			if err := json.Unmarshal([]byte(line), &resp); err != nil {
				t.Fatalf("invalid JSON line %q: %v", line, err)
			}
			got[string(resp.ID)] = resp
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for JSON-RPC error responses, got %d", len(got))
		}
	}

	_ = inPw.Close()
	if err := <-bridgeDone; err != nil {
		t.Fatalf("RunStdioBridge returned error: %v", err)
	}
	if err := <-readErrCh; err != nil {
		t.Fatalf("stdout scanner failed: %v", err)
	}
	for extra := range linesCh {
		t.Fatalf("unexpected extra stdout line (notifications must not emit): %s", extra)
	}

	tokenEnv := profile.Current.TokenEnvVar()
	for _, idKey := range []string{"1", `"req-2"`} {
		resp, ok := got[idKey]
		if !ok {
			t.Fatalf("missing JSON-RPC response for id %s; got=%v", idKey, got)
		}
		if resp.JSONRPC != "2.0" || resp.Error == nil {
			t.Fatalf("expected JSON-RPC 2.0 error for id %s, got %+v", idKey, resp)
		}
		if resp.Error.Code != mcpserver.CodeInternalError {
			t.Fatalf("id %s error code = %d, want %d", idKey, resp.Error.Code, mcpserver.CodeInternalError)
		}
		for _, want := range []string{"Hub HTTP 401", "valid bearer token required", tokenEnv, "--token"} {
			if !strings.Contains(resp.Error.Message, want) {
				t.Fatalf("id %s error message %q missing %q", idKey, resp.Error.Message, want)
			}
		}
	}
}

func TestRunStdioBridgeHTTPStatusAndJSONRPCPassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/mcp" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-r.Context().Done()
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/mcp" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/mcp" {
			raw, _ := io.ReadAll(r.Body)
			var req mcpserver.JSONRPCRequest
			_ = json.Unmarshal(raw, &req)
			switch string(req.ID) {
			case "1":
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set(mcpserver.SessionHeader, "sess-test-1")
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
			case "2":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"error":{"code":-32700,"message":"parse err"}}`))
			case "3":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("invalid session\n"))
			case "4":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"code":"FORBIDDEN","message":"route denied"}}`))
			case "5":
				w.WriteHeader(http.StatusBadGateway)
			default:
				w.WriteHeader(http.StatusAccepted)
			}
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	inPr, inPw := io.Pipe()
	outPr, outPw := io.Pipe()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	bridgeDone := make(chan error, 1)
	go func() {
		err := RunStdioBridge(ctx, StdioConfig{
			HubURL:    srv.URL,
			AutoStart: false,
			Stdin:     inPr,
			Stdout:    outPw,
			Stderr:    io.Discard,
		})
		_ = outPw.Close()
		bridgeDone <- err
	}()

	linesCh := make(chan string, 16)
	readErrCh := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(outPr)
		for sc.Scan() {
			linesCh <- sc.Text()
		}
		readErrCh <- sc.Err()
		close(linesCh)
	}()

	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":5,"method":"ping"}`,
	} {
		if _, err := io.WriteString(inPw, line+"\n"); err != nil {
			t.Fatalf("write stdin failed: %v", err)
		}
	}

	got := make(map[string]mcpserver.JSONRPCResponse)
	for len(got) < 5 {
		select {
		case line, ok := <-linesCh:
			if !ok {
				t.Fatalf("stdout closed prematurely with %d responses", len(got))
			}
			var resp mcpserver.JSONRPCResponse
			if err := json.Unmarshal([]byte(line), &resp); err != nil {
				t.Fatalf("invalid JSON line %q: %v", line, err)
			}
			got[string(resp.ID)] = resp
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for responses, got %d", len(got))
		}
	}

	_ = inPw.Close()
	if err := <-bridgeDone; err != nil {
		t.Fatalf("RunStdioBridge returned error: %v", err)
	}
	if err := <-readErrCh; err != nil {
		t.Fatalf("stdout scanner failed: %v", err)
	}

	// id 1: 200 JSON-RPC result passthrough
	if r1 := got["1"]; r1.JSONRPC != "2.0" || r1.Error != nil {
		t.Fatalf("id 1 unexpected response: %+v", r1)
	}
	// id 2: 400 valid JSON-RPC error passthrough preserves code & message
	if r2 := got["2"]; r2.Error == nil || r2.Error.Code != -32700 || r2.Error.Message != "parse err" {
		t.Fatalf("id 2 expected JSON-RPC passthrough error, got %+v", r2)
	}
	// id 3: 403 plain text wrapped
	if r3 := got["3"]; r3.Error == nil || r3.Error.Code != mcpserver.CodeInternalError || !strings.Contains(r3.Error.Message, "Hub HTTP 403: invalid session") {
		t.Fatalf("id 3 unexpected wrapped error: %+v", r3)
	}
	// id 4: 403 REST JSON error wrapped
	if r4 := got["4"]; r4.Error == nil || r4.Error.Code != mcpserver.CodeInternalError || !strings.Contains(r4.Error.Message, "Hub HTTP 403: route denied") {
		t.Fatalf("id 4 unexpected wrapped JSON error: %+v", r4)
	}
	// id 5: 502 empty body wrapped
	if r5 := got["5"]; r5.Error == nil || r5.Error.Code != mcpserver.CodeInternalError || !strings.Contains(r5.Error.Message, fmt.Sprintf("Hub HTTP %d", http.StatusBadGateway)) {
		t.Fatalf("id 5 unexpected wrapped empty error: %+v", r5)
	}
}

func TestFormatHubHTTPErrorUsesActiveProfileTokenEnv(t *testing.T) {
	orig := profile.Current
	t.Cleanup(func() {
		profile.Current = orig
	})

	profile.Current = profile.Profile{
		EnvPrefix: "CUSTOMAPP",
	}

	got := formatHubHTTPError(http.StatusUnauthorized, []byte(`{"error":{"code":"UNAUTHORIZED","message":"valid bearer token required"}}`))
	for _, want := range []string{"Hub HTTP 401: valid bearer token required", "CUSTOMAPP_TOKEN", "--token"} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatHubHTTPError() = %q, missing %q", got, want)
		}
	}
}
