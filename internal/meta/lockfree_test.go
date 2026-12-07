package meta

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func holdWriteLock(t *testing.T, s *Store) {
	t.Helper()
	locked, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.tx(context.Background(), func(*Tx) error {
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	t.Cleanup(func() {
		close(release)
		<-done
	})
}

func within(t *testing.T, what string, f func() error) error {
	t.Helper()
	ch := make(chan error, 1)
	go func() { ch <- f() }()
	select {
	case err := <-ch:
		return err
	case <-time.After(3 * time.Second):
		t.Fatalf("%s waited for the write lock", what)
		return nil
	}
}

func TestUnauthenticatedPathsSkipWriteLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SetSetupCode(ctx, "AAAA-BBBB-CCCC-DDDD"); err != nil {
		t.Fatal(err)
	}
	holdWriteLock(t, s)

	if err := within(t, "audit", func() error {
		return s.Audit(ctx, AuditEntry{Action: "console-login", Path: "x", Reason: "bad credentials"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := within(t, "session", func() error {
		_, err := s.Session(ctx, "not-a-session", SessionPolicy{Idle: time.Hour, Absolute: time.Hour})
		return err
	}); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("unknown session: %v", err)
	}
	if err := within(t, "redeem", func() error {
		_, _, err := s.RedeemEnrollCode(ctx, "0123456789abcdef", strings.Repeat("a", 32), nil, func() string { return "d" }, nil)
		return err
	}); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("unknown code: %v", err)
	}
	if err := within(t, "setup", func() error {
		return s.CompleteSetup(ctx, "WRONG-CODE", "admin", "x")
	}); !errors.Is(err, ErrSetupCode) {
		t.Fatalf("wrong setup code: %v", err)
	}
}

func TestAuditClipsLongFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	long := strings.Repeat("é", 40<<10)
	if err := s.Audit(ctx, AuditEntry{Actor: long, Device: long, Action: "put", Eng: long, Path: long, Reason: long}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.RecentAudit(ctx, 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v %v", rows, err)
	}
	r := rows[0]
	for name, v := range map[string]string{"actor": r.Actor, "device": r.Device, "eng": r.Eng} {
		if len(v) > maxAuditShort || !utf8.ValidString(v) {
			t.Errorf("%s: %d bytes", name, len(v))
		}
	}
	for name, v := range map[string]string{"path": r.Path, "reason": r.Reason} {
		if len(v) > maxAuditLong || !utf8.ValidString(v) {
			t.Errorf("%s: %d bytes", name, len(v))
		}
	}
}

func TestClip(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"alice", 64, "alice"},
		{strings.Repeat("a", 100), 64, strings.Repeat("a", 64)},
		{"ab" + "é", 3, "ab"},
		{"a\xffb", 64, "a�b"},
	} {
		if got := Clip(c.in, c.n); got != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestFeedReadsDoNotWaitForWriteLock(t *testing.T) {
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
	if _, err := s.Put(ctx, "acme", "a.md", "alice", "e1", 1, Precondition{}, allowAll); err != nil {
		t.Fatal(err)
	}
	holdWriteLock(t, s)

	if err := within(t, "changes", func() error {
		ch, _, _, err := s.Changes(ctx, "acme", 0, 100)
		if err == nil && len(ch) != 1 {
			err = errors.New("missing change")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := within(t, "snapshot", func() error {
		_, _, err := s.Snapshot(ctx, "acme")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := within(t, "versions", func() error {
		_, err := s.Versions(ctx, "acme", []string{"a.md"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := within(t, "teams", func() error {
		_, err := s.ListTeams(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
