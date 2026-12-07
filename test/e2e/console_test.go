package e2e

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/console"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

type consoleClient struct {
	t      *testing.T
	h      *Harness
	base   string
	hc     *http.Client
	origin string
}

func (h *Harness) consoleClient() *consoleClient {
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: x509Pool(h.CA.CertPEM)},
	}}
	return &consoleClient{t: h.t, h: h, base: h.ConsoleURL, hc: hc, origin: h.ConsoleURL}
}

func (c *consoleClient) do(method, path string, body any, hdr map[string]string) (int, map[string]any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+"/console/api/"+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(raw) > 0 && raw[0] == '{' {
		_ = json.Unmarshal(raw, &out)
	} else if len(raw) > 0 {
		out["_raw"] = string(raw)
	}
	return resp.StatusCode, out
}

func (c *consoleClient) want(code int, method, path string, body any) map[string]any {
	c.t.Helper()
	got, out := c.do(method, path, body, nil)
	if got != code {
		c.t.Fatalf("%s %s: status %d (%v), want %d", method, path, got, out, code)
	}
	return out
}

func (c *consoleClient) login(user, pw string) (int, map[string]any) {
	return c.do("POST", "login", map[string]string{"username": user, "password": pw}, nil)
}

const newPW = "correct horse battery staple"

func (h *Harness) adminConsole() *consoleClient {
	c := h.consoleClient()
	code, out := c.do("POST", "setup", map[string]string{"code": h.SetupCode, "username": "admin", "password": newPW}, nil)
	switch code {
	case 201:
		return c
	case 409:
		if code, out := c.login("admin", newPW); code != 200 {
			h.t.Fatalf("admin login: %d %v", code, out)
		}
		return c
	}
	h.t.Fatalf("setup: %d %v", code, out)
	return nil
}

func (c *consoleClient) issueCode(op string) string {
	c.t.Helper()
	if op != "admin" {
		code, out := c.do("POST", "users", map[string]any{"name": op}, nil)
		if code == 409 {
			out = c.want(200, "POST", "users/"+op+"/reset", map[string]any{})
		} else if code != 201 {
			c.t.Fatalf("create user %s: %d %v", op, code, out)
		}
		signInFirstTime(c.t, c.h, op, out["temporary_password"].(string))
	}
	return c.h.DeviceCode(op)
}

func signInFirstTime(t *testing.T, h *Harness, name, tmp string) *consoleClient {
	t.Helper()
	u := h.consoleClient()
	if code, out := u.login(name, tmp); code != 200 {
		t.Fatalf("%s first sign-in: %d %v", name, code, out)
	}
	own := name + "-own-long-password"
	u.want(200, "POST", "password", map[string]string{"current": tmp, "new": own})
	if code, out := u.login(name, own); code != 200 {
		t.Fatalf("%s sign-in: %d %v", name, code, out)
	}
	return u
}

func loginCode(t *testing.T, h *Harness, code, device string) *client.Client {
	t.Helper()
	creds, err := client.Login(ctx, h.EnrollURL, code, device)
	if err != nil {
		t.Fatalf("device code login: %v", err)
	}
	c, err := client.New(h.APIURL, creds)
	must(t, err)
	return c
}

