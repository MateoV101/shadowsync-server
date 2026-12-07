package console

import (
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
)

var (
	authPages   = map[string]bool{"login": true, "setup": true, "change-password": true}
	memberPages = map[string]bool{"": true, "engagements": true, "account": true, "devices": true}
	adminPages  = map[string]bool{"overview": true, "settings": true, "users": true, "teams": true, "audit": true}
)

func (c *Console) pages() http.Handler {
	static, _ := fs.Sub(staticFS, "static")
	files := http.FileServerFS(static)
	index, _ := fs.ReadFile(static, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.Trim(path.Clean("/"+r.URL.Path), "/")
		first, _, _ := strings.Cut(p, "/")

		if p != "" && p != "index.html" {
			if fi, err := fs.Stat(static, p); err == nil && !fi.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
		}
		if p == "index.html" {
			http.Redirect(w, r, "/", http.StatusMovedPermanently)
			return
		}
		if !authPages[first] && !memberPages[first] && !adminPages[first] {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("404 page not found\n"))
			return
		}
		if to := c.pageRedirect(r, first); to != "" {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(index)
	})
}

func (c *Console) pageRedirect(r *http.Request, first string) string {
	here := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		here += "?" + r.URL.RawQuery
	}
	var signedIn, mustChange, admin bool
	if ck, err := r.Cookie(cookieName); err == nil {
		if u, err := c.store.Session(r.Context(), ck.Value, c.cfg.Session); err == nil {
			signedIn, mustChange, admin = true, u.MustChange, u.Admin
		}
	}
	withNext := func(to string) string {
		next := here
		if authPages[first] {
			next = safeNext(r.URL.Query().Get("next"))
		}
		if next == "" || next == "/" {
			return to
		}
		return to + "?next=" + url.QueryEscape(next)
	}
	switch {
	case !signedIn:
		if need, err := c.store.SetupNeeded(r.Context()); err == nil && need {
			if first != "setup" {
				return withNext("/setup")
			}
			return ""
		}
		if first != "login" {
			return withNext("/login")
		}
	case mustChange:
		if first != "change-password" {
			return withNext("/change-password")
		}
	case authPages[first]:
		if next := safeNext(r.URL.Query().Get("next")); next != "" {
			return next
		}
		return "/"
	case !admin && adminPages[first]:
		return "/engagements?admin-only=1"
	}
	return ""
}

func safeNext(n string) string {

	for _, r := range n {
		if r < 0x21 || r == 0x7f {
			return ""
		}
	}
	if !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.Contains(n, "\\") {
		return ""
	}
	if u, err := url.Parse(n); err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(n, "/"), "/")
	first, _, _ = strings.Cut(first, "?")
	if authPages[first] || strings.HasPrefix(n, "/console/") {
		return ""
	}
	return n
}
