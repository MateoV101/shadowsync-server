package e2e

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/MateoV101/shadowsync-server/internal/api"
	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/console"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/releases"
	"github.com/MateoV101/shadowsync-server/internal/server"
	"github.com/MateoV101/shadowsync-server/internal/storage"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

type Harness struct {
	t           *testing.T
	Dir         server.DataDir
	APIURL      string
	EnrollURL   string
	Store       *meta.Store
	CA          *pki.CA
	Blobs       *FlakyBackend
	ServerBlobs storage.Backend
	Server      *api.Server
	Admin       *client.Client
	clock       atomic.Int64

	Console    *console.Console
	ConsoleURL string
	SetupCode  string
	Releases   *releases.Watcher
}

type Options struct {
	ClientTTL     time.Duration
	MaxFileSize   int64
	EnrollRate    int
	Session       meta.SessionPolicy
	LoginAttempts int
	EventsMaxAge  time.Duration
	Plaintext     bool

	ExpiredRenewGrace time.Duration

	Reap      bool
	ReapDelay time.Duration

	Version     string
	ReleasesAPI string
}

type FlakyBackend struct {
	storage.Backend
	Fail     atomic.Bool
	FailList atomic.Bool

	PutHook atomic.Pointer[func(key string) error]
	GetHook atomic.Pointer[func(key string, rc io.ReadCloser) io.ReadCloser]

	BeforeGet atomic.Pointer[func(key string)]
}

var errInjected = errors.New("injected storage failure")

func (f *FlakyBackend) Put(ctx context.Context, k string, r io.Reader, n int64) error {
	if f.Fail.Load() {
		return errInjected
	}
	if h := f.PutHook.Load(); h != nil {
		if err := (*h)(k); err != nil {
			return err
		}
	}
	return f.Backend.Put(ctx, k, r, n)
}

func (f *FlakyBackend) Get(ctx context.Context, k string) (io.ReadCloser, error) {
	if f.Fail.Load() {
		return nil, errInjected
	}
	if h := f.BeforeGet.Load(); h != nil {
		(*h)(k)
	}
	rc, err := f.Backend.Get(ctx, k)
	if h := f.GetHook.Load(); h != nil && err == nil {
		rc = (*h)(k, rc)
	}
	return rc, err
}

func (f *FlakyBackend) Exists(ctx context.Context, k string) (bool, error) {
	if f.Fail.Load() {
		return false, errInjected
	}
	return f.Backend.Exists(ctx, k)
}

func (f *FlakyBackend) List(ctx context.Context, prefix string, fn func(storage.Object) error) error {
	if f.Fail.Load() || f.FailList.Load() {
		return errInjected
	}
	return f.Backend.(storage.Lister).List(ctx, prefix, fn)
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
	return b.Backend.(storage.Lister).List(ctx, b.p+prefix, func(o storage.Object) error {
		o.Key = strings.TrimPrefix(o.Key, b.p)
		return fn(o)
	})
}

const testBcryptCost = bcrypt.MinCost

func backend(t *testing.T, dir server.DataDir) storage.Backend {
	t.Helper()
	if os.Getenv("SS_TEST_S3") == "" {
		return storage.FS{Root: dir.Blobs()}
	}

	b, err := sharedS3()
	if err != nil {
		t.Fatalf("s3: %v", err)
	}
	return prefixed{Backend: b, p: "t-" + randomSuffix() + "/"}
}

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

var suffixCounter atomic.Int64

func randomSuffix() string {
	return time.Now().Format("150405") + "-" + itoa(suffixCounter.Add(1))
}

func itoa(n int64) string { return fmtInt(n) }

func fmtInt(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func listenTLS(t *testing.T, h http.Handler, cfg *tls.Config) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go func() { _ = hs.Serve(tls.NewListener(ln, cfg)) }()
	t.Cleanup(func() { _ = hs.Close() })
	return "https://" + ln.Addr().String()
}

