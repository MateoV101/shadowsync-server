package releases

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/testserver/fakegh"
)

func relJSON(comp, ver string, extra map[string]string) []byte {
	m := map[string]string{"component": comp, "version": ver}
	for k, v := range extra {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return b
}

func ssRelease(ver string, at time.Time, extra map[string]string) fakegh.Release {
	return fakegh.Release{Repo: "shadowsync-cli", Tag: "v" + ver, Published: at, Files: map[string][]byte{
		"release.json":                       relJSON("ss", ver, extra),
		"ss_" + ver + "_darwin_arm64.tar.gz": []byte("mac " + ver),
		"ss_" + ver + "_windows_amd64.zip":   []byte("win " + ver),
		"ss_" + ver + "_linux_amd64.tar.gz":  []byte("linux " + ver),
	}}
}

func setupStore(t *testing.T) *meta.Store {
	t.Helper()
	store, err := meta.Open(context.Background(), metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func setup(t *testing.T, server string) (*Watcher, *fakegh.GitHub, *meta.Store) {
	t.Helper()
	store := setupStore(t)
	gh := fakegh.New()
	hs := httptest.NewServer(gh)
	t.Cleanup(hs.Close)
	w := New(Config{Store: store, Version: server, APIBase: hs.URL})
	return w, gh, store
}

func TestCheckAndSummary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.1.0")
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	gh.Add(ssRelease("1.0.0", t0, nil))
	gh.Add(ssRelease("1.1.0", t0.Add(24*time.Hour), map[string]string{"min_server": "1.1.0"}))
	gh.Add(ssRelease("1.2.0", t0.Add(48*time.Hour), map[string]string{"min_server": "1.2.0"}))
	gh.Add(ssRelease("2.0.0", t0.Add(72*time.Hour), nil))
	gh.Add(fakegh.Release{Repo: "shadowsync-cli", Tag: "v1.3.0-rc.1", Prerelease: true, Published: t0.Add(96 * time.Hour),
		Files: map[string][]byte{"release.json": relJSON("ss", "1.3.0-rc.1", nil)}})
	gh.Add(fakegh.Release{Repo: "shadowsync-cli", Tag: "v1.4.0", Draft: true, Published: t0.Add(100 * time.Hour),
		Files: map[string][]byte{"release.json": relJSON("ss", "1.4.0", nil)}})
	gh.Add(fakegh.Release{Repo: "shadowsync-obsidian-plugin", Tag: "1.0.0", Published: t0, Files: map[string][]byte{
		"release.json": relJSON("plugin", "1.0.0", nil), "shadowsync-plugin_1.0.0.zip": []byte("plugin 1.0.0")}})
	gh.Add(fakegh.Release{Repo: "shadowsync-obsidian-plugin", Tag: "1.1.0", Published: t0.Add(time.Hour), Files: map[string][]byte{
		"release.json": relJSON("plugin", "1.1.0", map[string]string{"min_ss": "1.2.0"}), "shadowsync-plugin_1.1.0.zip": []byte("plugin 1.1.0")}})
	gh.Add(fakegh.Release{Repo: "shadowsync-server", Tag: "v1.2.0", Published: t0, Files: map[string][]byte{
		"release.json": relJSON("server", "1.2.0", map[string]string{"min_client": "1.0.0"})}})

	c, err := w.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(c.Repos[SS].Releases); got != 4 {
		t.Fatalf("ss releases = %d, want 4 (no draft, no pre-release)", got)
	}
	s := c.Summary("1.1.0", "darwin", "arm64")
	if s.SS == nil || s.SS.Version != "1.1.0" {
		t.Fatalf("recommended ss = %+v, want 1.1.0 (1.2.0 needs a newer server, 2.0.0 is another major)", s.SS)
	}
	if s.SS.Download == nil || s.SS.Download.Name != "ss_1.1.0_darwin_arm64.tar.gz" || len(s.SS.Download.SHA256) != 64 {
		t.Fatalf("download = %+v", s.SS.Download)
	}
	if s.Plugin == nil || s.Plugin.Version != "1.0.0" {
		t.Fatalf("recommended plugin = %+v, want 1.0.0 (1.1.0 needs ss 1.2.0)", s.Plugin)
	}
	if !s.Server.UpdateAvailable || s.Server.Latest != "1.2.0" {
		t.Fatalf("server = %+v", s.Server)
	}
	if w := c.Summary("1.1.0", "windows", "amd64"); w.SS.Download == nil || !strings.HasSuffix(w.SS.Download.Name, "_windows_amd64.zip") {
		t.Fatalf("windows download = %+v", w.SS.Download)
	}
	if n := c.Summary("1.1.0", "plan9", "386"); n.SS.Download != nil {
		t.Fatalf("download for an unknown platform: %+v", n.SS.Download)
	}

	for client, want := range map[string]Verdict{
		"1.1.0": {Version: "1.1.0", Accepted: true},
		"1.0.0": {Version: "1.0.0", Accepted: true, UpdateAvailable: true},
		"1.2.0": {Version: "1.2.0", Accepted: false, Required: true, UpdateAvailable: true},
		"2.0.0": {Version: "2.0.0", Accepted: false, Required: true, UpdateAvailable: true},
		"0.9.1": {Version: "0.9.1", Accepted: false, Required: true, UpdateAvailable: true},
		"":      {},
	} {
		if got := c.Judge(s, client); got != want {
			t.Errorf("Judge(%q) = %+v, want %+v", client, got, want)
		}
	}

	lists := gh.Lists.Load()
	gets := gh.Gets.Load()
	if _, err := w.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if gh.Lists.Load() != lists+3 || gh.Gets.Load() != gets {
		t.Fatalf("second check: lists %d→%d, downloads %d→%d (want ETag 304s and no downloads)", lists, gh.Lists.Load(), gets, gh.Gets.Load())
	}
}

func TestBadReleasesAreSkippedAndReported(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.0.0")
	gh.Add(ssRelease("1.0.0", time.Now().Add(-time.Hour), nil))
	gh.Add(fakegh.Release{Repo: "shadowsync-cli", Tag: "v1.0.1", Files: map[string][]byte{"release.json": relJSON("ss", "1.0.2", nil)}})
	gh.Add(fakegh.Release{Repo: "shadowsync-cli", Tag: "v1.0.3", Files: map[string][]byte{"ss_1.0.3_darwin_arm64.tar.gz": []byte("x")}})
	c, err := w.Check(ctx)
	if err == nil || !strings.Contains(err.Error(), "v1.0.1") || !strings.Contains(err.Error(), "v1.0.3") {
		t.Fatalf("err = %v", err)
	}
	if s := c.Summary("1.0.0", "darwin", "arm64"); s.SS == nil || s.SS.Version != "1.0.0" {
		t.Fatalf("good release lost: %+v", s.SS)
	}
	if c.LastError == "" || c.CheckedAt.IsZero() {
		t.Fatalf("cache = %+v", c)
	}
}

func TestPrereleasesWhenEnabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.0.0")
	gh.Add(ssRelease("1.0.0", time.Now().Add(-time.Hour), nil))
	r := ssRelease("1.1.0-rc.1", time.Now(), nil)
	r.Prerelease = true
	gh.Add(r)
	if _, err := w.SetSettings(ctx, Settings{Enabled: true, Owner: "MateoV101", Prereleases: true}); err != nil {
		t.Fatal(err)
	}
	c, err := w.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Summary("1.0.0", "darwin", "arm64"); s.SS == nil || s.SS.Version != "1.1.0-rc.1" {
		t.Fatalf("recommended = %+v", s.SS)
	}
}

func TestSettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, _, store := setup(t, "1.0.0")
	st, err := w.Settings(ctx)
	if err != nil || st != DefaultSettings() {
		t.Fatalf("defaults = %+v %v", st, err)
	}
	for _, bad := range []string{"not/valid", "-x", strings.Repeat("a", 40), "a b"} {
		if _, err := w.SetSettings(ctx, Settings{Enabled: true, Owner: bad}); err == nil {
			t.Errorf("owner %q accepted", bad)
		}
	}
	st, err = w.SetSettings(ctx, Settings{Enabled: false, Owner: "someone"})
	if err != nil || st.Enabled || st.Owner != "someone" {
		t.Fatalf("set = %+v %v", st, err)
	}
	if raw, _ := store.Setting(ctx, keySettings); strings.Contains(string(raw), "token") {
		t.Fatalf("settings mention a token: %s", raw)
	}
}
