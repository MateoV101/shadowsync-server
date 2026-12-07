package meta

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestChangesCursorAheadOfHeadIsExpired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateEngagement(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"facts/1.md", "facts/2.md", "facts/3.md"} {
		if _, err := s.Put(ctx, "acme", p, "alice", "e"+p, 1, Precondition{}, allowAll); err != nil {
			t.Fatal(err)
		}
	}
	_, cursor, _, err := s.Changes(ctx, "acme", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM changes WHERE seq>1`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE changes ALTER COLUMN seq RESTART WITH 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, "acme", "facts/new.md", "bob", "enew", 1, Precondition{}, allowAll); err != nil {
		t.Fatal(err)
	}
	if ch, next, _, err := s.Changes(ctx, "acme", cursor, 100); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("cursor %d ahead of the restored head: %d changes, next %d, err %v; want ErrCursorExpired", cursor, len(ch), next, err)
	}
}

func TestPruneHistoryDropsOldChangesAndVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now()
	old := now.Add(-100 * 24 * time.Hour)
	at := func(when time.Time) { s.SetClock(func() time.Time { return when }) }
	for _, e := range []string{"acme", "quiet"} {
		if err := s.CreateEngagement(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	put := func(eng, path, etag string) {
		t.Helper()
		if _, err := s.Put(ctx, eng, path, "alice", etag, 1, Precondition{}, allowAll); err != nil {
			t.Fatal(err)
		}
	}
	at(old)
	put("acme", "a.md", "e1")
	put("acme", "a.md", "e2")
	put("acme", "b.md", "e3")
	if _, err := s.Delete(ctx, "acme", "b.md", "alice", Precondition{}, allowAll); err != nil {
		t.Fatal(err)
	}
	put("quiet", "q.md", "q1")
	put("quiet", "q.md", "q2")
	at(now)
	put("acme", "a.md", "e4")
	put("acme", "c.md", "e5")
	_, cursor, _, err := s.Changes(ctx, "acme", 0, 100)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.PruneHistory(ctx, now.Add(-90*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := s.Changes(ctx, "acme", 0, 100); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("cursor older than the pruned history: %v", err)
	}
	if _, _, _, err := s.Changes(ctx, "quiet", 0, 100); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("quiet engagement: %v", err)
	}
	if ch, next, _, err := s.Changes(ctx, "acme", cursor, 100); err != nil || len(ch) != 0 || next != cursor {
		t.Fatalf("an up-to-date cursor: %v next %d err %v", ch, next, err)
	}
	files, head, err := s.Snapshot(ctx, "acme")
	if err != nil || len(files) != 2 {
		t.Fatalf("snapshot %v %v", files, err)
	}
	ch, _, _, err := s.Changes(ctx, "acme", head-2, 100)
	if err != nil || len(ch) != 2 {
		t.Fatalf("recent changes kept: %v %v", ch, err)
	}
	if _, qhead, err := s.Snapshot(ctx, "quiet"); err != nil {
		t.Fatal(err)
	} else if ch, _, _, err := s.Changes(ctx, "quiet", qhead, 100); err != nil || len(ch) != 0 {
		t.Fatalf("resync cursor of a fully pruned engagement: %v %v", ch, err)
	}
	v, err := s.Versions(ctx, "acme", []string{"a.md", "b.md", "c.md"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a.md", "b.md", "c.md"} {
		sort.Strings(v[p])
	}
	if got := fmt.Sprint(v["a.md"], v["b.md"], v["c.md"]); got != "[e4] [e3] [e5]" {
		t.Fatalf("versions after pruning: %s", got)
	}
	if q, _ := s.Versions(ctx, "quiet", []string{"q.md"}); fmt.Sprint(q["q.md"]) != "[q2]" {
		t.Fatalf("quiet versions: %v", q)
	}
}

func TestPruneSessionsDeletesExpiredOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateConsoleUser(ctx, "admin", "x", false); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := SessionPolicy{Idle: 30 * time.Minute, Absolute: 12 * time.Hour}
	for _, ago := range []time.Duration{13 * time.Hour, time.Hour, time.Minute} {
		s.SetClock(func() time.Time { return now.Add(-ago) })
		if _, err := s.CreateSession(ctx, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	s.SetClock(func() time.Time { return now })
	if err := s.PruneSessions(ctx, p); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_sessions`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d sessions left, %v; want the one live session", n, err)
	}
}
