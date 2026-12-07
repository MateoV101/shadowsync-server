package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/releases"

	"github.com/MateoV101/shadowsync-server/internal/api"
	"github.com/MateoV101/shadowsync-server/internal/console"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type Config struct {
	DataDir string

	DatabaseURL string

	Hosts []string

	APIAddr string

	EnrollAddr string

	ConsoleAddr string

	ConsoleCertFile, ConsoleKeyFile string

	Storage string

	S3 storage.S3Config

	Backend storage.Backend

	Encryption EncryptionOptions

	MaxFileSize int64

	MaxUserStorage int64

	GCInterval, GCGrace time.Duration

	ReapDelay time.Duration

	AuditRetention time.Duration

	BroadcastRetention time.Duration

	Version string

	ReleasesAPI   string
	NoUpdateCheck bool
	ReleasesHTTP  *http.Client

	Logger *slog.Logger

	Timeouts *Timeouts

	ShutdownGrace time.Duration

	SetupNotice func(code string)

	Ready func(*Server)

	ClientTTL time.Duration

	ExpiredRenewGrace time.Duration
	EnrollRate        int
	EventsMaxAge      time.Duration
	LoginAttempts     int
	BcryptCost        int
	Clock             func() time.Time
}

type Timeouts struct {
	API, Enroll, Console HTTPTimeouts
}

type HTTPTimeouts struct {
	ReadHeader, Read, Write, Idle time.Duration
}

var DefaultTimeouts = Timeouts{
	API:     HTTPTimeouts{ReadHeader: 10 * time.Second, Read: 10 * time.Minute, Write: 10 * time.Minute, Idle: 2 * time.Minute},
	Enroll:  HTTPTimeouts{ReadHeader: 10 * time.Second, Read: 30 * time.Second, Write: 30 * time.Second},
	Console: HTTPTimeouts{ReadHeader: 10 * time.Second, Read: 30 * time.Second, Write: 30 * time.Second},
}

const S3PlaceholderSecret = "change-me-to-a-long-random-secret"

func (c *Config) Validate() error {
	switch {
	case c.DataDir == "":
		return errors.New("data directory required")
	case c.DatabaseURL == "":
		return errors.New("database URL required (SS_DATABASE_URL)")
	case c.APIAddr == "":
		return errors.New("API listen address required")
	case (c.ConsoleCertFile == "") != (c.ConsoleKeyFile == ""):
		return errors.New("console certificate and key must be set together (SS_CONSOLE_CERT, SS_CONSOLE_KEY)")
	case c.MaxFileSize < 0:
		return fmt.Errorf("max file size %d is negative", c.MaxFileSize)
	case c.MaxUserStorage < 0:
		return fmt.Errorf("max user storage %d is negative", c.MaxUserStorage)
	case c.GCInterval < 0 || c.GCGrace < 0:
		return errors.New("gc interval and grace must not be negative")
	case c.ReapDelay < 0:
		return errors.New("reap delay must not be negative")
	case c.AuditRetention < 0:
		return errors.New("audit retention must not be negative")
	case c.BroadcastRetention < 0:
		return errors.New("broadcast retention must not be negative")
	}
	switch c.Encryption.Mode {
	case "", "auto", "on", "off":
	default:
		return fmt.Errorf("unknown encryption mode %q (auto | on | off)", c.Encryption.Mode)
	}
	if c.Backend != nil {
		return nil
	}
	switch c.Storage {
	case "", "fs":
	case "s3":
		if sk := c.S3.SecretKey; sk == S3PlaceholderSecret || len(sk) < 16 {
			return errors.New("SS_S3_SECRET_KEY is the example placeholder or shorter than 16 characters: set a long random S3_SECRET_KEY in deploy/.env")
		}
	default:
		return fmt.Errorf("unknown storage %q", c.Storage)
	}
	return nil
}

type Server struct {
	cfg       Config
	log       *slog.Logger
	dir       DataDir
	store     *meta.Store
	api       *api.Server
	ca        *pki.CA
	setupCode string
	servers   []*http.Server
	names     []string
	addrs     []net.Addr
	releases  *releases.Watcher
}

