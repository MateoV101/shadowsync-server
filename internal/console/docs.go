package console

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
)

//go:embed docsite
var docsiteFS embed.FS

var (
	docsSub     = mustSub(docsiteFS, "docsite")
	docsCSPOnce sync.Once
	docsCSPVal  string
	inlineJS    = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script\s*>`)
	scriptType  = regexp.MustCompile(`(?i)\btype\s*=\s*["']?([^"'\s>]+)`)
)

func mustSub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}

func inlineScriptHashes(html []byte) []string {
	var out []string
	for _, m := range inlineJS.FindAllSubmatch(html, -1) {
		attrs := strings.ToLower(string(m[1]))
		if strings.Contains(attrs, "src=") {
			continue
		}
		if t := scriptType.FindStringSubmatch(attrs); len(t) > 1 && t[1] != "text/javascript" && t[1] != "module" {
			continue
		}
		sum := sha256.Sum256(m[2])
		out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return out
}

func docsCSP() string {
	docsCSPOnce.Do(func() {
		seen := map[string]bool{}
		_ = fs.WalkDir(docsSub, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
				return nil //nolint:nilerr // unreadable entries are skipped; the CSP covers what can be read
			}
			b, err := fs.ReadFile(docsSub, p)
			if err != nil {
				return nil //nolint:nilerr // unreadable entries are skipped; the CSP covers what can be read
			}
			for _, h := range inlineScriptHashes(b) {
				seen[h] = true
			}
			return nil
		})
		hashes := make([]string, 0, len(seen))
		for h := range seen {
			hashes = append(hashes, h)
		}
		slices.Sort(hashes)
		script := strings.TrimSpace("script-src 'self' " + strings.Join(hashes, " "))
		docsCSPVal = "default-src 'self'; " + script + "; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; " +
			"worker-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	})
	return docsCSPVal
}

func docsFound(name string) bool {
	if !fs.ValidPath(name) {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg != "." && strings.HasPrefix(seg, ".") {
			return false
		}
	}
	st, err := fs.Stat(docsSub, name)
	if err == nil && st.IsDir() {
		_, err = fs.Stat(docsSub, path.Join(name, "index.html"))
	}
	return err == nil
}

func (c *Console) docs() http.Handler {
	files := http.StripPrefix("/docs", http.FileServerFS(docsSub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/docs" {
			http.Redirect(w, r, "/docs/", http.StatusMovedPermanently)
			return
		}
		if to := c.pageRedirect(r, "docs"); to != "" {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.Header().Set("Cache-Control", "private, no-cache")
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/docs/"), "/")
		if name == "" {
			name = "."
		}
		if !docsFound(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", docsCSP())
		files.ServeHTTP(w, r)
	})
}
