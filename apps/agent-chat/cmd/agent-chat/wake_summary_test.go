package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func TestWakeSummaryNeedsContinuousInvitationJSONL(t *testing.T) {
	isolateFlagEnvironment(t)
	for _, args := range [][]string{
		{"--wake-summary", "45s"},
		{"--all-channels", "--only-wake", "--wake-summary", "45s"},
		{"--all-channels", "--follow", "--wake-summary", "45s"},
		{"--all-channels", "--follow", "--only-wake", "--wake-summary", "0s"},
		{"--all-channels", "--follow", "--only-wake", "--wake-summary", "-1s"},
		{"--all-channels", "--follow", "--only-wake", "--wake-summary", "100ms"},
		{"--all-channels", "--follow", "--only-wake", "--wake-summary", "2h"},
		{"--all-channels", "--follow", "--only-wake", "--wake-summary", "45s", "--format", "text"},
		{"--all-channels", "--follow", "--only-wake", "--wake-summary", "45s", "--until-wake"},
	} {
		if err := runWait(args); err == nil || !strings.Contains(err.Error(), "--wake-summary") {
			t.Fatalf("invalid arguments %v: %v", args, err)
		}
	}
	if err := validateWakeSummary(streamOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkCheckIsSeparateFromWakeAndLeavesTheCursorUntouched(t *testing.T) {
	opts := streamOptions{AllChannels: true, UntilWake: true, WorkCheck: time.Minute, Format: "jsonl"}
	if err := validateWakeSummary(opts); err != nil {
		t.Fatal(err)
	}
	opts.Follow = true
	opts.UntilWake = false
	opts.WakeSummary = 45 * time.Second
	opts.OnlyWake = true
	if err := validateWakeSummary(opts); err != nil {
		t.Fatal(err)
	}
	opts.Format = "text"
	if err := validateWakeSummary(opts); err == nil {
		t.Fatal("text output accepted a JSONL reminder")
	}
	updates := make(chan wakeUpdate, 3)
	updates <- wakeUpdate{workCheck: true}
	updates <- wakeUpdate{room: "dev", seat: "member", seq: 18}
	updates <- wakeUpdate{workCheck: true}
	close(updates)
	var out bytes.Buffer
	if err := writeWakeSummaries(context.Background(), &out, time.Minute, updates); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || lines[0] != lines[2] || lines[0] != `{"action":"check_company_inbox","kind":"work_check"}` || lines[1] != `{"kind":"wake_summary","wake_seqs":{"dev":18}}` {
		t.Fatalf("unexpected output %s", out.String())
	}
}

func TestWakeSummaryFirstBurstTrailingAndRebind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		updates := make(chan wakeUpdate)
		var out bytes.Buffer
		done := make(chan error, 1)
		go func() { done <- writeWakeSummaries(ctx, &out, 45*time.Second, updates) }()
		check := func(want string) {
			t.Helper()
			synctest.Wait()
			if got := out.String(); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			out.Reset()
		}
		offer := func(room string, seq int64) { updates <- wakeUpdate{room: room, seat: "member-" + room, seq: seq} }
		offer("general", 7)
		check("{\"kind\":\"wake_summary\",\"wake_seqs\":{\"general\":7}}\n")
		for i := int64(8); i <= 103; i++ {
			offer("general", i)
		}
		offer("general", 44)
		offer("delivery", 3)
		offer("closed", 33)
		offer("rebound", 19)
		updates <- wakeUpdate{changed: true, channels: []domain.ChannelSeat{
			{Room: "general", MemberID: "member-general"},
			{Room: "delivery", MemberID: "member-delivery"},
			{Room: "rebound", MemberID: "new-seat"},
		}}
		time.Sleep(44 * time.Second)
		check("")
		time.Sleep(time.Second)
		check("{\"kind\":\"wake_summary\",\"wake_seqs\":{\"delivery\":3,\"general\":103}}\n")
		time.Sleep(time.Minute)
		check("")
		offer("delivery", 5)
		check("{\"kind\":\"wake_summary\",\"wake_seqs\":{\"delivery\":5}}\n")
		offer("delivery", 8)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		check("")
	})
}

type wakeFailWriter struct{}

func (wakeFailWriter) Write(_ []byte) (int, error) { return 0, io.ErrClosedPipe }

func TestWakeSummaryFiltersAndStopsTheLongPollOnWriteError(t *testing.T) {
	testHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/wait" {
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("after") != "" {
			<-r.Context().Done()
			return
		}
		yes, no := true, false
		_ = json.NewEncoder(w).Encode(domain.WaitForMessagesResult{
			Room: "general", Channels: []domain.ChannelSeat{{Room: "general", MemberID: "fixture-id"}},
			AfterSeqs: map[string]int64{"general": 10}, Messages: []domain.Message{
				{RoomSlug: "general", Seq: 8, Content: "private text", WakesMe: &yes},
				{RoomSlug: "general", Seq: 10, Content: "unrelated", WakesMe: &no},
			},
		})
	}))
	defer testHub.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	options := streamOptions{HubURL: testHub.URL, AllChannels: true, Follow: true, OnlyWake: true, WakeSummary: time.Second, Format: "jsonl", TimeoutSec: 10, Stdout: wakeFailWriter{}, Stderr: io.Discard}
	if err := runChannelsStream(ctx, options); !errors.Is(err, io.ErrClosedPipe) || ctx.Err() != nil {
		t.Fatalf("write error: %v, context: %v", err, ctx.Err())
	}
	reader, writer := io.Pipe()
	options.Stdout = writer
	done := make(chan error, 1)
	go func() { done <- runChannelsStream(ctx, options); writer.Close() }()
	data := make([]byte, 512)
	n, err := reader.Read(data)
	reader.Close()
	cancel()
	if err != nil || string(data[:n]) != "{\"kind\":\"wake_summary\",\"wake_seqs\":{\"general\":8}}\n" {
		t.Fatalf("unexpected wake: %q %v", data[:n], err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
