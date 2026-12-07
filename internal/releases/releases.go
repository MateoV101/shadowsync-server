package releases

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/version"
)

const (
	SS     = "ss"
	Server = "server"
	Plugin = "plugin"

	DefaultOwner   = "MateoV101"
	DefaultAPIBase = "https://api.github.com"
	CheckEvery     = 24 * time.Hour

	ReleaseFile   = "release.json"
	ChecksumsFile = "checksums.txt"

	keySettings = "update.settings"
	keyCache    = "releases.cache"

	perRepo      = 10
	maxListBody  = 4 << 20
	maxSums      = 1 << 20
	maxRelFile   = 64 << 10
	maxAssets    = 100
	maxSegment   = 255
	maxURLLen    = 2048
	maxErrLen    = 2000
	maxRedirects = 5
	githubSite   = "https://github.com"
)

var downloadHosts = []string{"objects.githubusercontent.com", "release-assets.githubusercontent.com"}

var Components = []string{Server, SS, Plugin}

var Repos = map[string]string{SS: "shadowsync-cli", Server: "shadowsync-server", Plugin: "shadowsync-obsidian-plugin"}

var ownerRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

type Asset struct {
	Name    string    `json:"name"`
	URL     string    `json:"url"`
	Size    int64     `json:"size"`
	SHA256  string    `json:"sha256,omitempty"`
	ID      int64     `json:"id,omitempty"`
	Updated time.Time `json:"updated_at,omitzero"`
}

type Release struct {
	Component  string    `json:"component"`
	Version    string    `json:"version"`
	Tag        string    `json:"tag"`
	Prerelease bool      `json:"prerelease,omitempty"`
	Published  time.Time `json:"published"`
	Page       string    `json:"page"`
	MinServer  string    `json:"min_server,omitempty"`
	MinSS      string    `json:"min_ss,omitempty"`
	MinClient  string    `json:"min_client,omitempty"`
	Assets     []Asset   `json:"assets,omitempty"`
	MetaAssets []Asset   `json:"meta_assets,omitempty"`
}

type repoState struct {
	ETag     string    `json:"etag,omitempty"`
	Releases []Release `json:"releases,omitempty"`
}

type Cache struct {
	CheckedAt   time.Time            `json:"checked_at"`
	LastError   string               `json:"last_error,omitempty"`
	Owner       string               `json:"owner,omitempty"`
	Prereleases bool                 `json:"prereleases,omitempty"`
	Repos       map[string]repoState `json:"repos,omitempty"`
}

type Settings struct {
	Enabled     bool   `json:"enabled"`
	Owner       string `json:"owner"`
	Prereleases bool   `json:"prereleases"`
}

func DefaultSettings() Settings { return Settings{Enabled: true, Owner: DefaultOwner} }

type Config struct {
	Store   *meta.Store
	Version string
	APIBase string
	HTTP    *http.Client
	Logger  *slog.Logger
	Now     func() time.Time
}

type Watcher struct {
	cfg   Config
	site  *url.URL
	api   *url.URL
	check sync.Mutex
}

func New(cfg Config) *Watcher {
	if cfg.APIBase == "" {
		cfg.APIBase = DefaultAPIBase
	}
	cfg.APIBase = strings.TrimRight(cfg.APIBase, "/")
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	w := &Watcher{cfg: cfg}
	w.api, _ = url.Parse(cfg.APIBase)
	if w.api == nil {
		w.api = &url.URL{}
	}
	w.site = &url.URL{Scheme: w.api.Scheme, Host: w.api.Host}
	if cfg.APIBase == DefaultAPIBase {
		w.site, _ = url.Parse(githubSite)
	}
	return w
}

func (w *Watcher) Site() string { return w.site.String() }

func (w *Watcher) Version() string { return w.cfg.Version }

func (w *Watcher) Settings(ctx context.Context) (Settings, error) {
	st := DefaultSettings()
	b, err := w.cfg.Store.Setting(ctx, keySettings)
	if err != nil {
		return st, err
	}
	if b != nil {
		if err := json.Unmarshal(b, &st); err != nil {
			return DefaultSettings(), nil //nolint:nilerr // unreadable stored settings fall back to the defaults
		}
	}
	if !ownerRE.MatchString(st.Owner) {
		st.Owner = DefaultOwner
	}
	return st, nil
}