func Run(ctx context.Context, cfg Config) error {
	s, err := New(ctx, cfg)
	if err != nil {
		return err
	}
	return s.Serve(ctx)
}

func New(ctx context.Context, cfg Config) (_ *Server, err error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	if cfg.Timeouts == nil {
		t := DefaultTimeouts
		cfg.Timeouts = &t
	}
	s := &Server{cfg: cfg, log: cfg.Logger, dir: DataDir(cfg.DataDir)}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	s.log.Info("starting", "version", cfg.Version)
	created, err := EnsureCA(s.dir, cfg.Hosts)
	if err != nil {
		return nil, fmt.Errorf("bootstrap CA: %w", err)
	}
	if created {
		s.log.Info("created CA and server certificate", "hosts", strings.Join(cfg.Hosts, ","))
	}
	if s.ca, err = pki.LoadCA(s.dir.CA()); err != nil {
		return nil, fmt.Errorf("load CA: %w", err)
	}
	if s.store, err = meta.Open(ctx, cfg.DatabaseURL); err != nil {
		return nil, err
	}
	if cfg.Clock != nil {
		s.store.SetClock(cfg.Clock)
	}
	if s.setupCode, err = console.Bootstrap(ctx, s.store, s.dir.SetupCode()); err != nil {
		return nil, fmt.Errorf("bootstrap console: %w", err)
	}
	if s.setupCode != "" && cfg.SetupNotice != nil {
		cfg.SetupNotice(s.setupCode)
	}
	blobs, err := s.backend(ctx)
	if err != nil {
		return nil, err
	}
	kr, note, err := SetupEncryption(ctx, s.dir, s.store, cfg.Encryption)
	if err != nil {
		return nil, fmt.Errorf("encryption: %w", err)
	}
	if kr != nil {
		blobs = &storage.Encrypted{Inner: blobs, Keys: kr}
		s.log.Info("encryption at rest", "note", note)
	} else {
		s.log.Warn("encryption at rest", "note", note)
	}
	if err := os.MkdirAll(s.dir.Tmp(), 0o700); err != nil {
		return nil, err
	}
	s.releases = releases.New(releases.Config{
		Store: s.store, Version: cfg.Version, APIBase: cfg.ReleasesAPI, HTTP: cfg.ReleasesHTTP,
		Logger: s.log, Now: cfg.Clock,
	})
	cert, err := LoadServerCert(s.dir)
	if err != nil {
		return nil, err
	}
	s.api = api.New(api.Config{
		MaxFileSize: cfg.MaxFileSize, MaxUserStorage: cfg.MaxUserStorage, ClientTTL: cfg.ClientTTL, ExpiredRenewGrace: cfg.ExpiredRenewGrace, EnrollRate: cfg.EnrollRate, EventsMaxAge: cfg.EventsMaxAge,
		TempDir: s.dir.Tmp(), Logger: s.log, Version: cfg.Version, BcryptCost: cfg.BcryptCost,
		ReapDelay: cfg.ReapDelay, AuditRetention: cfg.AuditRetention, BroadcastRetention: cfg.BroadcastRetention,
		Releases: s.releases,
	}, s.store, blobs, s.ca)
	if err := s.api.RecoverJobs(ctx); err != nil {
		return nil, fmt.Errorf("recovering interrupted archive jobs: %w", err)
	}
	if err := s.httpServers(cert); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) backend(ctx context.Context) (storage.Backend, error) {
	if s.cfg.Backend != nil {
		return s.cfg.Backend, nil
	}
	if s.cfg.Storage != "s3" {
		return storage.FS{Root: s.dir.Blobs()}, nil
	}
	b, err := storage.NewS3(ctx, s.cfg.S3)
	if err != nil {
		return nil, fmt.Errorf("s3: %w", err)
	}
	if on, err := b.VersioningEnabled(ctx); err == nil && on {
		s.log.Warn("S3 bucket versioning is on: garbage collection only adds delete markers; add a lifecycle rule that expires noncurrent versions")
	}
	return b, nil
}

