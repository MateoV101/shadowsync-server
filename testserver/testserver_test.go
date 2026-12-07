package testserver

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func TestStartAndHelpers(t *testing.T) {
	t.Parallel()
	s := Start(t, Options{})
	if s.AdminCode == "" || s.SetupCode == "" || len(s.CACertPEM) == 0 {
		t.Fatalf("missing codes or CA: %+v", s)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(s.CACertPEM)
	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	resp, err := hc.Get(s.EnrollURL + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	var health struct{ Status, Version string }
	err = json.NewDecoder(resp.Body).Decode(&health)
	resp.Body.Close()
	if err != nil || health.Status != "ok" || health.Version != "testserver" {
		t.Fatalf("health: %+v %v", health, err)
	}
	if resp, err := hc.Get(s.ConsoleURL + "/console/api/setup"); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}

	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"lead", "alice"} {
		must(s.store.EnsureOperator(ctx, op, false))
	}
	must(s.CreateEngagementBy(ctx, "acme", "lead"))
	must(s.SetMember(ctx, "acme", "lead", "lead"))
	must(s.SetMember(ctx, "acme", "alice", "viewer"))
	if r, err := s.Role(ctx, "acme", "alice"); err != nil || r != "viewer" {
		t.Fatalf("role %q %v", r, err)
	}
	head, err := s.Head(ctx)
	must(err)
	must(s.Compact(ctx, "acme", head))
	files, _, err := s.Snapshot(ctx, "acme")
	if err != nil || len(files) != 0 {
		t.Fatalf("snapshot %v %v", files, err)
	}
	if _, err := s.GetConsoleUser(ctx, "nobody"); err == nil {
		t.Fatal("unknown console user found")
	}
	if _, err := s.RecentAudit(ctx, 10); err != nil {
		t.Fatal(err)
	}
}

func TestTeardownWithOpenStream(t *testing.T) {
	var start time.Time
	streamCtx, stopStream := context.WithCancel(context.Background())
	defer stopStream()
	t.Run("serve", func(t *testing.T) {
		s := Start(t, Options{})
		creds, err := client.Login(context.Background(), s.EnrollURL, s.AdminCode, "")
		if err != nil {
			t.Fatal(err)
		}
		c, err := client.New(s.APIURL, creds)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.CreateEngagement(context.Background(), "acme"); err != nil {
			t.Fatal(err)
		}
		live := make(chan struct{}, 1)
		go func() {
			_ = c.Events(streamCtx, "acme", time.Minute, func(name string) {
				if name == "hello" {
					select {
					case live <- struct{}{}:
					default:
					}
				}
			})
		}()
		select {
		case <-live:
		case <-time.After(5 * time.Second):
			t.Fatal("event stream never opened")
		}
		start = time.Now()
	})
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("teardown with an open stream took %s", d)
	}
}

func TestEnrollCodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := Start(t, Options{})
	code := s.CreateEnrollCode(t, "alice")
	creds, err := client.Login(ctx, s.EnrollURL, code, "")
	if err != nil || creds.Operator != "alice" {
		t.Fatalf("login with code: %+v %v", creds, err)
	}
	if _, err := client.Login(ctx, s.EnrollURL, code, ""); client.CodeOf(err) != "enroll_code_used" {
		t.Fatalf("second use: %v", err)
	}
	short := s.CreateEnrollCodeTTL(t, "bob", time.Minute)
	s.Advance(2 * time.Minute)
	if _, err := client.Login(ctx, s.EnrollURL, short, ""); client.CodeOf(err) != "enroll_code_expired" {
		t.Fatalf("expired code: %v", err)
	}

	if admin, err := client.Login(ctx, s.EnrollURL, s.AdminCode, ""); err != nil || admin.Operator != "admin" {
		t.Fatalf("admin code: %+v %v", admin, err)
	}
}