func (w *Watcher) SetSettings(ctx context.Context, st Settings) (Settings, error) {
	st.Owner = strings.TrimSpace(st.Owner)
	if st.Owner == "" {
		st.Owner = DefaultOwner
	}
	if !ownerRE.MatchString(st.Owner) {
		return Settings{}, fmt.Errorf("%q isn't a GitHub user or organization name", st.Owner)
	}
	b, _ := json.Marshal(struct {
		Enabled     bool   `json:"enabled"`
		Owner       string `json:"owner"`
		Prereleases bool   `json:"prereleases"`
	}{st.Enabled, st.Owner, st.Prereleases})
	if err := w.cfg.Store.SetSetting(ctx, keySettings, b); err != nil {
		return Settings{}, err
	}
	return w.Settings(ctx)
}

func (w *Watcher) Cache(ctx context.Context) (Cache, error) {
	var c Cache
	b, err := w.cfg.Store.Setting(ctx, keyCache)
	if err != nil || b == nil {
		return c, err
	}
	if json.Unmarshal(b, &c) != nil {
		return Cache{}, nil //nolint:nilerr // an unreadable cache is rebuilt by the next check
	}
	w.sanitize(&c)
	return c, nil
}

func (w *Watcher) sanitize(c *Cache) {
	for comp, rs := range c.Repos {
		repo := Repos[comp]
		var keep []Release
		for i := range rs.Releases {
			r := rs.Releases[i]
			if !validSegment(r.Tag) || repo == "" || c.Owner == "" {
				continue
			}
			if !w.PageOK(r.Page, c.Owner, repo, r.Tag) {
				r.Page = ""
			}
			r.Assets = slices.DeleteFunc(slices.Clone(r.Assets), func(a Asset) bool {
				return !w.AssetOK(a.URL, c.Owner, repo, r.Tag, a.Name)
			})
			keep = append(keep, r)
		}
		rs.Releases = keep
		c.Repos[comp] = rs
	}
}

func validSegment(s string) bool {
	if s == "" || len(s) > maxSegment || s == "." || s == ".." || strings.ContainsAny(s, "/\\") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (w *Watcher) siteURL(raw string) (*url.URL, bool) {
	if len(raw) > maxURLLen {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, false
	}
	if u.Scheme != w.site.Scheme || !strings.EqualFold(u.Host, w.site.Host) {
		return nil, false
	}
	return u, true
}

func pathIs(u *url.URL, owner, repo string, rest ...string) bool {
	segs := strings.Split(u.EscapedPath(), "/")
	if len(segs) != 3+len(rest) || segs[0] != "" {
		return false
	}
	for i, seg := range segs {
		v, err := url.PathUnescape(seg)
		if err != nil {
			return false
		}
		segs[i] = v
	}
	if !strings.EqualFold(segs[1], owner) || !strings.EqualFold(segs[2], repo) {
		return false
	}
	for i, want := range rest {
		if segs[3+i] != want {
			return false
		}
	}
	return true
}

func (w *Watcher) AssetOK(raw, owner, repo, tag, name string) bool {
	u, ok := w.siteURL(raw)
	return ok && validSegment(tag) && validSegment(name) && pathIs(u, owner, repo, "releases", "download", tag, name)
}

func (w *Watcher) PageOK(raw, owner, repo, tag string) bool {
	u, ok := w.siteURL(raw)
	return ok && validSegment(tag) && pathIs(u, owner, repo, "releases", "tag", tag)
}

func (w *Watcher) redirectOK(to, first *url.URL) bool {
	if to.User != nil {
		return false
	}
	if to.Scheme == "https" && to.Port() == "" && slices.Contains(downloadHosts, strings.ToLower(to.Hostname())) {
		return true
	}
	return to.Scheme == w.site.Scheme && strings.EqualFold(to.Host, w.site.Host) && to.EscapedPath() == first.EscapedPath() && to.RawQuery == "" && to.Fragment == ""
}

func (w *Watcher) downloadClient() *http.Client {
	c := *w.cfg.HTTP
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if !w.redirectOK(req.URL, via[0].URL) {
			return fmt.Errorf("refused a redirect to %s", req.URL.Host)
		}
		return nil
	}
	return &c
}

func (w *Watcher) apiClient() *http.Client {
	c := *w.cfg.HTTP
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if req.URL.User != nil || req.URL.Scheme != w.api.Scheme || !strings.EqualFold(req.URL.Host, w.api.Host) {
			return fmt.Errorf("refused a redirect to %s", req.URL.Host)
		}
		return nil
	}
	return &c
}