func TestConsoleSetupAndForcedPasswordChange(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	if h.SetupCode == "" {
		t.Fatal("no setup code generated")
	}
	b, err := os.ReadFile(h.Dir.SetupCode())
	must(t, err)
	if strings.TrimSpace(string(b)) != h.SetupCode {
		t.Fatal("setup code file mismatch")
	}
	if fi, _ := os.Stat(h.Dir.SetupCode()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("setup code file mode %v", fi.Mode().Perm())
	}

	c := h.consoleClient()
	if out := c.want(200, "GET", "setup", nil); out["needed"] != true {
		t.Fatalf("setup status: %v", out)
	}

	if code, _ := c.login("admin", "anything"); code != 401 {
		t.Fatalf("login before setup: %d", code)
	}
	c.want(401, "POST", "setup", map[string]string{"code": "AAAA-BBBB-CCCC-DDDD", "username": "admin", "password": newPW})
	c.want(400, "POST", "setup", map[string]string{"code": h.SetupCode, "username": "admin", "password": "short"})
	c.want(400, "POST", "setup", map[string]string{"code": h.SetupCode, "username": "Bad Name", "password": newPW})

	out := c.want(201, "POST", "setup", map[string]string{"code": h.SetupCode, "username": "root-admin", "password": newPW})
	if out["admin"] != true {
		t.Fatalf("setup result: %v", out)
	}
	if me := c.want(200, "GET", "me", nil); me["username"] != "root-admin" || me["admin"] != true || me["must_change"] != false {
		t.Fatalf("me after setup: %v", me)
	}
	c.want(200, "GET", "users", nil)

	h.consoleClient().want(409, "POST", "setup", map[string]string{"code": h.SetupCode, "username": "evil", "password": newPW})
	if out := c.want(200, "GET", "setup", nil); out["needed"] != false {
		t.Fatal("setup still needed")
	}
	if _, err := os.Stat(h.Dir.SetupCode()); !os.IsNotExist(err) {
		t.Fatal("setup code file not removed")
	}
	if code, err := console.Bootstrap(ctx, h.Store, h.Dir.SetupCode()); err != nil || code != "" {
		t.Fatalf("bootstrap after setup = %q, %v", code, err)
	}

	out = c.want(201, "POST", "users", map[string]any{"name": "bob"})
	tmp := out["temporary_password"].(string)
	c.want(409, "POST", "users", map[string]any{"name": "bob"})
	bob := h.consoleClient()
	code, lo := bob.login("bob", tmp)
	if code != 200 || lo["must_change"] != true || lo["admin"] != false {
		t.Fatalf("bob first login: %d %v", code, lo)
	}
	bob.want(403, "GET", "engagements", nil)
	bob.want(403, "GET", "users", nil)
	bob.want(200, "GET", "me", nil)
	bob.want(400, "POST", "password", map[string]string{"current": tmp, "new": "short"})
	bob.want(400, "POST", "password", map[string]string{"current": tmp, "new": tmp})
	bob.want(401, "POST", "password", map[string]string{"current": "nope", "new": "bob's own long password"})
	bob.want(200, "POST", "password", map[string]string{"current": tmp, "new": "bob's own long password"})
	bob.want(401, "GET", "me", nil)
	if code, _ := bob.login("bob", tmp); code != 401 {
		t.Fatal("temporary password still works")
	}
	if code, lo := bob.login("bob", "bob's own long password"); code != 200 || lo["must_change"] != false {
		t.Fatalf("bob login: %d %v", code, lo)
	}
	bob.want(200, "GET", "engagements", nil)
	bob.want(403, "GET", "users", nil)

	pw, err := console.ResetPassword(ctx, h.Store, "root-admin")
	must(t, err)
	c.want(401, "GET", "me", nil)
	if code, lo := c.login("root-admin", pw); code != 200 || lo["must_change"] != true {
		t.Fatalf("after reset: %d %v", code, lo)
	}
	if _, err := console.ResetPassword(ctx, h.Store, "ghost"); err == nil {
		t.Fatal("reset of an unknown user succeeded")
	}
}

func TestConsoleRejectsCrossOrigin(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	c := h.adminConsole()
	body := map[string]string{"name": "mallory"}
	if code, _ := c.do("POST", "users", body, map[string]string{"Origin": ""}); code != 403 {
		t.Fatalf("missing Origin: %d", code)
	}
	if code, _ := c.do("POST", "users", body, map[string]string{"Origin": "https://evil.example"}); code != 403 {
		t.Fatalf("foreign Origin: %d", code)
	}
	if code, _ := c.do("POST", "users", body, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); code != 403 {
		t.Fatalf("form content-type: %d", code)
	}
	if code, _ := c.do("POST", "login", map[string]string{"username": "admin", "password": newPW}, map[string]string{"Origin": "https://evil.example"}); code != 403 {
		t.Fatalf("cross-origin login: %d", code)
	}
	c.want(201, "POST", "users", body)
}

func TestConsoleLockoutPerUser(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{LoginAttempts: 3})
	h.adminConsole()
	c := h.consoleClient()
	for i := range 3 {
		if code, _ := c.login("admin", "bad"); code != 401 {
			t.Fatalf("attempt %d: %d", i, code)
		}
	}
	if code, _ := c.login("admin", newPW); code != 429 {
		t.Fatalf("correct password during lockout: %d", code)
	}

	if code, _ := c.login("someone-else", "bad"); code != 401 {
		t.Fatalf("other user affected by lockout: %d", code)
	}

	_, out := c.login("ghost", "x")
	if out["error"] != meta.ErrBadCredentials.Error() {
		t.Fatalf("unknown user leaks: %v", out)
	}
}

func TestConsoleLockoutPerIP(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{LoginAttempts: 3})
	h.adminConsole()
	c := h.consoleClient()

	for i := range 15 {
		if code, _ := c.login("admin", newPW); code != 200 {
			t.Fatalf("good sign-in %d: %d", i, code)
		}
	}
	for i := range 12 {
		if code, _ := c.login(fmt.Sprintf("spray-%d", i), "bad"); code != 401 {
			t.Fatalf("spray %d: %d", i, code)
		}
	}
	if code, _ := c.login("spray-new", "bad"); code != 429 {
		t.Fatalf("13th failure from one IP: %d", code)
	}
	if code, _ := c.login("admin", newPW); code != 429 {
		t.Fatalf("correct password while the IP is blocked: %d", code)
	}
}

