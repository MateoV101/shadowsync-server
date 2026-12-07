package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func (c *consoleClient) newMember(name string) *consoleClient {
	c.t.Helper()
	out := c.want(201, "POST", "users", map[string]any{"name": name})
	return signInFirstTime(c.t, c.h, name, out["temporary_password"].(string))
}

func wantLoginCode(t *testing.T, h *Harness, code string, status int, want string) {
	t.Helper()
	_, err := client.Login(ctx, h.EnrollURL, code, "")
	if client.StatusOf(err) != status || client.CodeOf(err) != want {
		t.Fatalf("login: got %d %q (%v), want %d %q", client.StatusOf(err), client.CodeOf(err), err, status, want)
	}
}

func auditCount(t *testing.T, h *Harness, action, id string, allowed bool) int {
	t.Helper()
	rows, err := h.Store.RecentAudit(ctx, 1000)
	must(t, err)
	n := 0
	for i := range rows {
		if r := &rows[i]; r.Action == action && r.Path == id && r.Allowed == allowed {
			n++
		}
	}
	return n
}

func TestEnrollCodeLoginFlow(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	alice := h.adminConsole().newMember("alice")

	out := alice.want(201, "POST", "me/enroll-codes", map[string]any{"device_name": "kali-vm"})
	code, id := out["code"].(string), out["id"].(string)
	if !strings.HasPrefix(code, "ssc_"+id+"_") || out["user"] != "alice" || out["device_name"] != "kali-vm" {
		t.Fatalf("create: %v", out)
	}
	if _, pin, _ := strings.Cut(code, "."); pin != h.Server.KeyPin() || len(pin) != 64 {
		t.Fatalf("code carries pin %q", pin)
	}
	if out["enroll_url"] != h.EnrollURL || out["command"] != "ss login "+h.EnrollURL+" "+code {
		t.Fatalf("enroll url / command: %v %v", out["enroll_url"], out["command"])
	}
	if ttl := out["ttl_seconds"].(float64); ttl != 900 {
		t.Fatalf("default ttl %v", ttl)
	}

	_, secret, _, _ := meta.ParseEnrollCode(code)
	raw := alice.raw("GET", "me/enroll-codes")
	if !strings.Contains(raw, id) || strings.Contains(raw, secret) || strings.Contains(raw, "hash") {
		t.Fatalf("pending list: %s", raw)
	}

	pin := h.Server.KeyPin()
	wantLoginCode(t, h, "ssc_garbage."+pin, 401, "enroll_code_invalid")
	wantLoginCode(t, h, "ssc_0000000000000000_"+secret+"."+pin, 401, "enroll_code_invalid")
	tampered := "ssc_" + id + "_" + strings.Repeat("a", len(secret)) + "." + pin
	wantLoginCode(t, h, tampered, 401, "enroll_code_invalid")

	if _, err := client.Login(ctx, h.EnrollURL, "ssc_"+id+"_"+secret+"."+strings.Repeat("0", 64), ""); err == nil {
		t.Fatal("wrong pin accepted")
	}

	if st, body := rawLogin(t, h, map[string]string{"key": code, "csr": "not a csr"}); st != 400 || !strings.Contains(body, "invalid_csr") {
		t.Fatalf("bad csr: %d %s", st, body)
	}

	creds, err := client.Login(ctx, h.EnrollURL, code, "")
	must(t, err)
	if creds.Operator != "alice" {
		t.Fatalf("operator %q", creds.Operator)
	}
	dev, err := client.New(h.APIURL, creds)
	must(t, err)
	_, err = dev.Me(ctx)
	must(t, err)

	wantLoginCode(t, h, code, 401, "enroll_code_used")
	if raw := alice.raw("GET", "me/enroll-codes"); raw != "[]" {
		t.Fatalf("used code still pending: %s", raw)
	}
	c, err := h.Store.EnrollCodeByID(ctx, id)
	must(t, err)
	if c.UsedAt == nil || c.UsedByDevice != creds.Device {
		t.Fatalf("code after use: %+v", c)
	}

	renewed, err := dev.Renew(ctx)
	must(t, err)
	dev2, err := client.New(h.APIURL, renewed)
	must(t, err)
	_, err = dev2.Me(ctx)
	must(t, err)

	if auditCount(t, h, "enroll_code.create", id, true) != 1 || auditCount(t, h, "enroll_code.redeem", id, true) != 1 ||
		auditCount(t, h, "enroll_code.redeem", id, false) < 2 {
		t.Fatalf("audit: %s", h.auditRows(t))
	}
	rows, _ := h.Store.RecentAudit(ctx, 1000)
	for _, r := range rows {
		if r.Action == "enroll_code.redeem" && r.Path == id && r.Allowed && (r.Device != creds.Device || r.Actor != "alice" || r.Group != "auth") {
			t.Fatalf("redeem audit row %+v", r)
		}
	}
}

