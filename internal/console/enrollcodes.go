package console

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
)

type createCodeRequest struct {
	DeviceName string `json:"device_name"`

	TTL string `json:"ttl"`
}

type createCodeResponse struct {
	meta.EnrollCode
	Code       string `json:"code"`
	TTLSeconds int64  `json:"ttl_seconds"`

	EnrollURL string `json:"enroll_url"`
	Command   string `json:"command"`
}

func (c *Console) handleMyEnrollCodes(w http.ResponseWriter, r *http.Request) {
	c.listEnrollCodes(w, r, user(r).Username)
}

func (c *Console) handleCreateMyEnrollCode(w http.ResponseWriter, r *http.Request) {
	c.createEnrollCode(w, r, user(r).Username)
}

func (c *Console) handleRevokeMyEnrollCode(w http.ResponseWriter, r *http.Request) {
	c.revokeEnrollCode(w, r, user(r).Username)
}

func (c *Console) handleUserEnrollCodes(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := c.store.GetOperator(r.Context(), name); err != nil {
		c.storeError(w, err)
		return
	}
	c.listEnrollCodes(w, r, name)
}

func (c *Console) handleAllEnrollCodes(w http.ResponseWriter, r *http.Request) {
	codes, err := c.store.AllPendingEnrollCodes(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, codes)
}

func (c *Console) handleCreateUserEnrollCode(w http.ResponseWriter, r *http.Request) {
	c.createEnrollCode(w, r, r.PathValue("name"))
}

func (c *Console) handleRevokeUserEnrollCode(w http.ResponseWriter, r *http.Request) {
	c.revokeEnrollCode(w, r, r.PathValue("name"))
}

func (c *Console) listEnrollCodes(w http.ResponseWriter, r *http.Request, name string) {
	codes, err := c.store.PendingEnrollCodes(r.Context(), name)
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, codes)
}

func (c *Console) createEnrollCode(w http.ResponseWriter, r *http.Request, name string) {
	var req createCodeRequest
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ttl := meta.DefaultEnrollCodeTTL
	if s := strings.TrimSpace(req.TTL); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < meta.MinEnrollCodeTTL || d > meta.MaxEnrollCodeTTL {
			httpx.Error(w, http.StatusBadRequest, "ttl must be a duration from 1m to 24h, like 15m or 2h")
			return
		}
		ttl = d
	}
	me := user(r).Username
	code, secret, err := c.store.CreateEnrollCode(r.Context(), name, req.DeviceName, ttl, "console:"+me)
	reason := "for " + name + ", expires in " + ttl.String()
	if code.DeviceName != "" {
		reason += ", device " + code.DeviceName
	}
	if err != nil {
		reason = "for " + name + ": " + err.Error()
	}
	c.auditCode(r, "enroll_code.create", code.ID, err == nil, reason)
	if err != nil {
		c.storeError(w, err)
		return
	}
	full := meta.FormatEnrollCode(code.ID, secret, c.cfg.KeyPin)
	out := createCodeResponse{EnrollCode: code, Code: full, TTLSeconds: int64(ttl / time.Second), EnrollURL: c.enrollURL(r)}
	if out.EnrollURL != "" {
		out.Command = "ss login " + out.EnrollURL + " " + full
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (c *Console) revokeEnrollCode(w http.ResponseWriter, r *http.Request, name string) {
	id := r.PathValue("id")
	err := c.store.RevokeEnrollCode(r.Context(), name, id)
	c.auditCode(r, "enroll_code.revoke", id, err == nil, "code of "+name+errSuffix(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func errSuffix(err error) string {
	if err == nil {
		return ""
	}
	return ": " + err.Error()
}

func (c *Console) auditCode(r *http.Request, action, id string, ok bool, reason string) {
	actor := "console:" + user(r).Username
	if err := c.store.Audit(r.Context(), meta.AuditEntry{Actor: actor, Action: action, Path: id, Allowed: ok, Reason: reason}); err != nil {
		c.log.Error("audit write failed", "action", action, "actor", actor, "err", err)
	}
}

func (c *Console) enrollURL(r *http.Request) string {
	if c.cfg.EnrollPort == nil {
		return ""
	}
	port := c.cfg.EnrollPort()
	if port == "" {
		return ""
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")

	if host == "" || strings.Trim(host, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-:") != "" {
		return ""
	}
	return "https://" + net.JoinHostPort(host, port)
}
