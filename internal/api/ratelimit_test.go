package api

import (
	"testing"
	"time"
)

func TestComputeBackoffWithHistoryPartialWindow(t *testing.T) {
	now := time.Now()
	hist := make([]time.Time, 15)
	for i := range hist {
		hist[i] = now.Add(-time.Duration(52-i) * time.Second)
	}
	got := computeBackoffWithHistory("15:60:60", "15:60:0", hist, now)
	want := 8*time.Second + rateLimitSafety
	if got < want-10*time.Millisecond || got > want+10*time.Millisecond {
		t.Fatalf("partial window backoff = %s, want ~%s", got, want)
	}

	gotFallback := computeBackoffWithHistory("15:60:60", "15:60:0", hist[:5], now)
	if gotFallback != 60*time.Second {
		t.Fatalf("fallback backoff = %s, want 60s", gotFallback)
	}

	gotPenalty := computeBackoffWithHistory("15:60:60", "16:60:45", hist, now)
	if gotPenalty != 45*time.Second {
		t.Fatalf("active penalty backoff = %s, want 45s", gotPenalty)
	}
}