func TestConsolePasswordChangeLimited(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{LoginAttempts: 3})
	a := h.adminConsole()
	for i := range 3 {
		a.want(401, "POST", "password", map[string]string{"current": "wrong-guess-" + fmt.Sprint(i), "new": newPW + "!"})
	}
	a.want(429, "POST", "password", map[string]string{"current": newPW, "new": newPW + "!"})
}

func TestConsoleSessions(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{Session: meta.SessionPolicy{Idle: 10 * time.Minute, Absolute: time.Hour}})
	a := h.adminConsole()
	b := h.consoleClient()
	if code, _ := b.login("admin", newPW); code != 200 {
		t.Fatal("second session login failed")
	}

	a.want(200, "POST", "password", map[string]string{"current": newPW, "new": newPW + "!"})
	b.want(401, "GET", "me", nil)

	c := h.consoleClient()
	if code, _ := c.login("admin", newPW+"!"); code != 200 {
		t.Fatal("login failed")
	}
	h.Advance(11 * time.Minute)
	c.want(401, "GET", "me", nil)
	h.Advance(-11 * time.Minute)

	d := h.consoleClient()
	_, _ = d.login("admin", newPW+"!")
	for range 7 {
		h.Advance(9 * time.Minute)
		d.do("GET", "me", nil, nil)
	}
	d.want(401, "GET", "me", nil)

	e := h.consoleClient()
	h.Advance(-63 * time.Minute)
	_, _ = e.login("admin", newPW+"!")
	e.want(200, "POST", "logout", map[string]string{})
	e.want(401, "GET", "me", nil)
}

