package testserver

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/server"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type Options struct {
	ClientTTL     time.Duration
	MaxFileSize   int64
	EnrollRate    int
	LoginAttempts int
	EventsMaxAge  time.Duration
	Plaintext     bool

	BcryptCost int

	Version     string
	ReleasesAPI string
}

type Server struct {
	APIURL     string
	EnrollURL  string
	ConsoleURL string
	CACertPEM  []byte
	AdminCode  string
	SetupCode  string

	store *meta.Store
	clock atomic.Int64
	pin   string
}

func (s *Server) Advance(d time.Duration) { s.clock.Add(int64(d / time.Second)) }

func Start(tb testing.TB, o Options) *Server {
	tb.Helper()
	dir := server.DataDir(tb.TempDir())

	dbURL := metatest.URL(tb)
	s := &Server{}
	mode := "on"
	if o.Plaintext {
		mode = "off"
	}
	cost := o.BcryptCost
	if cost == 0 {
		cost = bcrypt.MinCost
	}

	to := server.HTTPTimeouts{ReadHeader: 5 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan *server.Server, 1)
	done := make(chan error, 1)
	cfg := server.Config{
		DataDir: string(dir), DatabaseURL: dbURL, Hosts: []string{"127.0.0.1", "localhost"},
		APIAddr: "127.0.0.1:0", EnrollAddr: "127.0.0.1:0", ConsoleAddr: "127.0.0.1:0",
		Backend:       backend(tb, dir),
		Encryption:    server.EncryptionOptions{Mode: mode},
		MaxFileSize:   o.MaxFileSize,
		Version:       cmp.Or(o.Version, "testserver"),
		ReleasesAPI:   o.ReleasesAPI,
		NoUpdateCheck: true,
		Logger:        slog.New(slog.DiscardHandler),
		Timeouts:      &server.Timeouts{API: to, Enroll: to, Console: to},
		ShutdownGrace: 50 * time.Millisecond,
		Ready:         func(srv *server.Server) { ready <- srv },
		ClientTTL:     o.ClientTTL, EnrollRate: o.EnrollRate, EventsMaxAge: o.EventsMaxAge,
		LoginAttempts: o.LoginAttempts, BcryptCost: cost,
		Clock: func() time.Time { return time.Now().Add(time.Duration(s.clock.Load()) * time.Second) },
	}
	go func() { done <- server.Run(ctx, cfg) }()
	select {
	case srv := <-ready:
		s.store = srv.Store()
		s.CACertPEM = srv.CA().CertPEM
		s.pin = pki.Fingerprint(srv.CA().Cert)
		s.SetupCode = srv.SetupCode()
		s.APIURL = "https://" + srv.Addr("api").String()
		s.EnrollURL = "https://" + srv.Addr("enroll").String()
		s.ConsoleURL = "https://" + srv.Addr("console").String()
		if err := s.store.EnsureOperator(context.Background(), "admin", true); err != nil {
			cancel()
			tb.Fatalf("testserver: admin: %v", err)
		}
		s.AdminCode = s.CreateEnrollCode(tb, "admin")
	case err := <-done:
		cancel()
		tb.Fatalf("testserver: %v", err)
	}

	tb.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			tb.Errorf("testserver: %v", err)
		}
	})
	return s
}

func (s *Server) CreateEnrollCode(tb testing.TB, user string) string {
	tb.Helper()
	return s.CreateEnrollCodeTTL(tb, user, meta.DefaultEnrollCodeTTL)
}

func (s *Server) CreateEnrollCodeTTL(tb testing.TB, user string, ttl time.Duration) string {
	tb.Helper()
	ctx := context.Background()
	if err := s.store.EnsureOperator(ctx, user, false); err != nil {
		tb.Fatalf("testserver: create user %s: %v", user, err)
	}
	c, secret, err := s.store.CreateEnrollCode(ctx, user, "", ttl, "testserver")
	if err != nil {
		tb.Fatalf("testserver: enrollment code for %s: %v", user, err)
	}
	if err := s.store.Audit(ctx, meta.AuditEntry{Actor: "testserver", Action: "enroll_code.create", Path: c.ID, Allowed: true,
		Reason: "for " + user + ", expires in " + ttl.String()}); err != nil {
		tb.Fatalf("testserver: audit: %v", err)
	}
	return meta.FormatEnrollCode(c.ID, secret, s.pin)
}

type File struct {
	Path  string `json:"path"`
	Owner string `json:"owner"`
	ETag  string `json:"etag"`
	Size  int64  `json:"size"`
	Seq   int64  `json:"seq"`
}

