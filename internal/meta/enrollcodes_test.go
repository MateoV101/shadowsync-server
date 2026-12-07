package meta

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestParseEnrollCode(t *testing.T) {
	t.Parallel()
	good := FormatEnrollCode("0123456789abcdef", strings.Repeat("a", 32), strings.Repeat("f", 64))
	if id, sec, pin, err := ParseEnrollCode("  " + good + "\n"); err != nil || id != "0123456789abcdef" || len(sec) != 32 || len(pin) != 64 {
		t.Fatalf("good code: %q %q %q %v", id, sec, pin, err)
	}
	if !IsEnrollCode(good) || IsEnrollCode("ssk_0123456789abcdef_x.y") {
		t.Fatal("IsEnrollCode")
	}
	for _, bad := range []string{
		"", "ssc_", "ssc_garbage.ff", "ssk_0123456789abcdef_" + strings.Repeat("a", 32) + ".ff",
		"ssc_0123456789abcdeg_" + strings.Repeat("a", 32) + ".ff",
		"ssc_0123456789abcdef_" + strings.Repeat("a", 31) + ".ff",
		"ssc_0123456789abcde_" + strings.Repeat("a", 32) + ".ff",
	} {
		if _, _, _, err := ParseEnrollCode(bad); !errors.Is(err, ErrCodeInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestRedeemEnrollCodeAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.EnsureOperator(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	c, secret, err := s.CreateEnrollCode(ctx, "alice", "", 0, "test")
	if err != nil {
		t.Fatal(err)
	}
	ok := func(string, string) (string, time.Time, error) { return "aa", time.Now().Add(time.Hour), nil }
	ids := 0
	newID := func() string { ids++; return "dev" + string(rune('0'+ids)) }
	boom := errors.New("bad csr")
	if _, _, err := s.RedeemEnrollCode(ctx, c.ID, secret, nil, newID, func(string, string) (string, time.Time, error) {
		return "", time.Time{}, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("issue failure: %v", err)
	}
	if got, _ := s.EnrollCodeByID(ctx, c.ID); got.UsedAt != nil {
		t.Fatal("failed redemption burned the code")
	}
	gated := errors.New("gated")
	if got, _, err := s.RedeemEnrollCode(ctx, c.ID, secret, func(string) error { return gated }, newID, ok); !errors.Is(err, gated) || got.User != "alice" {
		t.Fatalf("gate: %v %+v", err, got)
	}
	if _, dev, err := s.RedeemEnrollCode(ctx, c.ID, secret, nil, newID, ok); err != nil || dev == "" {
		t.Fatalf("redeem: %q %v", dev, err)
	}
	if _, _, err := s.RedeemEnrollCode(ctx, c.ID, secret, nil, newID, ok); !errors.Is(err, ErrCodeUsed) {
		t.Fatalf("second redemption: %v", err)
	}

	if _, _, err := s.RedeemEnrollCode(ctx, c.ID, strings.Repeat("z", 32), nil, newID, ok); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, _, err := s.RedeemEnrollCode(ctx, "0000000000000000", secret, nil, newID, ok); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("unknown id: %v", err)
	}

	if _, _, err := s.CreateEnrollCode(ctx, "nobody", "", 0, "test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	if err := s.RevokeOperator(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateEnrollCode(ctx, "alice", "", 0, "test"); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked user: %v", err)
	}
}
