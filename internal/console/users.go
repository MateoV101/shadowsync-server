package console

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/ratelimit"
	"github.com/MateoV101/shadowsync-server/internal/secret"
)

func (c *Console) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	need, err := c.store.SetupNeeded(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"needed": need})
}

func (c *Console) handleSetup(w http.ResponseWriter, r *http.Request) {
	ip := httpx.RemoteIP(r)
	src := ratelimit.ClientKey(ip)
	if !c.setupRL.Allow(src) {
		c.auditRefused(r, "setup", "", ip)
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts; try again later")
		return
	}
	var req struct{ Code, Username, Password string }
	if !readBody(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if err := c.store.SetupPrecheck(r.Context(), req.Code); err != nil {
		c.audit(r, "setup", meta.Clip(req.Username, meta.MaxAuditName), false, meta.Clip(errString(err), 256)+" from "+ip)
		c.storeError(w, err)
		return
	}
	if msg := c.checkPassword(r.Context(), req.Password, req.Username); msg != "" {
		httpx.Error(w, http.StatusBadRequest, msg)
		return
	}
	h, err := c.hashPassword(r.Context(), req.Password)
	if errors.Is(err, errBusy) {
		c.setupRL.Release(src)
		busy(w)
		return
	}
	if err == nil {
		err = c.store.CompleteSetup(r.Context(), req.Code, req.Username, h)
	}
	c.audit(r, "setup", meta.Clip(req.Username, meta.MaxAuditName), err == nil, meta.Clip(errString(err), 256)+" from "+ip)
	if err != nil {
		c.storeError(w, err)
		return
	}
	c.setupRL.Reset(src)
	if c.cfg.SetupCodeFile != "" {
		_ = os.Remove(c.cfg.SetupCodeFile)
	}
	if err := c.startSession(r.Context(), w, req.Username); err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"username": req.Username, "must_change": false, "admin": true, "tour": "pending"})
}

func (c *Console) handleListUsers(w http.ResponseWriter, r *http.Request) {
	us, err := c.store.ListUsers(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, us)
}

func (c *Console) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string `json:"name"`
		Admin bool   `json:"admin"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	pw := secret.RandomPassword()
	h, err := c.hashPassword(r.Context(), pw)
	if err == nil {
		err = c.store.CreateUser(r.Context(), strings.TrimSpace(req.Name), h, req.Admin)
	}
	c.audit(r, "create-user", req.Name, err == nil, map[bool]string{true: "admin", false: "member"}[req.Admin]+" "+errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"name": req.Name, "admin": req.Admin, "temporary_password": pw})
}

func (c *Console) handleResetUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == user(r).Username {
		httpx.Error(w, http.StatusBadRequest, "change your own password under Account")
		return
	}
	pw, err := resetPassword(r.Context(), c.store, name, c.cfg.BcryptCost)
	c.audit(r, "reset-password", name, err == nil, errString(err))
	if errors.Is(err, meta.ErrRevoked) {
		httpx.Error(w, http.StatusConflict, "this user was deleted")
		return
	}
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"name": name, "temporary_password": pw})
}
