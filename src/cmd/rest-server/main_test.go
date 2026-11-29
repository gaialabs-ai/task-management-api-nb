package main

import (
	"testing"
	"time"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/notify"
)

func TestDrainTimeout(t *testing.T) {
	def := notify.DefaultConfig()
	defWant := def.Budget()
	if defWant > maxDrainTimeout {
		defWant = maxDrainTimeout
	}
	tests := []struct {
		name string
		cfg  notify.Config
		want time.Duration
	}{
		{"below cap", notify.Config{MaxAttempts: 1, Timeout: 5 * time.Second}, 5 * time.Second},
		{"at cap", notify.Config{MaxAttempts: 1, Timeout: 30 * time.Second}, 30 * time.Second},
		{"above cap", notify.Config{MaxAttempts: 3, Timeout: 10 * time.Second, MaxBackoff: 5 * time.Second}, 30 * time.Second},
		{"zero attempts treated as one", notify.Config{MaxAttempts: 0, Timeout: 2 * time.Second}, 2 * time.Second},
		{"default config", def, defWant},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := drainTimeout(tc.cfg); got != tc.want {
				t.Errorf("drainTimeout() = %s, want %s", got, tc.want)
			}
		})
	}
}
