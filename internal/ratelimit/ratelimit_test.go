package ratelimit

import (
	"fmt"
	"strconv"
	"testing"
	"time"
)

func TestAllowWindowAndKeys(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	l := New(2, time.Minute)
	l.now = func() time.Time { return now }

	first, second, third := l.Allow("a"), l.Allow("a"), l.Allow("a")
	if !first || !second || third {
		t.Fatal("limit of 2 not enforced")
	}
	if !l.Allow("b") {
		t.Fatal("keys not independent")
	}
	now = now.Add(61 * time.Second)
	if !l.Allow("a") {
		t.Fatal("window did not slide")
	}
	l.Reset("a")
	first, second = l.Allow("a"), l.Allow("a")
	if !first || !second {
		t.Fatal("reset failed")
	}
}

func TestEviction(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	l := New(1, time.Second)
	l.now = func() time.Time { return now }
	for i := range 10001 {
		l.Allow(fmt.Sprint(i))
	}
	now = now.Add(2 * time.Second)
	l.Allow("fresh")
	if l.Len() > 2 {
		t.Fatalf("stale keys not evicted: %d", l.Len())
	}
}

func TestBlockedRecord(t *testing.T) {
	t.Parallel()
	l := New(2, time.Minute)
	if l.Blocked("k") {
		t.Fatal("blocked before any attempt")
	}
	l.Record("k")
	l.Record("k")
	if !l.Blocked("k") {
		t.Fatal("not blocked at limit")
	}
	if l.Blocked("other") {
		t.Fatal("keys leak into each other")
	}
	l.Reset("k")
	if l.Blocked("k") {
		t.Fatal("still blocked after reset")
	}
}

func TestCapEvictsOldestFirst(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	l := New(1, time.Hour)
	l.now = func() time.Time { return now }
	l.maxKeys = 3
	for _, k := range []string{"a", "b", "c"} {
		now = now.Add(time.Second)
		l.Allow(k)
	}
	now = now.Add(time.Second)
	if l.Allow("a") {
		t.Fatal("a allowed twice")
	}
	l.Record("d")
	if l.Len() != 3 {
		t.Fatalf("len %d, want the cap of 3", l.Len())
	}
	if _, ok := l.keys["a"]; ok {
		t.Fatal("oldest key a survived")
	}
	if !l.Blocked("b") || !l.Blocked("c") || !l.Blocked("d") {
		t.Fatal("newer keys were evicted instead of the oldest")
	}
}

func TestRecordAndBlockedEvict(t *testing.T) {
	t.Parallel()
	now := time.Unix(0, 0)
	l := New(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := range 100 {
		l.Record(fmt.Sprint("user-", i))
	}
	for range 50 {
		l.Record("hot")
	}
	if got := len(entryOf(l.keys["hot"]).hits); got != 3 {
		t.Fatalf("one key keeps %d hits, want at most 3", got)
	}
	if l.Blocked("never-seen") || l.Len() != 101 {
		t.Fatalf("Blocked inserted a key: %d", l.Len())
	}
	now = now.Add(2 * time.Minute)
	if l.Blocked("hot") || l.Len() != 0 {
		t.Fatalf("Blocked left %d expired keys", l.Len())
	}
	l.Record("x")
	now = now.Add(2 * time.Minute)
	l.Record("y")
	if l.Len() != 1 {
		t.Fatalf("Record left %d keys, want 1", l.Len())
	}
}

func TestRelease(t *testing.T) {
	t.Parallel()
	l := New(2, time.Minute)
	first, second, third := l.Allow("k"), l.Allow("k"), l.Allow("k")
	if !first || !second || third {
		t.Fatal("limit of 2 not enforced")
	}
	l.Release("k")
	if !l.Allow("k") {
		t.Fatal("released attempt not given back")
	}
	l.Release("k")
	l.Release("k")
	l.Release("k")
	if l.Len() != 0 {
		t.Fatalf("empty key kept: %d", l.Len())
	}
}

func TestClientKey(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"203.0.113.9":                "203.0.113.9",
		"::ffff:203.0.113.9":         "203.0.113.9",
		"2001:db8:1:2:aaaa::1":       "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff:ffff::99": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":            "2001:db8:1:3::/64",
		"fe80::1%en0":                "fe80::/64",
		"not-an-ip":                  "not-an-ip",
	} {
		if got := ClientKey(in); got != want {
			t.Errorf("ClientKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func BenchmarkAllowUnderFlood(b *testing.B) {
	l := New(5, time.Hour)
	for i := range flood {
		l.Allow("flood-" + strconv.Itoa(i))
	}
	i := 0
	for b.Loop() {
		l.Allow("bench-" + strconv.Itoa(i))
		i++
	}
	if l.Len() > DefaultMaxKeys {
		b.Fatalf("%d keys", l.Len())
	}
}