func rawLogin(t *testing.T, h *Harness, body map[string]string) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := rawClient(h.CA.CertPEM).Post(h.EnrollURL+"/v1/login", "application/json", bytes.NewReader(b))
	must(t, err)
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func (c *consoleClient) raw(method, path string) string {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+"/console/api/"+path, nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		c.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
	}
	return strings.TrimSpace(string(b))
}

func TestEnrollCodeExpiryAndGC(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	con := h.adminConsole()
	con.want(400, "POST", "me/enroll-codes", map[string]any{"ttl": "25h"})
	con.want(400, "POST", "me/enroll-codes", map[string]any{"ttl": "30s"})
	con.want(400, "POST", "me/enroll-codes", map[string]any{"ttl": "soon"})
	con.want(400, "POST", "me/enroll-codes", map[string]any{"device_name": strings.Repeat("x", 65)})
	if out := con.want(201, "POST", "me/enroll-codes", map[string]any{"ttl": "24h"}); out["ttl_seconds"].(float64) != 86400 {
		t.Fatalf("24h ttl: %v", out)
	}
	out := con.want(201, "POST", "me/enroll-codes", map[string]any{"ttl": "1m"})
	code, id := out["code"].(string), out["id"].(string)
	used := con.want(201, "POST", "me/enroll-codes", map[string]any{})
	_, err := client.Login(ctx, h.EnrollURL, used["code"].(string), "")
	must(t, err)

	h.Advance(2 * time.Minute)
	wantLoginCode(t, h, code, 401, "enroll_code_expired")
	if raw := con.raw("GET", "me/enroll-codes"); strings.Contains(raw, id) {
		t.Fatalf("expired code listed: %s", raw)
	}
	con.want(404, "DELETE", "me/enroll-codes/"+id, nil)

	must(t, h.Server.GCEnrollCodes(ctx))
	must(t, h.Server.GCEnrollCodes(ctx))
	if n := auditCount(t, h, "enroll_code.expire", id, true); n != 1 {
		t.Fatalf("expire audited %d times", n)
	}
	if n := auditCount(t, h, "enroll_code.expire", used["id"].(string), true); n != 0 {
		t.Fatal("a used code was audited as expired")
	}
	if _, err := h.Store.EnrollCodeByID(ctx, id); err != nil {
		t.Fatalf("purged too early: %v", err)
	}
	h.Advance(8 * 24 * time.Hour)
	must(t, h.Server.GCEnrollCodes(ctx))
	for _, gone := range []string{id, used["id"].(string)} {
		if _, err := h.Store.EnrollCodeByID(ctx, gone); !errors.Is(err, meta.ErrNotFound) {
			t.Fatalf("code %s not purged: %v", gone, err)
		}
	}
	if auditCount(t, h, "enroll_code.create", id, true) != 1 || auditCount(t, h, "enroll_code.expire", id, true) != 1 {
		t.Fatal("GC removed audit rows")
	}
}

func TestEnrollCodeRevokedUserAndCancel(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	con := h.adminConsole()
	con.want(201, "POST", "users", map[string]any{"name": "bob"})

	out := con.want(201, "POST", "users/bob/enroll-codes", map[string]any{"device_name": "laptop"})
	if out["user"] != "bob" || out["created_by"] != "console:admin" {
		t.Fatalf("admin-created code: %v", out)
	}
	if raw := con.raw("GET", "users/bob/enroll-codes"); !strings.Contains(raw, out["id"].(string)) {
		t.Fatalf("bob's pending codes: %s", raw)
	}
	con.want(200, "DELETE", "users/bob/enroll-codes/"+out["id"].(string), nil)
	con.want(404, "DELETE", "users/bob/enroll-codes/"+out["id"].(string), nil)
	wantLoginCode(t, h, out["code"].(string), 401, "enroll_code_revoked")
	if auditCount(t, h, "enroll_code.revoke", out["id"].(string), true) != 1 {
		t.Fatalf("revoke not audited: %s", h.auditRows(t))
	}

	pending := con.want(201, "POST", "users/bob/enroll-codes", map[string]any{})
	con.want(200, "POST", "users/bob/revoke", map[string]string{})
	wantLoginCode(t, h, pending["code"].(string), 401, "enroll_code_revoked")
	con.want(409, "POST", "users/bob/enroll-codes", map[string]any{})
	if devs, _ := h.Store.Devices(ctx, "bob"); len(devs) != 0 {
		t.Fatalf("revoked user got devices: %v", devs)
	}
}

