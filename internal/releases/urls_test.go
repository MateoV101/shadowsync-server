package releases

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/testserver/fakegh"
)

func counting() (*httptest.Server, *atomic.Int64) {
	var hits atomic.Int64
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"component":"ss","version":"1.0.0"}`))
	}))
	return hs, &hits
}

func TestForeignAssetURLsNotFetched(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.0.0")
	evil, hits := counting()
	t.Cleanup(evil.Close)
	gh.SetBase(evil.URL)
	gh.Add(ssRelease("1.0.0", time.Now(), nil))
	c, err := w.Check(ctx)
	if err == nil || !strings.Contains(err.Error(), "isn't a download from this release") {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("foreign host fetched %d times", hits.Load())
	}
	if n := len(c.Repos[SS].Releases); n != 0 {
		t.Fatalf("kept %d releases", n)
	}
}

func TestRedirectsOffGitHubRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := setupStore(t)
	evil, hits := counting()
	t.Cleanup(evil.Close)
	gh := fakegh.New()
	gh.Add(ssRelease("1.0.0", time.Now(), nil))
	hs := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/releases/download/") {
			http.Redirect(rw, r, evil.URL+r.URL.Path, http.StatusFound)
			return
		}
		gh.ServeHTTP(rw, r)
	}))
	t.Cleanup(hs.Close)
	w := New(Config{Store: store, Version: "1.0.0", APIBase: hs.URL})
	if _, err := w.Check(ctx); err == nil || !strings.Contains(err.Error(), "refused a redirect") {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("redirect target fetched %d times", hits.Load())
	}
}

func TestOversizedReleaseFileRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.0.0")
	r := ssRelease("1.0.0", time.Now(), nil)
	r.Files["release.json"] = append(relJSON("ss", "1.0.0", nil), []byte(strings.Repeat(" ", maxRelFile))...)
	gh.Add(r)
	if _, err := w.Check(ctx); err == nil || !strings.Contains(err.Error(), "release.json is too large") {
		t.Fatalf("err = %v", err)
	}
}

func TestURLRules(t *testing.T) {
	t.Parallel()
	gw := New(Config{})
	dl := "https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip"
	for raw, want := range map[string]bool{
		dl: true,
		"https://github.com/mateov101/ShadowSync-CLI/releases/download/v1.0.0/ss.zip":      true,
		"http://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip":       false,
		"https://evil.example/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip":    false,
		"https://github.com/someone/shadowsync-cli/releases/download/v1.0.0/ss.zip":        false,
		"https://github.com/MateoV101/other/releases/download/v1.0.0/ss.zip":               false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.1/ss.zip":      false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/other.zip":   false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip?x=1":  false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip#x":    false,
		"https://u:p@github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip":  false,
		"https://github.com:8443/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip": false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/../ss.zip":   false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0%2Fss.zip":    false,
	} {
		if got := gw.AssetOK(raw, "MateoV101", "shadowsync-cli", "v1.0.0", "ss.zip"); got != want {
			t.Errorf("AssetOK(%s) = %v, want %v", raw, got, want)
		}
	}
	for raw, want := range map[string]bool{
		"https://github.com/MateoV101/shadowsync-cli/releases/tag/v1.0.0": true,
		"https://github.com/MateoV101/shadowsync-cli/releases/tag/v1.0.1": false,
		"https://github.com/MateoV101/shadowsync-cli/releases":            false,
		"javascript:alert(1)": false,
		"https://evil.example/MateoV101/shadowsync-cli/releases/tag/v1.0.0":      false,
		"https://github.com/MateoV101/shadowsync-cli/releases/tag/v1.0.0/extra":  false,
		"https://github.com/MateoV101/shadowsync-cli/releases/download/v1.0.0/x": false,
	} {
		if got := gw.PageOK(raw, "MateoV101", "shadowsync-cli", "v1.0.0"); got != want {
			t.Errorf("PageOK(%s) = %v, want %v", raw, got, want)
		}
	}

	local := New(Config{APIBase: "http://127.0.0.1:19480"})
	if !local.AssetOK("http://127.0.0.1:19480/MateoV101/shadowsync-cli/releases/download/v1.0.0/ss.zip", "MateoV101", "shadowsync-cli", "v1.0.0", "ss.zip") {
		t.Error("overridden API host refused")
	}
	if local.AssetOK(dl, "MateoV101", "shadowsync-cli", "v1.0.0", "ss.zip") {
		t.Error("github.com accepted although the API base is overridden")
	}

	first, _ := url.Parse(dl)
	for raw, want := range map[string]bool{
		"https://objects.githubusercontent.com/x/y?sig=1":        true,
		"https://release-assets.githubusercontent.com/x/y?sig=1": true,
		"http://objects.githubusercontent.com/x/y":               false,
		"https://objects.githubusercontent.com:8443/x":           false,
		"https://evil.githubusercontent.com/x":                   false,
		"https://u@objects.githubusercontent.com/x":              false,
		dl: true,
		"https://github.com/MateoV101/shadowsync-cli/releases/x": false,
		"https://api.github.com/MateoV101/shadowsync-cli/x":      false,
		"https://169.254.169.254/latest/meta-data":               false,
	} {
		to, _ := url.Parse(raw)
		if got := gw.redirectOK(to, first); got != want {
			t.Errorf("redirectOK(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestStaleCacheSanitised(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, _, store := setup(t, "1.0.0")
	base := strings.TrimSuffix(w.Site(), "/") + "/MateoV101/shadowsync-cli/releases/"
	c := Cache{Owner: "MateoV101", CheckedAt: time.Now(), Repos: map[string]repoState{SS: {Releases: []Release{
		{Component: SS, Version: "1.0.0", Tag: "v1.0.0", Page: "https://evil.example/phish", Assets: []Asset{
			{Name: "ss_1.0.0_darwin_arm64.tar.gz", URL: "https://evil.example/ss.tar.gz", SHA256: strings.Repeat("a", 64)},
			{Name: "ss_1.0.0_linux_amd64.tar.gz", URL: base + "download/v1.0.0/ss_1.0.0_linux_amd64.tar.gz", SHA256: strings.Repeat("b", 64)},
		}},
		{Component: SS, Version: "0.9.0", Tag: "v0.9.0", Page: base + "tag/v0.9.0"},
	}}}}
	b, _ := json.Marshal(c)
	if err := store.SetSetting(ctx, keyCache, b); err != nil {
		t.Fatal(err)
	}
	got, err := w.Cache(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rs := got.Repos[SS].Releases
	if len(rs) != 2 || rs[0].Page != "" || len(rs[0].Assets) != 1 || rs[0].Assets[0].Name != "ss_1.0.0_linux_amd64.tar.gz" {
		t.Fatalf("sanitised = %+v", rs)
	}
	if rs[1].Page != base+"tag/v0.9.0" {
		t.Fatalf("good page dropped: %q", rs[1].Page)
	}
	if s := got.Summary("1.0.0", "darwin", "arm64"); s.SS != nil && s.SS.Download != nil {
		t.Fatalf("foreign download offered: %+v", s.SS.Download)
	}
}
