package console

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base32"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/releases"

	"golang.org/x/crypto/bcrypt"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/ratelimit"
	"github.com/MateoV101/shadowsync-server/internal/secret"
)

//go:embed static
var staticFS embed.FS

const (
	cookieName     = "ss_console"
	MinPasswordLen = 12
	DefaultAdmin   = "admin"
)

type Config struct {
	SetupCodeFile string

	KeyPin string

	EnrollPort func() string

	Session meta.SessionPolicy

	LoginAttempts int
	Logger        *slog.Logger

	StorageGC func(context.Context) (any, error)

	Metrics func(ctx context.Context, refresh bool, keep func(eng string) bool) (any, error)

	Jobs Jobs

	BcryptCost int

	Version  string
	Releases *releases.Watcher
}

type Jobs interface {
	StartJobAny(ctx context.Context, kind, eng, actor string) (any, error)
	GetJobAny(id string) (any, bool)
	ServeExport(w http.ResponseWriter, r *http.Request, id string)
}

type Console struct {
	cfg     Config
	store   *meta.Store
	limiter *ratelimit.Limiter
	setupRL *ratelimit.Limiter
	ipRL    *ratelimit.Limiter
	acctRL  *ratelimit.Limiter
	pwRL    *ratelimit.Limiter
	refused *ratelimit.Limiter
	slow    time.Duration
	log     *slog.Logger
	dummy   []byte
	hashing chan struct{}
	busyFor time.Duration
	turns   [64]chan struct{}
}

const (
	loginWindow  = 15 * time.Minute
	acctDelay    = 2 * time.Second
	maxLoginBody = 8 << 10
	hashWait     = 250 * time.Millisecond
)

func New(cfg Config, store *meta.Store) *Console {
	if cfg.Session.Idle == 0 {
		cfg.Session.Idle = 30 * time.Minute
	}
	if cfg.Session.Absolute == 0 {
		cfg.Session.Absolute = 12 * time.Hour
	}
	if cfg.LoginAttempts == 0 {
		cfg.LoginAttempts = 5
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	dummy, _ := bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), secret.Cost(cfg.BcryptCost))
	return &Console{cfg: cfg, store: store, limiter: ratelimit.New(cfg.LoginAttempts, loginWindow),
		setupRL: ratelimit.New(cfg.LoginAttempts, loginWindow),
		ipRL:    ratelimit.New(cfg.LoginAttempts*4, loginWindow),
		acctRL:  ratelimit.New(cfg.LoginAttempts*4, loginWindow),
		pwRL:    ratelimit.New(cfg.LoginAttempts, loginWindow),
		refused: ratelimit.New(1, loginWindow), slow: acctDelay, log: cfg.Logger, dummy: dummy,
		hashing: make(chan struct{}, runtime.NumCPU()), busyFor: hashWait, turns: newTurns()}
}

func newTurns() (t [64]chan struct{}) {
	for i := range t {
		t[i] = make(chan struct{}, 1)
	}
	return t
}

func (c *Console) acctTurn(ctx context.Context, key string) (func(), bool) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	ch := c.turns[h.Sum32()%uint32(len(c.turns))]
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, true
	case <-ctx.Done():
		return nil, false
	}
}

func (c *Console) acquireHash(ctx context.Context) bool {
	select {
	case c.hashing <- struct{}{}:
		return true
	default:
	}
	t := time.NewTimer(c.busyFor)
	defer t.Stop()
	select {
	case c.hashing <- struct{}{}:
		return true
	case <-t.C:
	case <-ctx.Done():
	}
	return false
}

func (c *Console) releaseHash() { <-c.hashing }

func busy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	httpx.Error(w, http.StatusServiceUnavailable, "the server is busy checking other passwords; try again in a moment")
}

