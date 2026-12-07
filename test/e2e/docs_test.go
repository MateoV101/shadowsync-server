package e2e

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestConsoleDocs(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	get := func(c *consoleClient, path string) (int, string, http.Header) {
		t.Helper()
		resp, err := c.hc.Get(h.ConsoleURL + path)
		must(t, err)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b), resp.Header
	}
	noFollow := func(c *consoleClient) *consoleClient {
		c.hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return c
	}
	want := func(c *consoleClient, path string, code int, loc string) {
		t.Helper()
		gotCode, _, hdr := get(c, path)
		if gotCode != code || hdr.Get("Location") != loc {
			t.Fatalf("GET %s = %d %q, want %d %q", path, gotCode, hdr.Get("Location"), code, loc)
		}
	}

	anon := noFollow(h.consoleClient())
	want(anon, "/docs/", 302, "/setup?next=%2Fdocs%2F")

	admin := noFollow(h.adminConsole())
	want(anon, "/docs", 301, "/docs/")
	want(anon, "/docs/", 302, "/login?next=%2Fdocs%2F")
	want(anon, "/docs/guide/", 302, "/login?next=%2Fdocs%2Fguide%2F")
	want(admin, "/login?next=%2Fdocs%2F", 302, "/docs/")

	code, body, hdr := get(admin, "/docs/")
	if code != 200 || !strings.Contains(body, "ShadowSync") {
		t.Fatalf("GET /docs/ = %d\n%s", code, body)
	}
	csp := hdr.Get("Content-Security-Policy")
	at := strings.Index(csp, "script-src")
	if at < 0 {
		t.Fatalf("docs CSP has no script-src: %q", csp)
	}
	scriptSrc, _, _ := strings.Cut(csp[at:], ";")
	if !strings.HasPrefix(scriptSrc, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(scriptSrc, "unsafe") {
		t.Fatalf("docs CSP = %q", csp)
	}
	if strings.Contains(body, "<script>") && !strings.Contains(csp, "'sha256-") {
		t.Fatalf("docs page has inline scripts but the CSP allows none: %q", csp)
	}
	if hdr.Get("X-Frame-Options") != "DENY" || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("docs headers: %v", hdr)
	}
	if _, _, apiHdr := get(admin, "/console/api/me"); apiHdr.Get("Content-Security-Policy") == csp {
		t.Fatal("the docs CSP leaked onto the console")
	}

	want(admin, "/docs/.csp", 404, "")
	want(admin, "/docs/assets/.hidden", 404, "")
	want(admin, "/docs/assets/", 404, "")
	want(admin, "/docs/no-such-page/", 404, "")
	admin.hc.CheckRedirect = nil
	if code, body, _ := get(admin, "/docs/%2e%2e/docs.go"); code == 200 && strings.Contains(body, "package console") {
		t.Fatal("path traversal served Go source")
	}
	noFollow(admin)

	tmp := admin.want(201, "POST", "users", map[string]any{"name": "bob"})["temporary_password"].(string)
	bob := noFollow(h.consoleClient())
	if code, _ := bob.login("bob", tmp); code != 200 {
		t.Fatal("bob login")
	}
	want(bob, "/docs/", 302, "/change-password?next=%2Fdocs%2F")
	bob.want(200, "POST", "password", map[string]string{"current": tmp, "new": "bob's own long password"})
	bob.login("bob", "bob's own long password")
	want(bob, "/docs/", 200, "")
}
