package app

import (
	"fmt"
	"testing"
	"time"
)

func TestThrottlePurge(t *testing.T) {
	th := newThrottle(5, 15*time.Minute)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 100 {
		th.fail(fmt.Sprint("old", i), now)
	}
	now = now.Add(16 * time.Minute)
	th.fail("fresh", now)
	th.purge(now)
	if len(th.fails) != 1 || len(th.fails["fresh"]) != 1 {
		t.Fatalf("only the fresh key must stay: %d keys", len(th.fails))
	}
}
