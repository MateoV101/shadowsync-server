package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/releases"
	"github.com/MateoV101/shadowsync-server/internal/version"
)

const pluginHeader = "X-SS-Plugin"

func deviceClient(r *http.Request) meta.DeviceClient {
	var c meta.DeviceClient
	if cl, ok := version.ParseUserAgent(r.UserAgent()); ok {
		c.Version, c.Platform = cl.Version, cl.Platform
	}
	c.Plugin = version.Clean(r.Header.Get(pluginHeader))
	return c
}

func (s *Server) serverVersion() string {
	if s.cfg.Version == "" {
		return "dev"
	}
	return s.cfg.Version
}

func (s *Server) clientSummary(r *http.Request) (releases.Summary, releases.Verdict) {
	c := deviceClient(r)
	goos, goarch, _ := strings.Cut(c.Platform, "/")
	if q := r.URL.Query(); q.Get("os") != "" || q.Get("arch") != "" {
		if p := q.Get("os") + "/" + q.Get("arch"); version.ValidPlatform(p) {
			goos, goarch = q.Get("os"), q.Get("arch")
		}
	}
	var cache releases.Cache
	if s.cfg.Releases != nil {
		cache, _ = s.cfg.Releases.Cache(r.Context())
	}
	sum := cache.Summary(s.serverVersion(), goos, goarch)
	return sum, cache.Judge(sum, c.Version)
}

func (s *Server) handleClientVersions(w http.ResponseWriter, r *http.Request) {
	sum, verdict := s.clientSummary(r)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"checked_at": sum.CheckedAt, "server": sum.Server, "min_ss": sum.MinSS,
		"ss": sum.SS, "plugin": sum.Plugin, "client": verdict,
	})
}

type versionsBrief struct {
	Server            string           `json:"server"`
	MinSS             string           `json:"min_ss"`
	RecommendedSS     string           `json:"recommended_ss,omitempty"`
	RecommendedPlugin string           `json:"recommended_plugin,omitempty"`
	CheckedAt         *time.Time       `json:"checked_at,omitempty"`
	Client            releases.Verdict `json:"client"`
}

func (s *Server) versionsBrief(r *http.Request) versionsBrief {
	sum, verdict := s.clientSummary(r)
	b := versionsBrief{Server: sum.Server.Version, MinSS: sum.MinSS, CheckedAt: sum.CheckedAt, Client: verdict}
	if sum.SS != nil {
		b.RecommendedSS = sum.SS.Version
	}
	if sum.Plugin != nil {
		b.RecommendedPlugin = sum.Plugin.Version
	}
	return b
}
