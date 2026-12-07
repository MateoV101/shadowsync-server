package e2e

import (
	"strings"
	"testing"
)

func TestRefusedEnrollmentsAuditedOnce(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 2})
	limited := 0
	for range 30 {
		if st, _ := rawLogin(t, h, map[string]string{"key": "ssc_not-a-code", "csr": "x"}); st == 429 {
			limited++
		}
	}
	if limited < 20 {
		t.Fatalf("only %d of 30 attempts were rate limited", limited)
	}
	rows, err := h.Store.RecentAudit(ctx, 1000)
	must(t, err)
	logged := 0
	for _, r := range rows {
		if r.Action == "enroll_code.redeem" && strings.HasPrefix(r.Reason, "rate limited") {
			logged++
		}
	}
	if logged != 1 {
		t.Fatalf("%d audit rows for %d refused attempts, want 1", logged, limited)
	}
}

func TestOversizedEnrollmentRejected(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	st, body := rawLogin(t, h, map[string]string{"key": "ssc_" + strings.Repeat("a", 64<<10), "csr": "x"})
	if st != 413 || !strings.Contains(body, "request_too_large") {
		t.Fatalf("got %d %s", st, body)
	}
	rows, err := h.Store.RecentAudit(ctx, 100)
	must(t, err)
	for _, r := range rows {
		if !r.Allowed {
			t.Fatalf("oversized request audited: %+v", r)
		}
	}
}

func TestRevokedDeviceAuditedOncePerWindow(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	bob := h.Device("bob", false)
	dev := bob.Credentials().Device
	must(t, h.Admin.Revoke(ctx, "bob", dev))
	for range 25 {
		_, err := bob.Me(ctx)
		wantStatus(t, err, 401, "revoked device")
	}
	rows, err := h.Store.RecentAudit(ctx, 1000)
	must(t, err)
	logged := 0
	for _, r := range rows {
		if r.Action == "auth" && r.Device == dev {
			logged++
			if !strings.HasPrefix(r.Reason, "identity revoked from ") || r.Allowed {
				t.Fatalf("audit row: %+v", r)
			}
		}
	}
	if logged != 1 {
		t.Fatalf("%d audit rows for 25 requests from a revoked device, want 1", logged)
	}
}
