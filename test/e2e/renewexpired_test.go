package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

const day = 24 * time.Hour

func renewExpiredRaw(t *testing.T, h *Harness, body any) (int, map[string]string) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := rawClient(h.CA.CertPEM).Post(h.EnrollURL+"/v1/renew-expired", "application/json", bytes.NewReader(b))
	must(t, err)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]string{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("renew-expired: %d %s", resp.StatusCode, raw)
	}
	return resp.StatusCode, out
}

func renewExpired(t *testing.T, h *Harness, creds client.Credentials, keyPEM string) (int, map[string]string) {
	t.Helper()
	csr, err := pki.CSRForKey([]byte(keyPEM))
	must(t, err)
	return renewExpiredRaw(t, h, map[string]string{"cert": creds.CertPEM, "csr": string(csr)})
}

func wantRenewExpired(t *testing.T, h *Harness, creds client.Credentials, keyPEM string, status int, code string) {
	t.Helper()
	st, out := renewExpired(t, h, creds, keyPEM)
	if st != status || out["code"] != code || out["error"] == "" {
		t.Fatalf("renew-expired %s: got %d %v, want %d %q", creds.Device, st, out, status, code)
	}
}

func mustRenewExpired(t *testing.T, h *Harness, creds client.Credentials) client.Credentials {
	t.Helper()
	st, out := renewExpired(t, h, creds, creds.KeyPEM)
	if st != 200 || out["operator"] != creds.Operator || out["device"] != creds.Device || out["ca"] != string(h.CA.CertPEM) {
		t.Fatalf("renew-expired %s: %d %v", creds.Device, st, out)
	}
	n := creds
	n.CertPEM = out["cert"]
	return n
}

func (h *Harness) joinUser(op string) client.Credentials {
	h.t.Helper()
	return h.Device(op, false).Credentials()
}

func me(t *testing.T, h *Harness, creds client.Credentials) error {
	t.Helper()
	c, err := client.New(h.APIURL, creds)
	must(t, err)
	_, err = c.Me(ctx)
	return err
}

func TestRenewExpired(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	bob := h.joinUser("bob")
	carol := h.joinUser("carol")
	dave := h.joinUser("dave")
	erin := h.joinUser("erin")

	wantRenewExpired(t, h, bob, bob.KeyPEM, 409, "cert_not_expired")

	cc, err := client.New(h.APIURL, carol)
	must(t, err)
	_, err = cc.Renew(ctx)
	must(t, err)
	must(t, h.Store.RevokeDevice(ctx, "dave", dave.Device))
	must(t, h.Store.RevokeOperator(ctx, "erin"))

	h.Advance(8 * day)

	otherKey, _, err := pki.NewDeviceKeyAndCSR()
	must(t, err)
	wantRenewExpired(t, h, bob, string(otherKey), 401, "invalid_csr")

	other, _, err := pki.NewCA("other")
	must(t, err)
	csr, err := pki.CSRForKey([]byte(bob.KeyPEM))
	must(t, err)
	forged, _, err := other.IssueClient(csr, "bob", bob.Device, -time.Minute)
	must(t, err)
	forgedCreds := bob
	forgedCreds.CertPEM = string(forged)
	wantRenewExpired(t, h, forgedCreds, bob.KeyPEM, 401, "invalid_cert")

	srv, _, err := h.CA.IssueServer([]string{"localhost"})
	must(t, err)
	srvCreds := bob
	srvCreds.CertPEM = string(srv)
	wantRenewExpired(t, h, srvCreds, bob.KeyPEM, 401, "invalid_cert")
	if st, out := renewExpiredRaw(t, h, map[string]string{"cert": "garbage", "csr": string(csr)}); st != 401 || out["code"] != "invalid_cert" {
		t.Fatalf("garbage cert: %d %v", st, out)
	}
	if st, out := renewExpiredRaw(t, h, map[string]string{"cert": bob.CertPEM, "csr": "garbage"}); st != 400 || out["code"] != "invalid_csr" {
		t.Fatalf("garbage csr: %d %v", st, out)
	}
	if st, out := renewExpiredRaw(t, h, map[string]string{"cert": bob.CertPEM, "csr": string(csr), "device": "x"}); st != 400 || out["code"] != "invalid_request" {
		t.Fatalf("unknown field: %d %v", st, out)
	}

	wantRenewExpired(t, h, carol, carol.KeyPEM, 401, "cert_replaced")
	wantRenewExpired(t, h, dave, dave.KeyPEM, 401, "device_revoked")
	wantRenewExpired(t, h, erin, erin.KeyPEM, 401, "device_revoked")

	bob2 := mustRenewExpired(t, h, bob)
	must(t, me(t, h, bob2))

	bob3 := mustRenewExpired(t, h, bob)
	wantRenewExpired(t, h, bob, bob.KeyPEM, 401, "cert_replaced")

	h.Advance(meta.RenewGrace + time.Minute)
	wantStatus(t, me(t, h, bob), 401, "old cert on mTLS")
	wantStatus(t, me(t, h, bob2), 401, "replaced cert on mTLS")
	must(t, me(t, h, bob3))
	wantRenewExpired(t, h, bob2, bob2.KeyPEM, 401, "cert_replaced")

	rows, err := h.Store.RecentAudit(ctx, 1000)
	must(t, err)
	var ok, denied int
	deniedDev := map[string]bool{}
	for _, r := range rows {
		if r.Action != "device.renew_expired" {
			continue
		}
		switch {
		case r.Allowed && r.Device == bob.Device && r.Actor == "bob":
			ok++
		case r.Allowed:
			t.Fatalf("unexpected successful renewal: %+v", r)
		default:
			denied++
			deniedDev[r.Device] = true
		}
	}
	if ok != 2 || !deniedDev[carol.Device] || !deniedDev[dave.Device] || !deniedDev[erin.Device] || !deniedDev[bob.Device] || !deniedDev[""] {
		t.Fatalf("audit: %d allowed, %d denied %v", ok, denied, deniedDev)
	}
}

func TestRenewExpiredWindow(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	a := h.joinUser("alice")
	b := h.joinUser("bob")
	h.Advance(pki.DefaultClientTTL + 119*day)
	a2 := mustRenewExpired(t, h, a)
	must(t, me(t, h, a2))
	h.Advance(2 * day)
	wantRenewExpired(t, h, b, b.KeyPEM, 401, "renew_window_passed")
}

func TestRenewExpiredDisabled(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100, ExpiredRenewGrace: -1})
	a := h.joinUser("alice")
	h.Advance(8 * day)
	wantRenewExpired(t, h, a, a.KeyPEM, 401, "renew_window_passed")
}

func TestRenewExpiredRateLimit(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 3})
	a := h.joinUser("alice")
	for range 3 {
		wantRenewExpired(t, h, a, a.KeyPEM, 409, "cert_not_expired")
	}
	wantRenewExpired(t, h, a, a.KeyPEM, 429, "rate_limited")
}