type ConsoleUser struct {
	Username   string
	MustChange bool
	Disabled   bool
	Admin      bool
}

type AuditRow struct {
	ID      int64     `json:"id"`
	TS      time.Time `json:"ts"`
	Actor   string    `json:"actor"`
	Device  string    `json:"device,omitempty"`
	Action  string    `json:"action"`
	Eng     string    `json:"engagement,omitempty"`
	Path    string    `json:"path,omitempty"`
	Allowed bool      `json:"allowed"`
	Reason  string    `json:"reason,omitempty"`
	Group   string    `json:"group"`
}

func (s *Server) CreateEngagementBy(ctx context.Context, id, by string) error {
	return s.store.CreateEngagementBy(ctx, id, by)
}

func (s *Server) SetMember(ctx context.Context, eng, operator, role string) error {
	return s.store.SetMember(ctx, eng, operator, authz.Role(role))
}

func (s *Server) Role(ctx context.Context, eng, operator string) (string, error) {
	r, err := s.store.Role(ctx, eng, operator)
	return string(r), err
}

func (s *Server) Head(ctx context.Context) (int64, error) { return s.store.Head(ctx) }

func (s *Server) Compact(ctx context.Context, eng string, upTo int64) error {
	return s.store.Compact(ctx, eng, upTo)
}

func (s *Server) Snapshot(ctx context.Context, eng string) ([]File, int64, error) {
	fs, head, err := s.store.Snapshot(ctx, eng)
	if err != nil {
		return nil, 0, err
	}
	out := make([]File, len(fs))
	for i, f := range fs {
		out[i] = File{Path: f.Path, Owner: f.Owner, ETag: f.ETag, Size: f.Size, Seq: f.Seq}
	}
	return out, head, nil
}

func (s *Server) GetConsoleUser(ctx context.Context, username string) (ConsoleUser, error) {
	u, err := s.store.GetConsoleUser(ctx, username)
	if err != nil {
		return ConsoleUser{}, err
	}
	return ConsoleUser{Username: u.Username, MustChange: u.MustChange, Disabled: u.Disabled, Admin: u.Admin}, nil
}

func (s *Server) RecentAudit(ctx context.Context, limit int) ([]AuditRow, error) {
	rows, err := s.store.RecentAudit(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]AuditRow, len(rows))
	for i := range rows {
		out[i] = AuditRow(rows[i])
	}
	return out, nil
}

func backend(tb testing.TB, dir server.DataDir) storage.Backend {
	tb.Helper()
	if os.Getenv("SS_TEST_S3") == "" {
		return storage.FS{Root: dir.Blobs()}
	}
	b, err := sharedS3()
	if err != nil {
		tb.Fatalf("s3: %v", err)
	}
	return prefixed{Backend: b, p: "t-" + time.Now().Format("150405") + "-" + strconv.FormatInt(counter.Add(1), 10) + "/"}
}

var counter atomic.Int64

var sharedS3 = sync.OnceValues(func() (*storage.S3, error) {
	return storage.NewS3(context.Background(), storage.S3Config{
		Endpoint:  envOr("SS_TEST_S3_ENDPOINT", "127.0.0.1:9000"),
		AccessKey: envOr("SS_TEST_S3_ACCESS_KEY", "shadowsync"),
		SecretKey: envOr("SS_TEST_S3_SECRET_KEY", "shadowsync-test-secret"),
		Bucket:    envOr("SS_TEST_S3_BUCKET", "ss-test"),
		Region:    "us-east-1",
	})
})

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type prefixed struct {
	storage.Backend
	p string
}

func (b prefixed) Put(ctx context.Context, k string, r io.Reader, n int64) error {
	return b.Backend.Put(ctx, b.p+k, r, n)
}
func (b prefixed) Get(ctx context.Context, k string) (io.ReadCloser, error) {
	return b.Backend.Get(ctx, b.p+k)
}
func (b prefixed) Exists(ctx context.Context, k string) (bool, error) {
	return b.Backend.Exists(ctx, b.p+k)
}
func (b prefixed) Delete(ctx context.Context, k string) error { return b.Backend.Delete(ctx, b.p+k) }
func (b prefixed) List(ctx context.Context, prefix string, fn func(storage.Object) error) error {
	l, ok := b.Backend.(storage.Lister)
	if !ok {
		return errors.New("testserver: storage backend cannot list")
	}
	return l.List(ctx, b.p+prefix, func(o storage.Object) error {
		o.Key = o.Key[len(b.p):]
		return fn(o)
	})
}
