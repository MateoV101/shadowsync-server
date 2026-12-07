package console

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/internal/secret"
)

const testPW = "correct horse battery staple"

func newTestConsole(t *testing.T) (*Console, *meta.Store, http.Handler) {
	t.Helper()
	ctx := context.Background()
	store, err := meta.Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	code, err := Bootstrap(ctx, store, "")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := secret.HashPassword(testPW, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteSetup(ctx, code, "admin", hash); err != nil {
		t.Fatal(err)
	}
	c := New(Config{LoginAttempts: 3, BcryptCost: 4}, store)
	c.slow = 50 * time.Millisecond
	h := c.Handler()
	return c, store, h
}

func postLogin(h http.Handler, ip string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "https://console.test/console/api/login", bytes.NewReader(body))
	req.RemoteAddr = ip + ":40000"
	req.Header.Set("Origin", "https://console.test")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func login(h http.Handler, ip, user, pw string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"username": user, "password": pw})
	return postLogin(h, ip, b)
}

func TestAccountFailuresDoNotLockOutNewSource(t *testing.T) {
	t.Parallel()
	_, _, h := newTestConsole(t)
	for i := range 4 {
		ip := "198.51.100." + string(rune('1'+i))
		for range 3 {
			if rec := login(h, ip, "admin", "wrong"); rec.Code != http.StatusUnauthorized {
				t.Fatalf("failure from %s: %d", ip, rec.Code)
			}
		}
		if rec := login(h, ip, "admin", testPW); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("account@%s not limited: %d", ip, rec.Code)
		}
	}
	start := time.Now()
	if rec := login(h, "203.0.113.9", "admin", testPW); rec.Code != http.StatusOK {
		t.Fatalf("correct password from a new address: %d %s", rec.Code, rec.Body)
	}
	if time.Since(start) < 50*time.Millisecond {
		t.Fatal("account under attack was not slowed down")
	}
}

func TestRefusedLoginsAuditedOncePerAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, store, h := newTestConsole(t)
	for i := range 40 {
		login(h, "198.51.100.7", "admin"+strings.Repeat("x", i), "wrong")
	}
	rows, err := store.RecentAudit(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	limited, failed := 0, 0
	for _, r := range rows {
		switch {
		case strings.HasPrefix(r.Reason, "rate limited"):
			limited++
		case strings.HasPrefix(r.Reason, "bad credentials"):
			failed++
		}
	}
	if limited != 1 || failed != 12 {
		t.Fatalf("audit rows: %d rate limited, %d bad credentials; want 1 and 12", limited, failed)
	}
}

func TestLoginBodyAndUsernameCapped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, store, h := newTestConsole(t)
	big, _ := json.Marshal(map[string]string{"username": strings.Repeat("a", 64<<10), "password": "x"})
	if rec := postLogin(h, "198.51.100.8", big); rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "request too large") {
		t.Fatalf("64 KiB body: %d %s", rec.Code, rec.Body)
	}
	if rec := login(h, "198.51.100.8", strings.Repeat("é", 2000), "x"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("long username: %d %s", rec.Code, rec.Body)
	}
	rows, err := store.RecentAudit(ctx, 10)
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows %v %v", rows, err)
	}
	if p := rows[0].Path; len(p) > meta.MaxAuditName || !strings.HasPrefix(p, "éé") {
		t.Fatalf("stored username: %d bytes %q", len(p), p)
	}
}
