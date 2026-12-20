package main

import (
	"strings"
	"testing"
)

func TestWorkRecoveryInterval(t *testing.T) {
	for _, value := range []string{"-1s", "1s", "14s", "61m"} {
		err := runServe([]string{"--addr", "invalid", "--work-recovery", value})
		if err == nil || !strings.Contains(err.Error(), "--work-recovery") {
			t.Fatalf("accepted invalid interval %s", value)
		}
	}
	for _, value := range []string{"0", "15s", "60s", "1h"} {
		err := runServe([]string{"--addr", "invalid", "--work-recovery", value})
		if err == nil || !strings.Contains(err.Error(), "invalid --addr") {
			t.Fatalf("unexpected interval check: %v", err)
		}
	}
}