func (c *Console) checkHash(ctx context.Context, hash []byte, pw string) (match, ok bool) {
	if !c.acquireHash(ctx) {
		return false, false
	}
	defer c.releaseHash()
	return bcrypt.CompareHashAndPassword(hash, []byte(pw)) == nil, true
}

var errBusy = errors.New("busy")

func (c *Console) hashPassword(ctx context.Context, pw string) (string, error) {
	if !c.acquireHash(ctx) {
		return "", errBusy
	}
	defer c.releaseHash()
	return secret.HashPassword(pw, c.cfg.BcryptCost)
}

func Bootstrap(ctx context.Context, store *meta.Store, codeFile string) (string, error) {
	need, err := store.SetupNeeded(ctx)
	if err != nil || !need {
		if err == nil && codeFile != "" {
			_ = os.Remove(codeFile)
		}
		return "", err
	}
	code := SetupCode()
	if err := store.SetSetupCode(ctx, code); err != nil {
		return "", err
	}
	if codeFile != "" {
		if err := os.WriteFile(codeFile, []byte(code+"\n"), 0o600); err != nil {
			return "", err
		}
	}
	return code, nil
}

func SetupCode() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	c := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	return c[0:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:16]
}

func ResetPassword(ctx context.Context, store *meta.Store, username string) (string, error) {
	return resetPassword(ctx, store, username, 0)
}

func resetPassword(ctx context.Context, store *meta.Store, username string, cost int) (string, error) {
	pw := secret.RandomPassword()
	h, err := secret.HashPassword(pw, cost)
	if err != nil {
		return "", err
	}
	if err := store.SetTemporaryPassword(ctx, username, h); err != nil {
		return "", err
	}
	return pw, nil
}

const maxJSONBody = 64 << 10

type ctxKey int

const userKey ctxKey = 0

func user(r *http.Request) meta.ConsoleUser {
	u, ok := r.Context().Value(userKey).(meta.ConsoleUser)
	if !ok {
		panic("console: request has no user (handler not wrapped by auth)")
	}
	return u
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
			"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		if strings.HasPrefix(r.URL.Path, "/console/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "https" || u.Host != r.Host {
		return false
	}
	if r.Method != http.MethodDelete && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return false
	}
	return true
}