func (w *Watcher) Run(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if st, err := w.Settings(ctx); err == nil && st.Enabled {
			if c, err := w.Cache(ctx); err == nil && w.cfg.Now().Sub(c.CheckedAt) >= CheckEvery {
				if _, err := w.Check(ctx); err != nil && ctx.Err() == nil {
					w.cfg.Logger.Warn("update check", "err", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (w *Watcher) Check(ctx context.Context) (Cache, error) {
	w.check.Lock()
	defer w.check.Unlock()
	st, err := w.Settings(ctx)
	if err != nil {
		return Cache{}, err
	}
	old, _ := w.Cache(ctx)
	c := Cache{Owner: st.Owner, Prereleases: st.Prereleases, Repos: map[string]repoState{}}
	same := old.Owner == st.Owner && old.Prereleases == st.Prereleases
	var errs []string
	for _, comp := range Components {
		prev := repoState{}
		if same {
			prev = old.Repos[comp]
		}
		rs, err := w.fetchRepo(ctx, st, comp, prev)
		if err != nil {
			errs = append(errs, comp+": "+err.Error())
		}
		c.Repos[comp] = rs
	}
	c.CheckedAt = w.cfg.Now().UTC()
	c.LastError = meta.Clip(strings.Join(errs, "; "), maxErrLen)
	b, _ := json.Marshal(c)
	if err := w.cfg.Store.SetSetting(context.WithoutCancel(ctx), keyCache, b); err != nil {
		return c, err
	}
	if c.LastError != "" {
		return c, errors.New(c.LastError)
	}
	return c, nil
}

type ghAsset struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	URL     string    `json:"browser_download_url"`
	Size    int64     `json:"size"`
	Updated time.Time `json:"updated_at"`
}

type ghRelease struct {
	Tag        string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"`
	Page       string    `json:"html_url"`
	Assets     []ghAsset `json:"assets"`
}

type releaseFile struct {
	Component string `json:"component"`
	Version   string `json:"version"`
	MinServer string `json:"min_server"`
	MinSS     string `json:"min_ss"`
	MinClient string `json:"min_client"`
}

func (w *Watcher) fetchRepo(ctx context.Context, st Settings, comp string, prev repoState) (repoState, error) {
	u := w.cfg.APIBase + "/repos/" + url.PathEscape(st.Owner) + "/" + url.PathEscape(Repos[comp]) + "/releases?per_page=30"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return prev, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", w.userAgent())
	if prev.ETag != "" && !slices.ContainsFunc(prev.Releases, func(r Release) bool { return len(r.MetaAssets) == 0 }) {
		req.Header.Set("If-None-Match", prev.ETag)
	}
	resp, err := w.apiClient().Do(req)
	if err != nil {
		return prev, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return prev, nil
	case http.StatusOK:
	case http.StatusNotFound:
		return repoState{}, fmt.Errorf("repository %s/%s not found", st.Owner, Repos[comp])
	default:
		return prev, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var list []ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxListBody)).Decode(&list); err != nil {
		return prev, fmt.Errorf("reading the release list: %w", err)
	}
	known := map[string]Release{}
	for i := range prev.Releases {
		known[prev.Releases[i].Tag] = prev.Releases[i]
	}
	out := repoState{ETag: resp.Header.Get("ETag")}
	var errs []string
	for _, gr := range list {
		if gr.Draft || (gr.Prerelease && !st.Prereleases) {
			continue
		}
		v, ok := version.Parse(gr.Tag)
		if !ok || (v.Pre != "" && !st.Prereleases) || !validSegment(gr.Tag) {
			continue
		}
		if r, ok := known[gr.Tag]; ok && sameAssets(r, gr) {
			out.Releases = append(out.Releases, r)
		} else {
			r, err := w.readRelease(ctx, st.Owner, comp, v, gr)
			if err != nil {
				errs = append(errs, gr.Tag+": "+err.Error())
				continue
			}
			out.Releases = append(out.Releases, r)
		}
		if len(out.Releases) == perRepo {
			break
		}
	}
	slices.SortFunc(out.Releases, func(a, b Release) int {
		x, _ := version.Parse(a.Version)
		y, _ := version.Parse(b.Version)
		return version.Compare(y, x)
	})
	if len(errs) > 0 {
		out.ETag = ""
		return out, errors.New(strings.Join(errs, ", "))
	}
	return out, nil
}

func sameAssets(r Release, gr ghRelease) bool {
	have := map[string]Asset{}
	for _, a := range slices.Concat(r.Assets, r.MetaAssets) {
		have[a.Name] = a
	}
	if len(have) != len(gr.Assets) {
		return false
	}
	for _, a := range gr.Assets {
		h, ok := have[a.Name]
		if !ok || h.Size != a.Size || h.ID != a.ID || !h.Updated.Equal(a.Updated) {
			return false
		}
	}
	return true
}

func (w *Watcher) readRelease(ctx context.Context, owner, comp string, v version.V, gr ghRelease) (Release, error) {
	if len(gr.Assets) > maxAssets {
		return Release{}, fmt.Errorf("more than %d assets", maxAssets)
	}
	repo := Repos[comp]
	for _, a := range gr.Assets {
		if !w.AssetOK(a.URL, owner, repo, gr.Tag, a.Name) {
			return Release{}, errors.New("an asset isn't a download from this release on " + w.site.Host)
		}
	}
	if !w.PageOK(gr.Page, owner, repo, gr.Tag) {
		gr.Page = ""
	}
	var relURL, sumURL string
	for _, a := range gr.Assets {
		switch a.Name {
		case ReleaseFile:
			relURL = a.URL
		case ChecksumsFile:
			sumURL = a.URL
		}
	}
	if relURL == "" || sumURL == "" {
		return Release{}, errors.New("missing " + ReleaseFile + " or " + ChecksumsFile)
	}
	rb, err := w.download(ctx, relURL, maxRelFile)
	if err != nil {
		return Release{}, err
	}
	var rf releaseFile
	if err := json.Unmarshal(rb, &rf); err != nil {
		return Release{}, fmt.Errorf("%s: %w", ReleaseFile, err)
	}
	if rf.Component != comp {
		return Release{}, fmt.Errorf("%s is for %q, not %q", ReleaseFile, rf.Component, comp)
	}
	if rv, ok := version.Parse(rf.Version); !ok || version.Compare(rv, v) != 0 {
		return Release{}, fmt.Errorf("%s says version %q but the tag is %s", ReleaseFile, rf.Version, gr.Tag)
	}
	for _, m := range []string{rf.MinServer, rf.MinSS, rf.MinClient} {
		if m != "" {
			if _, ok := version.Parse(m); !ok {
				return Release{}, fmt.Errorf("%s has a bad minimum version %q", ReleaseFile, m)
			}
		}
	}
	sb, err := w.download(ctx, sumURL, maxSums)
	if err != nil {
		return Release{}, err
	}
	sums := parseChecksums(sb)
	r := Release{
		Component: comp, Version: v.String(), Tag: gr.Tag, Prerelease: gr.Prerelease || v.Pre != "",
		Published: gr.Published.UTC(), Page: gr.Page,
		MinServer: version.Clean(rf.MinServer), MinSS: version.Clean(rf.MinSS), MinClient: version.Clean(rf.MinClient),
	}
	for _, a := range gr.Assets {
		if a.Name == ReleaseFile || a.Name == ChecksumsFile {
			r.MetaAssets = append(r.MetaAssets, Asset{Name: a.Name, URL: a.URL, Size: a.Size, ID: a.ID, Updated: a.Updated.UTC()})
			continue
		}
		r.Assets = append(r.Assets, Asset{Name: a.Name, URL: a.URL, Size: a.Size, SHA256: sums[a.Name], ID: a.ID, Updated: a.Updated.UTC()})
	}
	return r, nil
}

func parseChecksums(b []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 {
			continue
		}
		sum, name := strings.ToLower(f[0]), strings.TrimPrefix(f[1], "*")
		if raw, err := hex.DecodeString(sum); err == nil && len(raw) == 32 {
			out[name] = sum
		}
	}
	return out
}

func (w *Watcher) download(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", w.userAgent())
	resp, err := w.downloadClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	name := u[strings.LastIndex(u, "/")+1:]
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: %s", name, meta.Clip(resp.Status, 64))
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("%s is too large", name)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is too large", name)
	}
	return b, nil
}

func (w *Watcher) userAgent() string {
	v := w.cfg.Version
	if v == "" {
		v = "dev"
	}
	return "ShadowSync-server/" + v
}
