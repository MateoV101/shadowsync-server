package fakegh

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Release struct {
	Repo       string
	Tag        string
	Draft      bool
	Prerelease bool
	Published  time.Time
	Files      map[string][]byte

	assets map[string]assetMeta
}

type assetMeta struct {
	id      int64
	updated time.Time
}

type GitHub struct {
	mu       sync.Mutex
	base     string
	releases []Release
	Lists    atomic.Int64
	Gets     atomic.Int64
	ids      int64
}

func (g *GitHub) upload() assetMeta {
	g.ids++
	return assetMeta{id: g.ids, updated: time.Now().UTC()}
}

func New() *GitHub { return &GitHub{} }

func (g *GitHub) SetBase(base string) {
	g.mu.Lock()
	g.base = strings.TrimRight(base, "/")
	g.mu.Unlock()
}

func (g *GitHub) Add(r Release) {
	if r.Published.IsZero() {
		r.Published = time.Now().UTC()
	}
	files := map[string][]byte{}
	var names []string
	for n, b := range r.Files {
		files[n] = b
		if n != "checksums.txt" {
			names = append(names, n)
		}
	}
	if _, ok := files["checksums.txt"]; !ok {
		sort.Strings(names)
		var sb strings.Builder
		for _, n := range names {
			if n == "release.json" {
				continue
			}
			sum := sha256.Sum256(files[n])
			fmt.Fprintf(&sb, "%s  %s\n", hex.EncodeToString(sum[:]), n)
		}
		files["checksums.txt"] = []byte(sb.String())
	}
	r.Files = files
	g.mu.Lock()
	r.assets = map[string]assetMeta{}
	for n := range files {
		r.assets[n] = g.upload()
	}
	g.releases = slices.DeleteFunc(g.releases, func(x Release) bool { return x.Repo == r.Repo && x.Tag == r.Tag })
	g.releases = append(g.releases, r)
	g.mu.Unlock()
}

func (g *GitHub) Remove(repo, tag string) {
	g.mu.Lock()
	g.releases = slices.DeleteFunc(g.releases, func(x Release) bool { return x.Repo == repo && x.Tag == tag })
	g.mu.Unlock()
}

func (g *GitHub) SetFile(repo, tag, name string, b []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := range g.releases {
		if g.releases[i].Repo == repo && g.releases[i].Tag == tag {
			g.releases[i].Files[name] = b
			g.releases[i].assets[name] = g.upload()
		}
	}
}

func (g *GitHub) LoadDir(dir string) error {
	repos, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, rd := range repos {
		if !rd.IsDir() {
			continue
		}
		tags, err := os.ReadDir(filepath.Join(dir, rd.Name()))
		if err != nil {
			return err
		}
		for _, td := range tags {
			if !td.IsDir() {
				continue
			}
			r := Release{Repo: rd.Name(), Tag: td.Name(), Files: map[string][]byte{}, Prerelease: strings.Contains(td.Name(), "-")}
			ents, err := os.ReadDir(filepath.Join(dir, rd.Name(), td.Name()))
			if err != nil {
				return err
			}
			for _, e := range ents {
				if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				b, err := os.ReadFile(filepath.Join(dir, rd.Name(), td.Name(), e.Name()))
				if err != nil {
					return err
				}
				r.Files[e.Name()] = b
			}
			if info, err := td.Info(); err == nil {
				r.Published = info.ModTime().UTC()
			}
			g.Add(r)
		}
	}
	return nil
}

type ghAsset struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	URL     string    `json:"browser_download_url"`
	Size    int       `json:"size"`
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

func (g *GitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case len(parts) == 4 && parts[0] == "repos" && parts[3] == "releases":
		g.Lists.Add(1)
		g.list(w, r, parts[1], parts[2])
	case len(parts) == 6 && parts[2] == "releases" && parts[3] == "download":
		g.Gets.Add(1)
		g.file(w, parts[1], parts[4], parts[5])
	case len(parts) == 6 && parts[2] == "releases" && parts[3] == "latest" && parts[4] == "download":
		g.Gets.Add(1)
		g.file(w, parts[1], g.latest(parts[1]), parts[5])
	default:
		http.NotFound(w, r)
	}
}

func (g *GitHub) baseURL(r *http.Request) string {
	g.mu.Lock()
	b := g.base
	g.mu.Unlock()
	if b != "" {
		return b
	}
	return "http://" + r.Host
}

func (g *GitHub) list(w http.ResponseWriter, r *http.Request, owner, repo string) {
	base := g.baseURL(r)
	g.mu.Lock()
	var out []ghRelease
	found := false
	for _, rel := range g.releases {
		if rel.Repo != repo {
			continue
		}
		found = true
		gr := ghRelease{Tag: rel.Tag, Draft: rel.Draft, Prerelease: rel.Prerelease, Published: rel.Published,
			Page: base + "/" + owner + "/" + repo + "/releases/tag/" + rel.Tag}
		names := make([]string, 0, len(rel.Files))
		for n := range rel.Files {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			m := rel.assets[n]
			gr.Assets = append(gr.Assets, ghAsset{ID: m.id, Name: n, Size: len(rel.Files[n]), Updated: m.updated,
				URL: base + "/" + owner + "/" + repo + "/releases/download/" + rel.Tag + "/" + n})
		}
		out = append(out, gr)
	}
	g.mu.Unlock()
	if !found {
		out = []ghRelease{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Published.After(out[j].Published) })
	b, _ := json.Marshal(out)
	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func (g *GitHub) latest(repo string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var best Release
	for _, rel := range g.releases {
		if rel.Repo == repo && !rel.Draft && !rel.Prerelease && rel.Published.After(best.Published) {
			best = rel
		}
	}
	return best.Tag
}

func (g *GitHub) file(w http.ResponseWriter, repo, tag, name string) {
	g.mu.Lock()
	var b []byte
	ok := false
	for _, rel := range g.releases {
		if rel.Repo == repo && rel.Tag == tag {
			b, ok = rel.Files[name]
		}
	}
	g.mu.Unlock()
	if !ok {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(b)
}