func TestConsoleStaticAndHeaders(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	h.adminConsole()
	c := h.consoleClient()
	resp, err := c.hc.Get(h.ConsoleURL + "/")
	must(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ShadowSync Console") {
		t.Fatalf("index: %d", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
	if strings.Contains(string(body), "<script>") {
		t.Fatal("inline script in index.html (breaks CSP)")
	}
	if regexp.MustCompile(`\sstyle=|<style`).Match(body) {
		t.Fatal("inline style in index.html (breaks CSP)")
	}
	for _, f := range []string{"/app.js", "/app.css", "/theme.js", "/logo.png", "/logo-dark.png", "/favicon.png", "/apple-touch-icon.png"} {
		r, err := c.hc.Get(h.ConsoleURL + f)
		must(t, err)
		src, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", f, r.StatusCode)
		}

		if strings.HasSuffix(f, ".js") {
			if m := regexp.MustCompile(`\b(confirm|prompt|alert)\(|innerHTML|outerHTML|insertAdjacentHTML`).Find(src); m != nil {
				t.Fatalf("%s uses %q", f, m)
			}
		}
	}

	r, _ := c.hc.Do(func() *http.Request {
		req, _ := http.NewRequest(http.MethodPost, h.ConsoleURL+"/console/api/login",
			strings.NewReader(`{"username":"admin","password":"`+newPW+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", h.ConsoleURL)
		return req
	}())
	r.Body.Close()
	sc := r.Header.Get("Set-Cookie")
	for _, flag := range []string{"HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(sc, flag) {
			t.Fatalf("cookie missing %s: %q", flag, sc)
		}
	}
}

func TestDeviceCodeCannotImpersonate(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	con := h.adminConsole()
	aliceCode := con.issueCode("alice")
	bob := loginCode(t, h, con.issueCode("bob"), "")

	creds, err := client.Login(ctx, h.EnrollURL, aliceCode, bob.Credentials().Device)
	must(t, err)
	if creds.Operator != "alice" || creds.Device == bob.Credentials().Device {
		t.Fatalf("impersonation: %+v", creds)
	}
	_, err = bob.Me(ctx)
	must(t, err)
}

func TestConsoleManagementEdgeCases(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	con := h.adminConsole()
	con.want(400, "POST", "users", map[string]string{"name": "Bad Name"})
	con.want(201, "POST", "users", map[string]string{"name": "alice"})
	con.want(409, "POST", "users", map[string]string{"name": "alice"})

	con.want(400, "POST", "engagements", map[string]string{"id": "acme", "lead": "nobody"})
	con.want(400, "POST", "engagements", map[string]string{"id": "acme", "owner": "alice"})
	h.ownedEngagement(t, "acme", "admin")
	con.want(409, "POST", "engagements", map[string]string{"id": "acme"})
	if role, _ := h.Store.Role(ctx, "acme", "admin"); role != "lead" {
		t.Fatalf("creator role %q", role)
	}
	con.want(409, "POST", "members", map[string]string{"engagement": "acme", "operator": "admin", "role": "operator"})
	con.want(400, "POST", "members", map[string]string{"engagement": "acme", "operator": "alice", "role": "god"})
	con.want(400, "POST", "members", map[string]string{"engagement": "nope", "operator": "alice", "role": "operator"})

	rows, err := h.Store.RecentAudit(ctx, 50)
	must(t, err)
	found := false
	for _, r := range rows {
		if r.Actor == "console:admin" && r.Action == "console-create-user" && r.Allowed {
			found = true
		}
	}
	if !found {
		t.Fatal("console action not audited")
	}
}

func TestConsolePagesAndRedirects(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	c := h.consoleClient()
	c.hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	page := func(path string) (int, string) {
		t.Helper()
		resp, err := c.hc.Get(h.ConsoleURL + path)
		must(t, err)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && !strings.Contains(string(b), "ShadowSync Console") && strings.HasSuffix(resp.Header.Get("Content-Type"), "html; charset=utf-8") {
			t.Fatalf("%s: not the console page", path)
		}
		return resp.StatusCode, resp.Header.Get("Location")
	}
	want := func(path string, code int, loc string) {
		t.Helper()
		if gotCode, gotLoc := page(path); gotCode != code || gotLoc != loc {
			t.Fatalf("GET %s = %d %q, want %d %q", path, gotCode, gotLoc, code, loc)
		}
	}

	want("/", 302, "/setup")
	want("/engagements/acme", 302, "/setup?next=%2Fengagements%2Facme")
	want("/setup", 200, "")
	want("/app.js", 200, "")
	want("/logo.png", 200, "")
	want("/nope.js", 404, "")
	want("/not-a-page", 404, "")
	want("/index.html", 301, "/")

	admin := h.adminConsole()
	want("/setup", 302, "/login")
	want("/users", 302, "/login?next=%2Fusers")
	want("/login?next=%2Fusers", 200, "")
	want("/login?next=https%3A%2F%2Fevil.example", 200, "")

	c = admin
	c.hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	want("/login", 302, "/")
	want("/login?next=%2Fengagements%2Facme", 302, "/engagements/acme")
	want("/login?next=%2F%2Fevil.example", 302, "/")
	want("/login?next=%2Fconsole%2Fapi%2Faudit", 302, "/")
	want("/engagements/acme", 200, "")
	want("/users/bob", 200, "")

	tmp := admin.want(201, "POST", "users", map[string]any{"name": "bob"})["temporary_password"].(string)
	bob := h.consoleClient()
	bob.hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if code, _ := bob.login("bob", tmp); code != 200 {
		t.Fatal("bob login")
	}
	c = bob
	want("/engagements", 302, "/change-password?next=%2Fengagements")
	want("/change-password", 200, "")
	bob.want(200, "POST", "password", map[string]string{"current": tmp, "new": "bob's own long password"})
	bob.login("bob", "bob's own long password")
	want("/users", 302, "/engagements?admin-only=1")
	want("/engagements", 200, "")
	want("/account", 200, "")
}

func TestConsoleAuditPaging(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	con := h.adminConsole()
	for i := range 120 {
		must(t, h.Store.Audit(ctx, meta.AuditEntry{Actor: "bob", Action: "put", Eng: "acme", Path: fmt.Sprintf("notes/%03d.md", i), Allowed: i%3 != 0, Reason: "x"}))
	}
	must(t, h.Store.Audit(ctx, meta.AuditEntry{Actor: "eve", Action: "put", Eng: "globex", Path: "100%_odd.md", Allowed: false}))
	seen := map[float64]bool{}
	before, pages := "", 0
	for {
		out := con.want(200, "GET", "audit/page?eng=acme&limit=50"+before, nil)
		if out["total"].(float64) != 120 {
			t.Fatalf("total: %v", out["total"])
		}
		for _, r := range out["rows"].([]any) {
			id := r.(map[string]any)["id"].(float64)
			if seen[id] {
				t.Fatal("row repeated across pages")
			}
			seen[id] = true
		}
		pages++
		next := out["next"].(float64)
		if next == 0 {
			break
		}
		before = fmt.Sprintf("&before=%d", int64(next))
	}
	if len(seen) != 120 || pages != 3 {
		t.Fatalf("paged %d rows in %d pages", len(seen), pages)
	}
	if out := con.want(200, "GET", "audit/page?eng=acme&result=denied", nil); out["total"].(float64) != 40 {
		t.Fatalf("denied total: %v", out["total"])
	}
	if out := con.want(200, "GET", "audit/page?q=notes%2F007", nil); out["total"].(float64) != 1 {
		t.Fatalf("text search: %v", out["total"])
	}

	if out := con.want(200, "GET", "audit/page?q=100%25_", nil); out["total"].(float64) != 1 {
		t.Fatalf("wildcard search: %v", out["total"])
	}
}