func (c *Console) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", c.pages())
	mux.Handle("GET /docs", c.docs())
	mux.Handle("GET /docs/", c.docs())

	mux.HandleFunc("POST /console/api/login", c.handleLogin)
	mux.HandleFunc("GET /console/api/setup", c.handleSetupStatus)
	mux.HandleFunc("POST /console/api/setup", c.handleSetup)

	mux.Handle("POST /console/api/logout", c.anyUser(c.handleLogout))
	mux.Handle("GET /console/api/me", c.anyUser(c.handleMe))
	mux.Handle("POST /console/api/password", c.anyUser(c.handlePassword))
	mux.Handle("POST /console/api/tour", c.anyUser(c.handleTour))

	mux.Handle("GET /console/api/engagements", c.member(c.handleListEngagements))
	mux.Handle("GET /console/api/metrics", c.member(c.handleMetrics))

	mux.Handle("GET /console/api/engagements/{eng}/broadcasts", c.member(c.handleBroadcasts))

	mux.Handle("GET /console/api/me/enroll-codes", c.member(c.handleMyEnrollCodes))
	mux.Handle("POST /console/api/me/enroll-codes", c.member(c.handleCreateMyEnrollCode))
	mux.Handle("DELETE /console/api/me/enroll-codes/{id}", c.member(c.handleRevokeMyEnrollCode))

	mux.Handle("GET /console/api/me/devices", c.member(c.handleMyDevices))
	mux.Handle("GET /console/api/me/teams", c.member(c.handleMyTeams))

	mux.Handle("GET /console/api/directory", c.member(c.handleDirectory))
	mux.Handle("GET /console/api/versions", c.member(c.handleVersions))
	mux.Handle("GET /console/api/settings/updates", c.admin(c.handleGetUpdates))
	mux.Handle("GET /console/api/settings/password", c.admin(c.handleGetPasswordPolicy))
	mux.Handle("PUT /console/api/settings/password", c.admin(c.handlePutPasswordPolicy))
	mux.Handle("PUT /console/api/settings/updates", c.admin(c.handlePutUpdates))
	mux.Handle("POST /console/api/settings/updates/check", c.admin(c.handleCheckUpdates))

	mux.Handle("GET /console/api/users", c.admin(c.handleListUsers))
	mux.Handle("POST /console/api/users", c.admin(c.handleCreateUser))
	mux.Handle("POST /console/api/users/{name}/reset", c.admin(c.handleResetUser))
	mux.Handle("POST /console/api/users/{name}/admin", c.admin(c.handleOperatorAdmin))
	mux.Handle("POST /console/api/users/{name}/revoke", c.admin(c.handleRevokeOperator))
	mux.Handle("POST /console/api/users/{name}/unblock", c.admin(c.handleUnblockUser))
	mux.Handle("DELETE /console/api/users/{name}", c.admin(c.handleDeleteUser))
	mux.Handle("GET /console/api/users/{name}/enroll-codes", c.admin(c.handleUserEnrollCodes))
	mux.Handle("POST /console/api/users/{name}/enroll-codes", c.admin(c.handleCreateUserEnrollCode))
	mux.Handle("DELETE /console/api/users/{name}/enroll-codes/{id}", c.admin(c.handleRevokeUserEnrollCode))
	mux.Handle("POST /console/api/engagements", c.member(c.handleCreateEngagement))

	mux.Handle("POST /console/api/members", c.member(c.handleSetMember))
	mux.Handle("DELETE /console/api/members", c.member(c.handleRemoveMember))
	mux.Handle("GET /console/api/devices", c.admin(c.handleListDevices))
	mux.Handle("GET /console/api/enroll-codes", c.admin(c.handleAllEnrollCodes))
	mux.Handle("POST /console/api/devices/{operator}/{id}/revoke", c.admin(c.handleRevokeDevice))
	mux.Handle("GET /console/api/audit", c.admin(c.handleAudit))
	mux.Handle("GET /console/api/audit/page", c.admin(c.handleAuditPage))
	mux.Handle("POST /console/api/maintenance/gc", c.admin(c.handleGC))
	mux.Handle("POST /console/api/engagements/{eng}/{kind}", c.admin(c.handleStartJob))
	mux.Handle("GET /console/api/jobs/{id}", c.admin(c.handleGetJob))
	mux.Handle("GET /console/api/exports/{id}", c.admin(c.handleExport))
	mux.Handle("GET /console/api/teams", c.admin(c.handleListTeams))
	mux.Handle("POST /console/api/teams", c.admin(c.handleCreateTeam))
	mux.Handle("DELETE /console/api/teams/{team}", c.admin(c.handleDeleteTeam))
	mux.Handle("POST /console/api/teams/{team}/members", c.admin(c.handleAddTeamMember))
	mux.Handle("DELETE /console/api/teams/{team}/members/{op}", c.admin(c.handleRemoveTeamMember))

	return securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			httpx.Error(w, http.StatusForbidden, "cross-origin or non-JSON request rejected")
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

func (c *Console) anyUser(h http.HandlerFunc) http.Handler { return c.auth(levelAny, h) }
func (c *Console) member(h http.HandlerFunc) http.Handler  { return c.auth(levelMember, h) }
func (c *Console) admin(h http.HandlerFunc) http.Handler   { return c.auth(levelAdmin, h) }

const (
	levelAny = iota
	levelMember
	levelAdmin
)

