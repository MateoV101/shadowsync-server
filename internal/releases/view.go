package releases

import (
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/version"
)

type Download struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Pick struct {
	Version   string    `json:"version"`
	Page      string    `json:"page,omitempty"`
	Published time.Time `json:"published"`
	MinServer string    `json:"min_server,omitempty"`
	MinSS     string    `json:"min_ss,omitempty"`
	Download  *Download `json:"download,omitempty"`
}

type ServerInfo struct {
	Version         string `json:"version"`
	Latest          string `json:"latest,omitempty"`
	LatestPage      string `json:"latest_page,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
}

type Summary struct {
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Server    ServerInfo `json:"server"`
	MinSS     string     `json:"min_ss"`
	SS        *Pick      `json:"ss,omitempty"`
	Plugin    *Pick      `json:"plugin,omitempty"`
}

type Verdict struct {
	Version         string `json:"version,omitempty"`
	Accepted        bool   `json:"accepted"`
	UpdateAvailable bool   `json:"update_available"`
	Required        bool   `json:"required"`
}

func (c Cache) Summary(server, goos, goarch string) Summary {
	s := Summary{Server: ServerInfo{Version: server}, MinSS: version.MinClient}
	if !c.CheckedAt.IsZero() {
		t := c.CheckedAt
		s.CheckedAt = &t
	}
	sv, svOK := version.Parse(server)
	if rs := c.Repos[Server].Releases; len(rs) > 0 {
		s.Server.Latest, s.Server.LatestPage = rs[0].Version, rs[0].Page
		if lv, ok := version.Parse(rs[0].Version); ok && svOK && version.Compare(lv, sv) > 0 {
			s.Server.UpdateAvailable = true
		}
	}
	for i := range c.Repos[SS].Releases {
		r := &c.Repos[SS].Releases[i]
		if ssCompatible(*r, server, sv, svOK) {
			s.SS = pick(*r, ssAsset(*r, goos, goarch))
			break
		}
	}
	for i := range c.Repos[Plugin].Releases {
		r := c.Repos[Plugin].Releases[i]
		if !serverOK(r, server, svOK) {
			continue
		}
		if s.SS != nil && r.MinSS != "" && !version.AtLeast(s.SS.Version, r.MinSS) {
			continue
		}
		s.Plugin = pick(r, pluginAsset(r))
		break
	}
	return s
}

func (c Cache) Latest() map[string]*Pick {
	out := map[string]*Pick{}
	for _, comp := range Components {
		if rs := c.Repos[comp].Releases; len(rs) > 0 {
			out[comp] = pick(rs[0], nil)
		}
	}
	return out
}

func (c Cache) Judge(s Summary, client string) Verdict {
	v := Verdict{Version: client}
	cv, ok := version.Parse(client)
	if !ok {
		return v
	}
	v.Accepted = version.AtLeast(client, s.MinSS)
	if sv, svOK := version.Parse(s.Server.Version); svOK {
		if cv.Major != sv.Major {
			v.Accepted = false
		}
		for i := range c.Repos[SS].Releases {
			r := &c.Repos[SS].Releases[i]
			if r.Version == cv.String() && r.MinServer != "" && !version.AtLeast(s.Server.Version, r.MinServer) {
				v.Accepted = false
			}
		}
	}
	v.Required = !v.Accepted
	if s.SS != nil {
		if rv, ok := version.Parse(s.SS.Version); ok && (version.Compare(rv, cv) > 0 || !v.Accepted && version.Compare(rv, cv) != 0) {
			v.UpdateAvailable = true
		}
	}
	return v
}

func ssCompatible(r Release, server string, sv version.V, svOK bool) bool {
	v, ok := version.Parse(r.Version)
	if !ok || !version.AtLeast(r.Version, version.MinClient) {
		return false
	}
	if svOK && v.Major != sv.Major {
		return false
	}
	return serverOK(r, server, svOK)
}

func serverOK(r Release, server string, svOK bool) bool {
	return !svOK || r.MinServer == "" || version.AtLeast(server, r.MinServer)
}

func pick(r Release, a *Asset) *Pick {
	p := &Pick{Version: r.Version, Page: r.Page, Published: r.Published, MinServer: r.MinServer, MinSS: r.MinSS}
	if a != nil && a.SHA256 != "" {
		p.Download = &Download{Name: a.Name, URL: a.URL, Size: a.Size, SHA256: a.SHA256}
	}
	return p
}

func ssAsset(r Release, goos, goarch string) *Asset {
	if goos == "" || goarch == "" {
		return nil
	}
	for i, a := range r.Assets {
		for _, ext := range []string{".tar.gz", ".zip"} {
			if strings.HasPrefix(a.Name, "ss_") && strings.HasSuffix(a.Name, "_"+goos+"_"+goarch+ext) {
				return &r.Assets[i]
			}
		}
	}
	return nil
}

func pluginAsset(r Release) *Asset {
	for i, a := range r.Assets {
		if strings.HasPrefix(a.Name, "shadowsync-plugin_") && strings.HasSuffix(a.Name, ".zip") {
			return &r.Assets[i]
		}
	}
	return nil
}
