package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

type wakeUpdate struct {
	room, seat string
	seq        int64
	changed    bool
	workCheck  bool
	channels   []domain.ChannelSeat
}

func emitWorkCheck(out io.Writer) error {
	return json.NewEncoder(out).Encode(map[string]string{"kind": "work_check", "action": "check_company_inbox"})
}

func validateWakeSummary(opts streamOptions) error {
	if opts.WorkCheck != 0 && (opts.WorkCheck < time.Second || opts.WorkCheck > time.Hour || !opts.AllChannels ||
		(!opts.Follow && !opts.UntilWake) || (opts.Format != "" && opts.Format != "jsonl") || (!opts.Follow && opts.Format == "")) {
		return fmt.Errorf("--work-check requires 1s to 1h, --all-channels, --follow or --until-wake and JSONL output")
	}
	if opts.WakeSummary == 0 {
		return nil
	}
	if opts.WakeSummary < time.Second || opts.WakeSummary > time.Hour {
		return fmt.Errorf("--wake-summary requires a duration between 1s and 1h")
	}
	if !opts.AllChannels || !opts.Follow || !opts.OnlyWake || opts.UntilWake || (opts.Format != "" && opts.Format != "jsonl") {
		return fmt.Errorf("--wake-summary requires --all-channels --follow --only-wake and JSONL output without --until-wake")
	}
	return nil
}

func runChannelsStream(ctx context.Context, opts streamOptions) error {
	if opts.WakeSummary == 0 {
		return pollChannels(ctx, opts, nil)
	}
	if err := validateWakeSummary(opts); err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	updates := make(chan wakeUpdate)
	done := make(chan error, 1)
	go func() {
		err := pollChannels(ctx, opts, updates)
		done <- err
		stop()
	}()
	err := writeWakeSummaries(ctx, opts.Stdout, opts.WakeSummary, updates)
	stop()
	pollErr := <-done
	if err != nil {
		return err
	}
	return pollErr
}

// A wake is a hint to reconcile from the channel's saved read position.
// Hints never advance a read cursor or carry chat text or member identifiers.
func writeWakeSummaries(ctx context.Context, out io.Writer, interval time.Duration, updates <-chan wakeUpdate) error {
	pending := make(map[string]wakeUpdate)
	enc := json.NewEncoder(out)
	timer := time.NewTimer(interval)
	defer timer.Stop()
	timer.Stop()
	var tick <-chan time.Time
	emit := func() error {
		if len(pending) == 0 {
			return nil
		}
		latest := make(map[string]int64, len(pending))
		for room, hint := range pending {
			latest[room] = hint.seq
		}
		if err := enc.Encode(struct {
			Kind   string           `json:"kind"`
			Latest map[string]int64 `json:"wake_seqs"`
		}{"wake_summary", latest}); err != nil {
			return err
		}
		clear(pending)
		timer.Reset(interval)
		tick = timer.C
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick:
			tick = nil
			if ctx.Err() != nil {
				return nil
			}
			if err := emit(); err != nil {
				return err
			}
		case u, ok := <-updates:
			if !ok || ctx.Err() != nil {
				return nil
			}
			if u.workCheck {
				if err := emitWorkCheck(out); err != nil {
					return err
				}
				continue
			}
			if u.changed {
				keep := make(map[string]bool)
				for _, seat := range u.channels {
					if p, exists := pending[seat.Room]; exists && seat.MemberID == p.seat {
						keep[seat.Room] = true
					}
				}
				for room := range pending {
					if !keep[room] {
						delete(pending, room)
					}
				}
				continue
			}
			if u.room == "" || u.seat == "" || u.seq <= 0 {
				continue
			}
			if p := pending[u.room]; u.seat != p.seat || u.seq > p.seq {
				pending[u.room] = u
			}
			if tick == nil {
				if err := emit(); err != nil {
					return err
				}
			}
		}
	}
}