func (c *Console) auth(level int, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ck, err := r.Cookie(cookieName)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "login required")
			return
		}
		u, err := c.store.Session(r.Context(), ck.Value, c.cfg.Session)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "login required")
			return
		}
		if level >= levelMember && u.MustChange {
			httpx.Error(w, http.StatusForbidden, "password change required")
			return
		}
		if level >= levelAdmin && !u.Admin {
			httpx.Error(w, http.StatusForbidden, "admins only")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func (c *Console) audit(r *http.Request, action, detail string, ok bool, reason string) {
	actor := "console:?"
	if u, isUser := r.Context().Value(userKey).(meta.ConsoleUser); isUser {
		actor = "console:" + u.Username
	}
	if err := c.store.Audit(r.Context(), meta.AuditEntry{Actor: actor, Action: "console-" + action, Path: detail, Allowed: ok, Reason: reason}); err != nil {

		c.log.Error("audit write failed", "action", "console-"+action, "actor", actor, "err", err)
	}
}

func (c *Console) auditRefused(r *http.Request, action, detail, ip string) {
	if c.refused.Allow(action + "@" + ratelimit.ClientKey(ip)) {
		c.audit(r, action, detail, false, "rate limited from "+ip+"; further refusals from this address in the next 15 minutes are not logged")
	}
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := httpx.ReadBoundedJSON(w, r, v, maxLoginBody)
	switch {
	case err == nil:
		return true
	case errors.Is(err, httpx.ErrTooLarge):
		httpx.Error(w, http.StatusRequestEntityTooLarge, httpx.TooLargeMsg)
	default:
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
	}
	return false
}

func (c *Console) pause(ctx context.Context) {
	t := time.NewTimer(c.slow)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (c *Console) storeError(w http.ResponseWriter, err error) {
	if errors.Is(err, errBusy) {
		busy(w)
		return
	}
	code, msg, ok := httpx.StatusFor(err)
	if !ok {
		c.log.Error("console store error", "err", err)
	}
	httpx.Error(w, code, msg)
}

func (c *Console) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := httpx.RemoteIP(r)
	src := ratelimit.ClientKey(ip)
	ipKey := "fail:" + src
	if !c.ipRL.Allow(ipKey) {
		c.auditRefused(r, "login", "", ip)
		httpx.Error(w, http.StatusTooManyRequests, "too many login attempts; try again later")
		return
	}
	failed := false
	defer func() {
		if !failed {
			c.ipRL.Release(ipKey)
		}
	}()
	var req struct{ Username, Password string }
	if !readBody(w, r, &req) {
		return
	}
	name := meta.Clip(req.Username, meta.MaxAuditName)
	limKey := strings.ToLower(name) + "@" + src
	if !c.limiter.Allow(limKey) {
		c.auditRefused(r, "login", name, ip)
		httpx.Error(w, http.StatusTooManyRequests, "too many login attempts; try again later")
		return
	}
	acctKey := "fail:" + strings.ToLower(name)
	if c.acctRL.Blocked(acctKey) {
		release, ok := c.acctTurn(r.Context(), acctKey)
		if !ok {
			return
		}
		defer release()
		c.pause(r.Context())
		if r.Context().Err() != nil {
			return
		}
	}
	u, err := meta.ConsoleUser{}, meta.ErrBadCredentials
	hash := c.dummy
	if len(req.Username) <= meta.MaxAuditName {
		if u, err = c.store.GetConsoleUser(r.Context(), req.Username); err == nil {
			hash = []byte(u.Hash)
		}
	}
	match, ok := c.checkHash(r.Context(), hash, req.Password)
	if !ok {
		c.limiter.Release(limKey)
		busy(w)
		return
	}
	if len(req.Username) > meta.MaxAuditName || !match || err != nil || u.Disabled {
		failed = true
		c.acctRL.Record(acctKey)
		c.audit(r, "login", name, false, "bad credentials from "+ip)
		httpx.Error(w, http.StatusUnauthorized, meta.ErrBadCredentials.Error())
		return
	}
	c.limiter.Reset(limKey)
	if err := c.startSession(r.Context(), w, u.Username); err != nil {
		c.storeError(w, err)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), userKey, u))
	c.audit(r, "login", u.Username, true, "")
	httpx.WriteJSON(w, http.StatusOK, c.whoami(r, u))
}

