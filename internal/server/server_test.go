package server

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestValidate(t *testing.T) {
	t.Parallel()
	ok := Config{DataDir: "d", DatabaseURL: "postgres://x", APIAddr: ":8443"}
	for name, tc := range map[string]struct {
		mut  func(*Config)
		want string
	}{
		"minimal":          {func(*Config) {}, ""},
		"no data dir":      {func(c *Config) { c.DataDir = "" }, "data directory"},
		"no database":      {func(c *Config) { c.DatabaseURL = "" }, "database URL"},
		"no api addr":      {func(c *Config) { c.APIAddr = "" }, "API listen address"},
		"half console tls": {func(c *Config) { c.ConsoleCertFile = "c.pem" }, "together"},
		"negative size":    {func(c *Config) { c.MaxFileSize = -1 }, "negative"},
		"negative gc":      {func(c *Config) { c.GCInterval = -time.Second }, "negative"},
		"negative reap":    {func(c *Config) { c.ReapDelay = -time.Second }, "reap delay"},
		"negative audit":   {func(c *Config) { c.AuditRetention = -time.Second }, "audit retention"},
		"bad encryption":   {func(c *Config) { c.Encryption.Mode = "maybe" }, "encryption mode"},
		"bad storage":      {func(c *Config) { c.Storage = "tape" }, "unknown storage"},
		"s3 placeholder": {func(c *Config) {
			c.Storage, c.S3.SecretKey = "s3", S3PlaceholderSecret
		}, "placeholder"},
		"s3 short secret": {func(c *Config) { c.Storage, c.S3.SecretKey = "s3", "short" }, "placeholder"},
		"s3 ok":           {func(c *Config) { c.Storage, c.S3.SecretKey = "s3", "a-long-random-secret-value" }, ""},
	} {
		c := ok
		tc.mut(&c)
		err := c.Validate()
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestRunLifecycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbURL := metatest.URL(t)
	for i := range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		ready := make(chan *Server, 1)
		done := make(chan error, 1)
		var setup string
		go func() {
			done <- Run(ctx, Config{
				DataDir: dir, DatabaseURL: dbURL, Hosts: []string{"127.0.0.1"},
				APIAddr: "127.0.0.1:0", EnrollAddr: "127.0.0.1:0", ConsoleAddr: "127.0.0.1:0",
				Encryption: EncryptionOptions{Mode: "on"}, BcryptCost: 4,
				Logger:      slog.New(slog.DiscardHandler),
				SetupNotice: func(code string) { setup = code },
				Ready:       func(s *Server) { ready <- s },
			})
		}()
		select {
		case s := <-ready:
			for _, l := range []string{"api", "enroll", "console"} {
				if s.Addr(l) == nil {
					t.Fatalf("start %d: no %s listener", i, l)
				}
			}
			if setup == "" || s.SetupCode() != setup {
				t.Fatalf("start %d: setup code %q / %q", i, setup, s.SetupCode())
			}
		case err := <-done:
			t.Fatalf("start %d: %v", i, err)
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("start %d: shutdown: %v", i, err)
		}
	}
}