func (s *Server) httpServers(cert tls.Certificate) error {
	t := s.cfg.Timeouts
	errLog := slog.NewLogLogger(s.log.Handler(), slog.LevelWarn)
	add := func(name, addr string, h http.Handler, tc *tls.Config, to HTTPTimeouts) {
		s.names = append(s.names, name)
		s.servers = append(s.servers, &http.Server{
			Addr: addr, Handler: h, TLSConfig: tc, ErrorLog: errLog,
			ReadHeaderTimeout: to.ReadHeader, ReadTimeout: to.Read, WriteTimeout: to.Write, IdleTimeout: to.Idle,
		})
	}
	add("api", s.cfg.APIAddr, s.api.APIHandler(), s.api.APITLSConfig(cert), t.API)
	if s.cfg.EnrollAddr != "" {
		add("enroll", s.cfg.EnrollAddr, s.api.EnrollHandler(), s.api.EnrollTLSConfig(cert), t.Enroll)
	}
	if s.cfg.ConsoleAddr != "" {
		ccert := cert
		if s.cfg.ConsoleCertFile != "" {
			var err error
			if ccert, err = tls.LoadX509KeyPair(s.cfg.ConsoleCertFile, s.cfg.ConsoleKeyFile); err != nil {
				return fmt.Errorf("console cert: %w", err)
			}
		}
		grace := s.cfg.GCGrace
		con := console.New(console.Config{
			SetupCodeFile: s.dir.SetupCode(), KeyPin: s.api.KeyPin(), Logger: s.log, LoginAttempts: s.cfg.LoginAttempts,
			EnrollPort: s.enrollPort,
			StorageGC:  func(ctx context.Context) (any, error) { return s.api.GC(ctx, grace) },
			Metrics:    s.api.ConsoleMetrics,
			Jobs:       s.api,
			BcryptCost: s.cfg.BcryptCost,
			Version:    s.cfg.Version,
			Releases:   s.releases,
		}, s.store)
		add("console", s.cfg.ConsoleAddr, con.Handler(),
			&tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{ccert}}, t.Console)
	}
	return nil
}

func (s *Server) Serve(ctx context.Context) error {
	defer s.Close()
	var lc net.ListenConfig
	lns := make([]net.Listener, 0, len(s.servers))
	for _, hs := range s.servers {
		ln, err := lc.Listen(ctx, "tcp", hs.Addr)
		if err != nil {
			for _, l := range lns {
				l.Close()
			}
			return err
		}
		lns = append(lns, ln)
		s.addrs = append(s.addrs, ln.Addr())
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var bg sync.WaitGroup
	if s.cfg.GCInterval > 0 {
		bg.Go(func() { s.api.RunGCLoop(ctx, s.cfg.GCInterval, s.cfg.GCGrace) })
	}
	if !s.cfg.NoUpdateCheck {
		bg.Go(func() { s.releases.Run(ctx) })
	}
	errc := make(chan error, len(s.servers))
	for i, hs := range s.servers {
		s.log.Info("listening", "listener", s.names[i], "addr", lns[i].Addr().String())
		go func() { errc <- hs.ServeTLS(lns[i], "", "") }()
	}
	if s.cfg.Ready != nil {
		s.cfg.Ready(s)
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	stop()
	grace := s.cfg.ShutdownGrace
	if grace <= 0 {
		grace = 10 * time.Second
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), grace)
	defer cancel()
	var down sync.WaitGroup
	for _, hs := range s.servers {
		down.Go(func() {
			_ = hs.Shutdown(shutdown)
			_ = hs.Close()
		})
	}
	down.Wait()
	bg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

func (s *Server) Close() {
	if s.api != nil {
		s.api.Close()
		s.api = nil
	}
	if s.store != nil {
		if err := s.store.Close(); err != nil {
			s.log.Error("closing the metadata store", "err", err)
		}
		s.store = nil
	}
}

func (s *Server) Addr(name string) net.Addr {
	for i, n := range s.names {
		if n == name && i < len(s.addrs) {
			return s.addrs[i]
		}
	}
	return nil
}

func (s *Server) enrollPort() string {
	a := s.Addr("enroll")
	if a == nil {
		return ""
	}
	_, p, err := net.SplitHostPort(a.String())
	if err != nil {
		return ""
	}
	return p
}

func (s *Server) Store() *meta.Store { return s.store }

func (s *Server) CA() *pki.CA { return s.ca }

func (s *Server) SetupCode() string { return s.setupCode }
