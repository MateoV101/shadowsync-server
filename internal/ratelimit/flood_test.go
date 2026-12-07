package ratelimit

import (
	"strconv"
	"testing"
	"time"
)

const flood = 60000

func timeAllows(l *Limiter, prefix string) time.Duration {
	start := time.Now()
	for i := range 2000 {
		l.Allow(prefix + strconv.Itoa(i))
	}
	return time.Since(start)
}

func TestFloodStaysBoundedAndFast(t *testing.T) {
	t.Parallel()
	l := New(5, time.Hour)
	quiet := timeAllows(l, "warm-")
	for i := range flood {
		l.Allow("code:" + strconv.Itoa(i) + "@203.0.113.9")
	}
	for i := range flood {
		l.Record("fail:user-" + strconv.Itoa(i))
	}
	for i := range flood {
		l.Blocked("fail:probe-" + strconv.Itoa(i))
	}
	if n := l.Len(); n >= flood {
		t.Fatalf("limiter holds %d keys after a %d-key flood: not bounded", n, flood)
	}
	busy := timeAllows(l, "late-")
	if busy > 20*quiet+50*time.Millisecond {
		t.Fatalf("2000 calls took %v after the flood, %v before", busy, quiet)
	}
}
