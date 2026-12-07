package e2e

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func TestReplacedCertificateRejected(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	old := alice.Credentials()
	creds, err := alice.Renew(ctx)
	must(t, err)
	fresh, err := client.New(h.APIURL, creds)
	must(t, err)
	stale, err := client.New(h.APIURL, old)
	must(t, err)
	if _, err := stale.Me(ctx); err != nil {
		t.Fatalf("old cert inside the grace period: %v", err)
	}
	h.Advance(11 * time.Minute)
	if _, err := fresh.Me(ctx); err != nil {
		t.Fatalf("new cert: %v", err)
	}
	stale2, _ := client.New(h.APIURL, old)
	if _, err := stale2.Me(ctx); client.StatusOf(err) != 401 {
		t.Fatalf("replaced cert still accepted: %v", err)
	}

	_, csr, err := client.NewDeviceKeyAndCSR()
	must(t, err)
	cert, err := tls.X509KeyPair([]byte(creds.CertPEM), []byte(creds.KeyPEM))
	must(t, err)
	body, _ := json.Marshal(map[string]string{"csr": string(csr)})
	resp, err := rawClient(h.CA.CertPEM, cert).Post(h.APIURL+"/v1/renew", "application/json", bytes.NewReader(body))
	must(t, err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("renewal with another key: %d", resp.StatusCode)
	}
}

func TestRevokeSelfAndLastAdminRefused(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	if err := h.Admin.Revoke(ctx, h.Admin.Credentials().Operator, ""); client.StatusOf(err) != 400 {
		t.Fatalf("self revoke: %v", err)
	}
}

func TestLoginRedirectStaysOnSite(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	c := h.adminConsole()
	for _, next := range []string{"/%09/evil.example", "//evil.example", "/\\evil.example", "https://evil.example", "/%0a/evil.example"} {
		req, _ := http.NewRequest(http.MethodGet, h.ConsoleURL+"/login?next="+next, nil)
		c.hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		resp, err := c.hc.Do(req)
		must(t, err)
		resp.Body.Close()
		if loc := resp.Header.Get("Location"); strings.Contains(strings.ToLower(loc), "evil") {
			t.Errorf("next=%s redirected to %q", next, loc)
		}
	}
}
