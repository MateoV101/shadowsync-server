package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/releases"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/ratelimit"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type Config struct {
	MaxFileSize int64

	MaxUserStorage int64
	ClientTTL      time.Duration

	ExpiredRenewGrace time.Duration

	EnrollRate int

	EventsMaxAge time.Duration
	TempDir      string
	Logger       *slog.Logger

	Version string

	BcryptCost int

	ReapDelay time.Duration

	AuditRetention time.Duration

	BroadcastRetention time.Duration

	Releases *releases.Watcher
}

type Server struct {
	cfg     Config
	store   *meta.Store
	blobs   storage.Backend
	ca      *pki.CA
	hub     *hub
	limiter *ratelimit.Limiter

	ipLimiter *ratelimit.Limiter

	userLimiter *ratelimit.Limiter

	bcastLimiter  *ratelimit.Limiter
	refusedRL     *ratelimit.Limiter
	authRefusedRL *ratelimit.Limiter
	log           *slog.Logger

	blobMu   sync.RWMutex
	jobsOnce sync.Once
	jobsMu   *jobs

	ctx    context.Context
	cancel context.CancelFunc
	jobWG  sync.WaitGroup

	reapOnce sync.Once
	reapQ    chan reapItem

	seen sync.Map
}

const authRefusedWindow = 15 * time.Minute

func New(cfg Config, store *meta.Store, blobs storage.Backend, ca *pki.CA) *Server {
	if cfg.MaxFileSize == 0 {
		cfg.MaxFileSize = 64 << 20
	}
	if cfg.ClientTTL == 0 {
		cfg.ClientTTL = pki.DefaultClientTTL
	}
	if cfg.ExpiredRenewGrace == 0 {
		cfg.ExpiredRenewGrace = pki.DefaultExpiredRenewGrace
	}
	if cfg.EnrollRate == 0 {
		cfg.EnrollRate = 10
	}
	if cfg.EventsMaxAge == 0 {
		cfg.EventsMaxAge = 10 * time.Minute
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{cfg: cfg, store: store, blobs: blobs, ca: ca, hub: newHub(),
		limiter: ratelimit.New(cfg.EnrollRate, time.Minute), ipLimiter: ratelimit.New(cfg.EnrollRate*10, time.Minute),
		userLimiter: ratelimit.New(cfg.EnrollRate, time.Minute), bcastLimiter: ratelimit.New(BroadcastRate, time.Minute),
		refusedRL: ratelimit.New(1, time.Minute), authRefusedRL: ratelimit.New(1, authRefusedWindow), log: cfg.Logger,
		ctx: ctx, cancel: cancel}
}

func (s *Server) Close() {
	js := s.jobState()
	js.mu.Lock()
	s.cancel()
	js.mu.Unlock()
	s.jobWG.Wait()
}

func (s *Server) APITLSConfig(serverCert tls.Certificate) *tls.Config {
	pool := x509.NewCertPool()
	pool.AddCert(s.ca.Cert)
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
	}
}

func (s *Server) EnrollTLSConfig(serverCert tls.Certificate) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{serverCert}}
}

const maxJSONBody = 1 << 20

func (s *Server) audit(ctx context.Context, e meta.AuditEntry) {
	if err := s.store.Audit(ctx, e); err != nil {
		s.log.Error("audit write failed", "action", e.Action, "actor", e.Actor, "err", err)
	}
}

func quoteETag(e string) string { return `"` + e + `"` }
func unquoteETag(h string) string {
	h = strings.TrimSpace(strings.TrimPrefix(h, "W/"))
	return strings.Trim(h, `"`)
}

func (s *Server) engRole(w http.ResponseWriter, r *http.Request) (string, authz.Role, bool) {
	eng := r.PathValue("eng")
	if !pathnorm.ValidEngagement(eng) {
		httpx.Error(w, http.StatusBadRequest, "invalid engagement id")
		return "", "", false
	}
	role, err := s.store.Role(r.Context(), eng, identity(r).Operator)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "role lookup failed")
		return "", "", false
	}
	if role == "" {

		httpx.Error(w, http.StatusForbidden, "not a member of this engagement")
		return "", "", false
	}

	if st, err := s.store.EngagementState(r.Context(), eng); err == nil && (st.State == meta.StateArchived || st.State == meta.StateRestoring) {
		msg := "engagement " + eng + " is being restored; try again shortly"
		if st.State == meta.StateArchived {
			msg = "engagement " + eng + " was archived on " + st.ArchivedAt.Format("2006-01-02") + "; ask an admin to restore it"
		}
		httpx.Error(w, http.StatusLocked, msg)
		return "", "", false
	}
	return eng, role, true
}

func (s *Server) cleanPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, err := pathnorm.Clean(r.PathValue("path"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	if pathnorm.Ignored(p) {
		httpx.Error(w, http.StatusBadRequest, "local-only path is never synced")
		return "", false
	}
	return p, true
}

type DenyError struct{ Reason string }

func (d *DenyError) Error() string { return d.Reason }

func (s *Server) authorizer(id pki.Identity, role authz.Role, op authz.Op, path string) meta.AuthorizeFunc {
	return func(cur *meta.FileMeta) error {
		o := op
		owner := ""
		if cur != nil && !cur.Deleted {
			owner = cur.Owner
			if o == authz.Create {
				o = authz.Update
			}
		}
		d := authz.Decide(authz.Request{Actor: id.Operator, Role: role, Op: o, Path: path, Owner: owner})
		if !d.Allow {
			return &DenyError{Reason: d.Reason}
		}
		return nil
	}
}

func (s *Server) writeStoreError(w http.ResponseWriter, err error) {
	var de *DenyError
	switch {
	case errors.As(err, &de):
		httpx.Error(w, http.StatusForbidden, de.Reason)
		return
	case errors.Is(err, ErrJobRunning), errors.Is(err, ErrWrongState):
		httpx.Error(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, ErrShuttingDown):
		httpx.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	code, msg, ok := httpx.StatusFor(err)
	if !ok {
		s.log.Error("store error", "err", err)
	}
	httpx.Error(w, code, msg)
}

type seenDevice struct {
	at int64
	c  meta.DeviceClient
}

func (s *Server) touchDevice(ctx context.Context, id string, c meta.DeviceClient) {
	now := time.Now().Unix()
	if v, ok := s.seen.Load(id); ok {
		if last, _ := v.(seenDevice); now-last.at < int64(meta.DeviceSeenEvery/time.Second) && !newClientInfo(last.c, c) {
			return
		}
	}
	s.seen.Store(id, seenDevice{at: now, c: c})
	if err := s.store.TouchDevice(context.WithoutCancel(ctx), id, c); err != nil {
		s.log.Warn("device last seen", "err", err)
	}
}

func newClientInfo(old, c meta.DeviceClient) bool {
	return (c.Version != "" && c.Version != old.Version) || (c.Platform != "" && c.Platform != old.Platform) ||
		(c.Plugin != "" && c.Plugin != old.Plugin)
}