func Start(t *testing.T, o Options) *Harness {
	t.Helper()
	ctx := context.Background()
	dir := server.DataDir(t.TempDir())
	dbURL := metatest.URL(t)
	if _, err := server.EnsureCA(dir, []string{"127.0.0.1", "localhost"}); err != nil {
		t.Fatal(err)
	}
	ca, err := pki.LoadCA(dir.CA())
	if err != nil {
		t.Fatal(err)
	}
	store, err := meta.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	h := &Harness{t: t, Dir: dir, Store: store, CA: ca}
	store.SetClock(func() time.Time { return time.Now().Add(time.Duration(h.clock.Load()) * time.Second) })

	h.Blobs = &FlakyBackend{Backend: backend(t, dir)}
	h.ServerBlobs = h.Blobs
	mode := "on"
	if o.Plaintext {
		mode = "off"
	}
	kr, _, err := server.SetupEncryption(ctx, dir, store, server.EncryptionOptions{Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	if kr != nil {
		h.ServerBlobs = &storage.Encrypted{Inner: h.Blobs, Keys: kr}
	}
	_ = os.MkdirAll(dir.Tmp(), 0o700)
	h.Releases = releases.New(releases.Config{Store: store, Version: o.Version, APIBase: o.ReleasesAPI})
	h.Server = api.New(api.Config{
		ClientTTL: o.ClientTTL, ExpiredRenewGrace: o.ExpiredRenewGrace, MaxFileSize: o.MaxFileSize, EnrollRate: o.EnrollRate, EventsMaxAge: o.EventsMaxAge, TempDir: dir.Tmp(),
		BcryptCost: testBcryptCost, Logger: slog.New(slog.DiscardHandler), ReapDelay: reapDelay(o),
		Version: o.Version, Releases: h.Releases,
	}, store, h.ServerBlobs, ca)
	t.Cleanup(h.Server.Close)
	cert, err := server.LoadServerCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.APIURL = listenTLS(t, h.Server.APIHandler(), h.Server.APITLSConfig(cert))
	h.EnrollURL = listenTLS(t, h.Server.EnrollHandler(), h.Server.EnrollTLSConfig(cert))
	code, err := console.Bootstrap(ctx, store, dir.SetupCode())
	if err != nil {
		t.Fatal(err)
	}
	h.SetupCode = code
	enrollPort := h.EnrollURL[strings.LastIndex(h.EnrollURL, ":")+1:]
	h.Console = console.New(console.Config{SetupCodeFile: dir.SetupCode(), KeyPin: h.Server.KeyPin(),
		EnrollPort: func() string { return enrollPort },
		Session:    o.Session, LoginAttempts: o.LoginAttempts, BcryptCost: testBcryptCost,
		StorageGC: func(ctx context.Context) (any, error) { return h.Server.GC(ctx, 0) },
		Metrics:   h.Server.ConsoleMetrics, Jobs: h.Server, Version: o.Version, Releases: h.Releases}, store)
	h.ConsoleURL = listenTLS(t, h.Console.Handler(), &tls.Config{Certificates: []tls.Certificate{cert}})
	h.Admin = h.Device("admin", true)
	return h
}

func (h *Harness) Advance(d time.Duration) { h.clock.Add(int64(d / time.Second)) }

func (h *Harness) DeviceCode(op string) string {
	h.t.Helper()
	code, secret, err := h.Store.CreateEnrollCode(context.Background(), op, "", time.Hour, "test")
	must(h.t, err)
	return meta.FormatEnrollCode(code.ID, secret, h.Server.KeyPin())
}

func (h *Harness) Device(op string, admin bool) *client.Client {
	h.t.Helper()
	must(h.t, h.Store.EnsureOperator(context.Background(), op, admin))
	return h.LoginCode(h.DeviceCode(op))
}

func (h *Harness) LoginCode(code string) *client.Client {
	h.t.Helper()
	creds, err := client.Login(context.Background(), h.EnrollURL, code, "")
	if err != nil {
		h.t.Fatalf("login: %v", err)
	}
	c, err := client.New(h.APIURL, creds)
	if err != nil {
		h.t.Fatal(err)
	}
	return c
}

func (h *Harness) Engagement(eng string, operators ...string) (lead *client.Client, ops map[string]*client.Client) {
	h.t.Helper()
	ctx := context.Background()
	lead = h.Device("lead", false)
	must(h.t, lead.CreateEngagement(ctx, eng))
	ops = map[string]*client.Client{}
	for _, op := range operators {
		ops[op] = h.EnrollMember(lead, eng, op)
	}
	return lead, ops
}

func (h *Harness) EnrollMember(by *client.Client, eng, op string) *client.Client {
	h.t.Helper()
	must(h.t, h.Store.EnsureOperator(context.Background(), op, false))
	must(h.t, by.SetMember(context.Background(), eng, op, string(authz.RoleOperator)))
	return h.LoginCode(h.DeviceCode(op))
}

func (h *Harness) NewDevice(self *client.Client) *client.Client {
	h.t.Helper()
	return h.LoginCode(h.DeviceCode(self.Credentials().Operator))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantStatus(t *testing.T, err error, code int, what string) {
	t.Helper()
	if got := client.StatusOf(err); got != code {
		t.Fatalf("%s: got status %d (%v), want %d", what, got, err, code)
	}
}

func rawClient(caPEM []byte, certs ...tls.Certificate) *http.Client {
	pool := x509Pool(caPEM)
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: pool, Certificates: certs, MinVersion: tls.VersionTLS13,
	}}}
}

func (h *Harness) ownedEngagement(t *testing.T, eng, owner string) {
	t.Helper()
	must(t, h.Store.CreateEngagementBy(context.Background(), eng, owner))
	must(t, h.Store.SetMember(context.Background(), eng, owner, authz.RoleLead))
}

func (h *Harness) auditRows(t *testing.T) string {
	t.Helper()
	rows, err := h.Store.RecentAudit(context.Background(), 1000)
	must(t, err)
	b, _ := json.Marshal(rows)
	return string(b)
}

func reapDelay(o Options) time.Duration {
	if o.Reap {
		return o.ReapDelay
	}
	return -1
}
