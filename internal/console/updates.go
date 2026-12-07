package console

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/releases"
	"github.com/MateoV101/shadowsync-server/internal/version"
)

func (c *Console) serverVersion() string {
	if c.cfg.Version == "" {
		return "dev"
	}
	return c.cfg.Version
}

func (c *Console) releaseCache(ctx context.Context) releases.Cache {
	if c.cfg.Releases == nil {
		return releases.Cache{}
	}
	cache, _ := c.cfg.Releases.Cache(ctx)
	return cache
}

func (c *Console) handleVersions(w http.ResponseWriter, r *http.Request) {
	sum := c.releaseCache(r.Context()).Summary(c.serverVersion(), "", "")
	out := map[string]any{
		"server": sum.Server.Version, "server_latest": sum.Server.Latest, "server_latest_page": sum.Server.LatestPage,
		"server_update": sum.Server.UpdateAvailable, "min_ss": sum.MinSS, "checked_at": sum.CheckedAt,
	}
	if sum.SS != nil {
		out["recommended_ss"] = sum.SS.Version
	}
	if sum.Plugin != nil {
		out["recommended_plugin"] = sum.Plugin.Version
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (c *Console) updatesView(ctx context.Context) (map[string]any, error) {
	if c.cfg.Releases == nil {
		return nil, errors.New("update checks aren't available on this server")
	}
	st, err := c.cfg.Releases.Settings(ctx)
	if err != nil {
		return nil, err
	}
	cache := c.releaseCache(ctx)
	sum := cache.Summary(c.serverVersion(), "", "")
	var checked *time.Time
	if !cache.CheckedAt.IsZero() {
		checked = &cache.CheckedAt
	}
	tags := map[string]string{}
	for _, comp := range releases.Components {
		if rs := cache.Repos[comp].Releases; len(rs) > 0 {
			tags[comp] = rs[0].Tag
		}
	}
	return map[string]any{
		"settings": st, "server_version": c.serverVersion(), "min_ss": version.MinClient,
		"checked_at": checked, "last_error": cache.LastError, "latest": cache.Latest(),
		"recommended":   map[string]any{"ss": sum.SS, "plugin": sum.Plugin},
		"server_update": sum.Server.UpdateAvailable, "repos": releases.Repos, "release_site": c.cfg.Releases.Site(), "latest_tags": tags,
	}, nil
}

func (c *Console) handleGetUpdates(w http.ResponseWriter, r *http.Request) {
	v, err := c.updatesView(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (c *Console) handlePutUpdates(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled     bool   `json:"enabled"`
		Owner       string `json:"owner"`
		Prereleases bool   `json:"prereleases"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if c.cfg.Releases == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "update checks aren't available on this server")
		return
	}
	_, err := c.cfg.Releases.SetSettings(r.Context(), releases.Settings{Enabled: req.Enabled, Owner: req.Owner, Prereleases: req.Prereleases})
	detail := "check " + map[bool]string{true: "on", false: "off"}[req.Enabled] + ", owner " + req.Owner
	c.audit(r, "update-settings", "updates", err == nil, detail+" "+errString(err))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	c.handleGetUpdates(w, r)
}

func (c *Console) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	if c.cfg.Releases == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "update checks aren't available on this server")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	_, err := c.cfg.Releases.Check(ctx)
	c.audit(r, "update-check", "updates", err == nil, errString(err))
	c.handleGetUpdates(w, r)
}