func (c *Console) startSession(ctx context.Context, w http.ResponseWriter, username string) error {
	if err := c.store.PruneSessions(ctx, c.cfg.Session); err != nil {
		return err
	}
	tok, err := c.store.CreateSession(ctx, username)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
		MaxAge: int(c.cfg.Session.Absolute / time.Second),
	})
	return nil
}

func (c *Console) handleLogout(w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(cookieName); err == nil {
		_ = c.store.DeleteSession(r.Context(), ck.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "logged out"})
}

func (c *Console) handleMe(w http.ResponseWriter, r *http.Request) {
	u := user(r)
	httpx.WriteJSON(w, http.StatusOK, c.whoami(r, u))
}

func (c *Console) whoami(r *http.Request, u meta.ConsoleUser) map[string]any {
	tour := "pending"
	v, err := c.store.Setting(r.Context(), "tour."+u.Username)
	if err != nil {
		c.log.Error("tour state read failed", "user", u.Username, "err", err)
	} else if s := string(v); s == "done" || s == "never" {
		tour = s
	}
	return map[string]any{"username": u.Username, "must_change": u.MustChange, "admin": u.Admin, "version": c.serverVersion(), "tour": tour, "password_policy": c.passwordPolicy(r.Context())}
}

func (c *Console) handleTour(w http.ResponseWriter, r *http.Request) {
	var req struct {
		State string `json:"state"`
	}
	if !readBody(w, r, &req) {
		return
	}
	if req.State != "done" && req.State != "never" {
		httpx.Error(w, http.StatusBadRequest, `state must be "done" or "never"`)
		return
	}
	if err := c.store.SetSetting(r.Context(), "tour."+user(r).Username, []byte(req.State)); err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"tour": req.State})
}

func (c *Console) handlePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	u, err := c.store.GetConsoleUser(r.Context(), user(r).Username)
	if err != nil {
		c.storeError(w, err)
		return
	}

	pwKey := "pw:" + u.Username
	if !c.pwRL.Allow(pwKey) {
		c.audit(r, "password", u.Username, false, "rate limited from "+httpx.RemoteIP(r))
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts; try again later")
		return
	}
	match, ok := c.checkHash(r.Context(), []byte(u.Hash), req.Current)
	if !ok {
		c.pwRL.Release(pwKey)
		busy(w)
		return
	}
	if !match {
		c.audit(r, "password", u.Username, false, "wrong current password")
		httpx.Error(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	c.pwRL.Reset(pwKey)
	if msg := c.checkPassword(r.Context(), req.New, u.Username); msg != "" {
		httpx.Error(w, http.StatusBadRequest, msg)
		return
	}
	if req.New == req.Current {
		httpx.Error(w, http.StatusBadRequest, "new password must differ from the current one")
		return
	}
	h, err := c.hashPassword(r.Context(), req.New)
	if err != nil {
		c.storeError(w, err)
		return
	}

	if err := c.store.SetConsolePassword(r.Context(), u.Username, h, false); err != nil {
		c.storeError(w, err)
		return
	}
	c.audit(r, "password", u.Username, true, "")
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "password changed; log in again"})
}

func (c *Console) handleRevokeOperator(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == user(r).Username {
		httpx.Error(w, http.StatusBadRequest, "you can't block yourself")
		return
	}
	err := c.store.RevokeUser(r.Context(), name)
	c.audit(r, "revoke-user", name, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (c *Console) handleUnblockUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	err := c.store.UnblockUser(r.Context(), name)
	c.audit(r, "unblock-user", name, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "unblocked"})
}

