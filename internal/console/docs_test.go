package console

import (
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

func TestInlineScriptHashes(t *testing.T) {
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
	}
	page := `<script>a=1</script>
<SCRIPT type="text/javascript">
b()
</SCRIPT >
<script type="module">c()</script>
<script id="__config" type="application/json">{"x":1}</script>
<script src="bundle.js"></script>
<script type=application/ld+json>{}</script>`
	got := inlineScriptHashes([]byte(page))
	want := []string{sum("a=1"), sum("\nb()\n"), sum("c()")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDocsCSPCoversEveryPage(t *testing.T) {
	csp := docsCSP()
	script := ""
	for _, d := range strings.Split(csp, ";") {
		if d = strings.TrimSpace(d); strings.HasPrefix(d, "script-src ") {
			script = d
		}
	}
	if script == "" {
		t.Fatalf("docs CSP has no script-src: %s", csp)
	}
	for _, bad := range []string{"unsafe", "http:", "https:", "*"} {
		if strings.Contains(script, bad) || strings.Contains(csp, "default-src "+bad) {
			t.Fatalf("docs CSP allows %q scripts: %s", bad, csp)
		}
	}
	for _, p := range []string{"index.html", "404.html"} {
		b, err := fs.ReadFile(docsSub, p)
		if err != nil {
			continue
		}
		for _, h := range inlineScriptHashes(b) {
			if !strings.Contains(csp, h) {
				t.Fatalf("%s: inline script %s isn't allowed by %s", p, h, csp)
			}
		}
	}
}

func TestDocsFound(t *testing.T) {
	for name, want := range map[string]bool{
		".":             true,
		"index.html":    true,
		"../console.go": false,
		".csp":          false,
		"a/.git/config": false,
		"nope":          false,
	} {
		if got := docsFound(name); got != want {
			t.Errorf("docsFound(%q) = %v, want %v", name, got, want)
		}
	}
}
