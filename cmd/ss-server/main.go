package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/console"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/server"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

var version = "dev"

func buildVersion() string {
	if version != "dev" && version != "" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var rev, dirty string
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if rev != "" {
		return "dev-" + rev + dirty
	}
	return "dev"
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "version", "--version", "-version":
		fmt.Println("ss-server", buildVersion())
		return
	case "serve":
		err = cmdServe(os.Args[2:])
	case "reset-password":
		err = cmdResetPassword(os.Args[2:])
	case "setup-code":
		err = cmdSetupCode(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: ss-server serve | reset-password --user NAME | setup-code | version [flags]")
	os.Exit(2)
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func dbFlag(fs *flag.FlagSet) *string {
	return fs.String("db", os.Getenv("SS_DATABASE_URL"), "Postgres URL, postgres://user:password@host:5432/db (env SS_DATABASE_URL)")
}

func needDB(u string) error {
	if u == "" {
		return errors.New("no database: pass --db postgres://... or set SS_DATABASE_URL")
	}
	return nil
}

func cmdResetPassword(args []string) error {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	data := fs.String("data", env("SS_DATA", "./ss-data"), "data directory")
	user := fs.String("user", console.DefaultAdmin, "user whose password to reset")
	db := dbFlag(fs)
	_ = fs.Parse(args)
	if err := needDB(*db); err != nil {
		return err
	}
	dir := server.DataDir(*data)
	ctx := context.Background()
	store, err := meta.Open(ctx, *db)
	if err != nil {
		return err
	}
	defer store.Close()
	if need, err := store.SetupNeeded(ctx); err != nil {
		return err
	} else if need {
		code, err := console.Bootstrap(ctx, store, dir.SetupCode())
		if err != nil {
			return err
		}
		fmt.Printf("No admin has been set up yet. Open the console and use this setup code: %s\n", code)
		return nil
	}
	pw, err := console.ResetPassword(ctx, store, *user)
	if errors.Is(err, meta.ErrNotFound) {
		return fmt.Errorf("no user %q (pass --user NAME)", *user)
	}
	if err != nil {
		return err
	}
	if err := store.Audit(ctx, meta.AuditEntry{Actor: "local:ss-server", Action: "reset-password", Path: *user, Allowed: true, Reason: "local recovery command"}); err != nil {

		fmt.Fprintln(os.Stderr, "warning: could not write the audit record:", err)
	}
	fmt.Printf("Temporary password for %q: %s\nThey must choose a new password at the next sign-in. Their sessions have ended.\n", *user, pw)
	return nil
}

func cmdSetupCode(args []string) error {
	fs := flag.NewFlagSet("setup-code", flag.ExitOnError)
	data := fs.String("data", env("SS_DATA", "./ss-data"), "data directory")
	db := dbFlag(fs)
	_ = fs.Parse(args)
	if err := needDB(*db); err != nil {
		return err
	}
	dir := server.DataDir(*data)
	ctx := context.Background()
	store, err := meta.Open(ctx, *db)
	if err != nil {
		return err
	}
	defer store.Close()
	code, err := console.Bootstrap(ctx, store, dir.SetupCode())
	if err != nil {
		return err
	}
	if code == "" {
		return errors.New("setup is already complete; use reset-password --user NAME to recover an account")
	}
	fmt.Println(code)
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	data := fs.String("data", "./ss-data", "data directory (env SS_DATA)")
	db := fs.String("db", "", "Postgres URL, postgres://user:password@host:5432/db (env SS_DATABASE_URL)")
	apiAddr := fs.String("api", ":8443", "mTLS API listen address (env SS_API_ADDR)")
	enrollAddr := fs.String("enroll", ":8444", "public login/enrollment listen address (env SS_ENROLL_ADDR)")
	consoleAddr := fs.String("console", ":8445", "admin console listen address, \"\" disables (env SS_CONSOLE_ADDR)")
	hosts := fs.String("host", "localhost,127.0.0.1", "server hostnames/IPs for the TLS cert, first start only (env SS_HOSTS)")
	backend := fs.String("storage", "fs", "fs | s3 (env SS_STORAGE)")
	maxSize := fs.Int64("max-file-size", 64<<20, "max file size in bytes")
	maxUser := fs.Int64("max-user-storage", 50<<30, "max bytes of live files each user may own across all engagements, 0 disables (env SS_MAX_USER_STORAGE)")
	encMode := fs.String("encryption", "auto", "encryption at rest for a NEW data dir: auto | on | off, fixed afterwards (env SS_ENCRYPTION)")
	keyFile := fs.String("master-key-file", "", "master key file (default <data>/master.key; keep it off the data volume) (env SS_MASTER_KEY_FILE)")
	gcEvery := fs.Duration("gc-interval", 6*time.Hour, "storage garbage collection interval, 0 disables (env SS_GC_INTERVAL)")
	gcGrace := fs.Duration("gc-grace", time.Hour, "never delete blobs younger than this (env SS_GC_GRACE)")
	auditKeep := fs.Duration("audit-retention", 14*24*time.Hour, "delete audit records older than this, 0 keeps them (env SS_AUDIT_RETENTION)")
	bcastKeep := fs.Duration("broadcast-retention", 30*24*time.Hour, "delete team broadcasts older than this, 0 keeps them (env SS_BROADCAST_RETENTION)")
	reapDelay := fs.Duration("reap-delay", time.Minute, "delete a file's replaced or deleted content this long after the write (env SS_REAP_DELAY)")
	renewGrace := fs.Duration("expired-renew-grace", pki.DefaultExpiredRenewGrace,
		"how long after expiry a device that was not revoked may still renew its certificate, 0 disables (env SS_EXPIRED_RENEW_GRACE)")
	if err := flagsFromEnv(fs, serveEnv); err != nil {
		return err
	}
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg := server.Config{
		DataDir: *data, DatabaseURL: *db, Hosts: strings.Split(*hosts, ","),
		APIAddr: *apiAddr, EnrollAddr: *enrollAddr, ConsoleAddr: *consoleAddr,
		ConsoleCertFile: os.Getenv("SS_CONSOLE_CERT"), ConsoleKeyFile: os.Getenv("SS_CONSOLE_KEY"),
		Storage: *backend,
		S3: storage.S3Config{
			Endpoint:  env("SS_S3_ENDPOINT", "seaweedfs:8333"),
			AccessKey: os.Getenv("SS_S3_ACCESS_KEY"),
			SecretKey: os.Getenv("SS_S3_SECRET_KEY"),
			Bucket:    env("SS_S3_BUCKET", "shadowsync"),
			UseTLS:    os.Getenv("SS_S3_TLS") == "1",
			Region:    env("SS_S3_REGION", "us-east-1"),
		},
		Encryption:  server.EncryptionOptions{Mode: *encMode, KeyFile: *keyFile, KeyB64: os.Getenv("SS_MASTER_KEY")},
		MaxFileSize: *maxSize, MaxUserStorage: *maxUser,
		GCInterval: *gcEvery, GCGrace: *gcGrace, ReapDelay: *reapDelay, AuditRetention: *auditKeep, BroadcastRetention: *bcastKeep,
		ExpiredRenewGrace: expiredRenewGrace(*renewGrace),
		Version:           buildVersion(),
		ReleasesAPI:       os.Getenv("SS_RELEASES_API"),
		Logger:            slog.New(slog.NewJSONHandler(os.Stderr, nil)),
		SetupNotice: func(code string) {

			where := *consoleAddr
			if strings.HasPrefix(where, ":") {
				where = "<host>" + where
			}
			fmt.Fprintf(os.Stderr, "\n==== ShadowSync setup ====\nOpen the console at https://%s and create the first admin.\nSetup code: %s\n==========================\n\n", where, code)
		},
	}
	return server.Run(ctx, cfg)
}

var serveEnv = [][2]string{
	{"data", "SS_DATA"}, {"db", "SS_DATABASE_URL"}, {"api", "SS_API_ADDR"}, {"enroll", "SS_ENROLL_ADDR"}, {"console", "SS_CONSOLE_ADDR"},
	{"host", "SS_HOSTS"}, {"storage", "SS_STORAGE"},
	{"encryption", "SS_ENCRYPTION"}, {"master-key-file", "SS_MASTER_KEY_FILE"},
	{"gc-interval", "SS_GC_INTERVAL"}, {"gc-grace", "SS_GC_GRACE"}, {"reap-delay", "SS_REAP_DELAY"}, {"audit-retention", "SS_AUDIT_RETENTION"},
	{"broadcast-retention", "SS_BROADCAST_RETENTION"},
	{"expired-renew-grace", "SS_EXPIRED_RENEW_GRACE"}, {"max-user-storage", "SS_MAX_USER_STORAGE"},
}

func expiredRenewGrace(d time.Duration) time.Duration {
	if d <= 0 {
		return -1
	}
	return d
}

func flagsFromEnv(fs *flag.FlagSet, pairs [][2]string) error {
	for _, p := range pairs {
		if v := os.Getenv(p[1]); v != "" {
			if err := fs.Set(p[0], v); err != nil {
				return fmt.Errorf("%s=%q: %w", p[1], v, err)
			}
		}
	}
	return nil
}