func (c *Console) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == user(r).Username {
		httpx.Error(w, http.StatusBadRequest, "you can't delete yourself")
		return
	}
	err := c.store.DeleteUser(r.Context(), name)
	c.audit(r, "delete-user", name, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (c *Console) handleListEngagements(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	es, err := c.store.ListEngagements(ctx)
	if err != nil {
		c.storeError(w, err)
		return
	}
	teams, err := c.store.ListTeams(ctx)
	if err != nil {
		c.storeError(w, err)
		return
	}
	type row struct {
		meta.EngagementInfo
		State  string            `json:"state"`
		Teams  map[string]string `json:"teams"`
		Grants []meta.Grant      `json:"grants"`
	}
	me := user(r)
	out := make([]row, 0, len(es))
	for _, e := range es {
		if _, on := e.Members[me.Username]; !me.Admin && !on {
			continue
		}
		rw := row{EngagementInfo: e, Teams: map[string]string{}}
		if st, err := c.store.EngagementState(ctx, e.ID); err == nil {
			rw.State = st.State
		}
		for _, t := range teams {
			if role, ok := t.Engagements[e.ID]; ok {
				rw.Teams[t.Name] = string(role)
			}
		}
		if rw.Grants, err = c.store.Grants(ctx, e.ID); err != nil {
			c.storeError(w, err)
			return
		}
		out = append(out, rw)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (c *Console) handleBroadcasts(w http.ResponseWriter, r *http.Request) {
	eng, me := r.PathValue("eng"), user(r)
	if !me.Admin {
		if role, err := c.store.Role(r.Context(), eng, me.Username); err != nil || role == "" {
			httpx.Error(w, http.StatusForbidden, "not a member of this engagement")
			return
		}
	} else if ok, err := c.store.EngagementExists(r.Context(), eng); err != nil || !ok {
		httpx.Error(w, http.StatusNotFound, "no such engagement")
		return
	}
	after, limit, err := httpx.BroadcastQuery(r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	bs, latest, err := c.store.ListBroadcasts(r.Context(), eng, after, limit)
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, meta.BroadcastList{Broadcasts: bs, Latest: latest})
}

func (c *Console) handleCreateEngagement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string `json:"id"`
		Owner string `json:"owner"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	me := user(r).Username
	if req.Owner != "" && req.Owner != me {
		httpx.Error(w, http.StatusBadRequest, "the creator is the owner; use Change owner afterwards")
		return
	}
	err := c.store.CreateOwnedEngagement(r.Context(), req.ID, me)
	c.audit(r, "create-engagement", req.ID+" owner="+me, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": req.ID, "owner": me})
}

func (c *Console) handleMyDevices(w http.ResponseWriter, r *http.Request) {
	d, err := c.store.Devices(r.Context(), user(r).Username)
	if err != nil {
		c.storeError(w, err)
		return
	}
	if d == nil {
		d = []meta.Device{}
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (c *Console) handleMyTeams(w http.ResponseWriter, r *http.Request) {
	ts, err := c.store.ListTeams(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	me := user(r).Username
	type myTeam struct {
		Name        string                `json:"name"`
		Engagements map[string]authz.Role `json:"engagements"`
		MemberCount int                   `json:"member_count"`
	}
	out := []myTeam{}
	for _, t := range ts {
		if slices.Contains(t.Members, me) {
			out = append(out, myTeam{Name: t.Name, Engagements: t.Engagements, MemberCount: len(t.Members)})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (c *Console) handleListDevices(w http.ResponseWriter, r *http.Request) {
	d, err := c.store.Devices(r.Context(), r.URL.Query().Get("operator"))
	if err != nil {
		c.storeError(w, err)
		return
	}
	if d == nil {
		d = []meta.Device{}
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (c *Console) handleRevokeDevice(w http.ResponseWriter, r *http.Request) {
	op, id := r.PathValue("operator"), r.PathValue("id")
	err := c.store.RevokeDevice(r.Context(), op, id)
	c.audit(r, "revoke-device", op+"/"+id, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

var auditSince = map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

func (c *Console) handleAuditPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := meta.AuditFilter{Text: strings.TrimSpace(q.Get("q")), Eng: q.Get("eng")}
	switch q.Get("result") {
	case "ok":
		t := true
		f.Allowed = &t
	case "denied":
		v := false
		f.Allowed = &v
	}
	switch g := q.Get("group"); g {
	case "", "read", "create", "update", "delete", "auth", "other":
		f.Group = g
	default:
		httpx.Error(w, http.StatusBadRequest, "unknown action group")
		return
	}
	if d, ok := auditSince[q.Get("since")]; ok && d > 0 {
		f.Since = time.Now().Add(-d)
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	rows, total, err := c.store.AuditPage(r.Context(), f, before, limit)
	if err != nil {
		c.storeError(w, err)
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var next int64
	if n := len(rows); n == limit {
		next = rows[n-1].ID
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rows": rows, "total": total, "next": next})
}

func (c *Console) handleAudit(w http.ResponseWriter, r *http.Request) {
	rows, err := c.store.RecentAudit(r.Context(), 300)
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rows)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (c *Console) handleGC(w http.ResponseWriter, r *http.Request) {
	if c.cfg.StorageGC == nil {
		httpx.Error(w, http.StatusNotImplemented, "storage cleanup is not available")
		return
	}
	rep, err := c.cfg.StorageGC(r.Context())
	c.audit(r, "storage-gc", "", err == nil, fmt.Sprint(rep))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}

func (c *Console) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if c.cfg.Metrics == nil {
		httpx.Error(w, http.StatusNotImplemented, "metrics are not available")
		return
	}
	me := user(r)
	var keep func(string) bool
	if !me.Admin {
		es, err := c.store.ListEngagements(r.Context())
		if err != nil {
			c.storeError(w, err)
			return
		}
		mine := map[string]bool{}
		for _, e := range es {
			if _, on := e.Members[me.Username]; on {
				mine[e.ID] = true
			}
		}
		keep = func(id string) bool { return mine[id] }
	}

	m, err := c.cfg.Metrics(r.Context(), me.Admin && r.URL.Query().Get("refresh") == "1", keep)
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (c *Console) handleStartJob(w http.ResponseWriter, r *http.Request) {
	kind, eng := r.PathValue("kind"), r.PathValue("eng")
	if kind != "archive" && kind != "restore" && kind != "export" {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	if c.cfg.Jobs == nil {
		httpx.Error(w, http.StatusNotImplemented, "archiving is not available")
		return
	}
	u, _ := r.Context().Value(userKey).(meta.ConsoleUser)
	j, err := c.cfg.Jobs.StartJobAny(r.Context(), kind, eng, "console:"+u.Username)
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	c.audit(r, kind, eng, err == nil, reason)
	switch {
	case errors.Is(err, meta.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "no such engagement")
	case err != nil:
		httpx.Error(w, http.StatusConflict, err.Error())
	default:
		httpx.WriteJSON(w, http.StatusAccepted, j)
	}
}

func (c *Console) handleGetJob(w http.ResponseWriter, r *http.Request) {
	if c.cfg.Jobs == nil {
		httpx.Error(w, http.StatusNotImplemented, "archiving is not available")
		return
	}
	j, ok := c.cfg.Jobs.GetJobAny(r.PathValue("id"))
	if !ok {
		httpx.Error(w, http.StatusNotFound, "no such job")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, j)
}

func (c *Console) handleExport(w http.ResponseWriter, r *http.Request) {
	if c.cfg.Jobs == nil {
		httpx.Error(w, http.StatusNotImplemented, "archiving is not available")
		return
	}
	c.audit(r, "export-download", r.PathValue("id"), true, "")
	c.cfg.Jobs.ServeExport(w, r, r.PathValue("id"))
}