func TestEnrollCodeConcurrentRedemption(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 1000})
	code := h.adminConsole().newMember("alice").want(201, "POST", "me/enroll-codes", map[string]any{})["code"].(string)
	const n = 16
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() { _, errs[i] = client.Login(ctx, h.EnrollURL, code, "") })
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case client.CodeOf(err) != "enroll_code_used":
			t.Errorf("loser: %v (%s)", err, client.CodeOf(err))
		}
	}
	if won != 1 {
		t.Fatalf("%d redemptions won, want exactly 1", won)
	}
	if devs, _ := h.Store.Devices(ctx, "alice"); len(devs) != 1 {
		t.Fatalf("devices %v", devs)
	}
}

func TestEnrollCodeOnlyForYourself(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	con := h.adminConsole()
	alice := con.newMember("alice")
	con.want(201, "POST", "users", map[string]any{"name": "bob"})
	bobCode := con.want(201, "POST", "users/bob/enroll-codes", map[string]any{})

	alice.want(403, "POST", "users/bob/enroll-codes", map[string]any{})
	alice.want(403, "GET", "users/bob/enroll-codes", nil)
	alice.want(403, "DELETE", "users/bob/enroll-codes/"+bobCode["id"].(string), nil)
	alice.want(400, "POST", "me/enroll-codes", map[string]any{"user": "bob"})
	alice.want(404, "DELETE", "me/enroll-codes/"+bobCode["id"].(string), nil)
	if raw := con.raw("GET", "users/bob/enroll-codes"); !strings.Contains(raw, bobCode["id"].(string)) {
		t.Fatal("alice cancelled bob's code")
	}
	mine := alice.want(201, "POST", "me/enroll-codes", map[string]any{})
	if mine["user"] != "alice" {
		t.Fatalf("member code for %v", mine["user"])
	}
	creds, err := client.Login(ctx, h.EnrollURL, bobCode["code"].(string), "")
	must(t, err)
	if creds.Operator != "bob" {
		t.Fatalf("admin-issued code enrolled %q", creds.Operator)
	}
	con.want(404, "POST", "users/nobody/enroll-codes", map[string]any{})
	con.want(404, "GET", "users/nobody/enroll-codes", nil)
}

func TestEnrollCodeRateLimitPerUser(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 3})
	alice := h.adminConsole().newMember("alice")
	a := alice.want(201, "POST", "me/enroll-codes", map[string]any{})
	b := alice.want(201, "POST", "me/enroll-codes", map[string]any{})
	id, _, pin, _ := meta.ParseEnrollCode(a["code"].(string))
	wrong := "ssc_" + id + "_" + strings.Repeat("b", 32) + "." + pin
	for range 3 {
		wantLoginCode(t, h, wrong, 401, "enroll_code_invalid")
	}

	wantLoginCode(t, h, b["code"].(string), 429, "rate_limited")
}

func TestAPIKeysRefused(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	if st, body := rawLogin(t, h, map[string]string{"key": "ssk_0123456789abcdef_secret." + h.Server.KeyPin(), "csr": "x"}); st != 401 || !strings.Contains(body, "device code") {
		t.Fatalf("API key login: %d %s", st, body)
	}
	alice := signInFirstTime(t, h, "alice", h.adminConsole().want(201, "POST", "users", map[string]any{"name": "alice"})["temporary_password"].(string))
	if code, _ := alice.do("POST", "me/keys", map[string]any{"label": "new"}, nil); code != 404 && code != 405 {
		t.Fatalf("me/keys still served: %d", code)
	}
}
