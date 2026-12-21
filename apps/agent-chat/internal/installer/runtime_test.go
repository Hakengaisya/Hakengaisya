package installer

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestPrivateRuntimeVersionResponse(t *testing.T) {
	for _, tc := range []struct{ value, problem string }{
		{"24.13.0\r\n", ""}, {"24.24.1", ""}, {"24.12.99", "needs Node"}, {"25.0.0", "needs Node"}, {"22.20.0", "needs Node"},
		{"24.13", "invalid"}, {"24.13.0-beta", "invalid"}, {"24.013.0", "invalid"}, {"24.13.0\nsecret", "invalid"}, {"24.13.+0", "invalid"},
		{"v24.14.0", "invalid"}, {"24.14.1.1", "invalid"}, {"24.14.4294967296", "invalid"}, {"", "invalid"},
	} {
		calls := 0
		err := verifyPrivateNode(func(context.Context) ([]byte, error) { calls++; return []byte(tc.value), nil }, time.Second)
		if calls != 1 || (err == nil) != (tc.problem == "") || err != nil && (!strings.Contains(err.Error(), tc.problem) || strings.Contains(err.Error(), "secret")) {
			t.Errorf("response %q: %v after %d calls", tc.value, err, calls)
		}
	}
}

func TestPrivateRuntimeProcessFailure(t *testing.T) {
	errProbe := errors.New("exit status 1")
	for _, tc := range []struct {
		name          string
		first, second error
		wantCalls     int
	}{
		{"brief failure", errProbe, nil, 2},
		{"persistent failure", errProbe, errProbe, 2},
		{"missing", os.ErrNotExist, os.ErrNotExist, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := verifyPrivateNode(func(context.Context) ([]byte, error) {
				calls++
				if calls == 1 {
					return nil, tc.first
				}
				return []byte("24.13.0"), tc.second
			}, 2*time.Second)
			if !errors.Is(err, tc.second) || calls != tc.wantCalls || err != nil && strings.Contains(err.Error(), "needs Node") {
				t.Fatalf("process error: %v after %d calls", err, calls)
			}
		})
	}
}

func TestPrivateRuntimeColdStartBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := time.Now()
		err := verifyPrivateNode(func(ctx context.Context) ([]byte, error) {
			time.Sleep(10 * time.Second)
			return []byte("24.13.0"), ctx.Err()
		}, privateNodeTimeout)
		if err != nil || time.Since(started) != 10*time.Second {
			t.Fatalf("slow valid runtime: %v", err)
		}
		started = time.Now()
		calls := 0
		err = verifyPrivateNode(func(ctx context.Context) ([]byte, error) {
			calls++
			if calls == 1 {
				time.Sleep(9 * time.Second)
				return nil, errors.New("temporary startup failure")
			}
			<-ctx.Done()
			return []byte("24.13.0"), nil
		}, privateNodeTimeout)
		if err == nil || !strings.Contains(err.Error(), "timed out") || calls != 2 || time.Since(started) != 20*time.Second {
			t.Fatalf("probe budget restarted: %v after %v (%d calls)", err, time.Since(started), calls)
		}
	})
}

func TestPrivateRuntimeDeadline(t *testing.T) {
	for _, block := range []bool{true, false} {
		calls := 0
		err := verifyPrivateNode(func(ctx context.Context) ([]byte, error) {
			calls++
			if block {
				<-ctx.Done()
			}
			return nil, errors.New("exit status 1")
		}, 10*time.Millisecond)
		if calls != 1 || err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("deadline: %v, calls %d", err, calls)
		}
	}
}
