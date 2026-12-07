package console

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/secret"
)

func sessionCookie(t *testing.T, h http.Handler, user string) string {
	t.Helper()
	rec := login(h, "192.0.2.1", user, testPW)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body)
	}
	var me map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || me["tour"] == nil {
		t.Fatalf("login response has no tour: %s", rec.Body)
	}
	ck, _, _ := strings.Cut(rec.Header().Get("Set-Cookie"), ";")
	return ck
}

func call(h http.Handler, ck, method, path, origin, ctype, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "https://console.test/console/api/"+path, strings.NewReader(body))
	req.Header.Set("Cookie", ck)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func tourState(t *testing.T, h http.Handler, ck string) string {
	t.Helper()
	rec := call(h, ck, http.MethodGet, "me", "", "", "")
	var me struct {
		Tour string `json:"tour"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &me) != nil {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	return me.Tour
}

func setTour(h http.Handler, ck, body string) *httptest.ResponseRecorder {
	return call(h, ck, http.MethodPost, "tour", "https://console.test", "application/json", body)
}

func TestTourState(t *testing.T) {
	t.Parallel()
	_, store, h := newTestConsole(t)
	hash, err := secret.HashPassword(testPW, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateUser(context.Background(), "alice", hash, false); err != nil {
		t.Fatal(err)
	}
	admin, alice := sessionCookie(t, h, "admin"), sessionCookie(t, h, "alice")

	for _, ck := range []string{admin, alice} {
		if got := tourState(t, h, ck); got != "pending" {
			t.Fatalf("new user tour = %q, want pending", got)
		}
	}
	for _, st := range []string{"done", "never"} {
		if rec := setTour(h, alice, `{"state":"`+st+`"}`); rec.Code != http.StatusOK {
			t.Fatalf("set %s: %d %s", st, rec.Code, rec.Body)
		}
		if got := tourState(t, h, alice); got != st {
			t.Fatalf("tour = %q, want %q", got, st)
		}
	}
	if got := tourState(t, h, admin); got != "pending" {
		t.Fatalf("admin tour changed by alice: %q", got)
	}

	for _, body := range []string{`{"state":"pending"}`, `{"state":""}`, `{"state":"DONE"}`, `{}`, `not json`} {
		if rec := setTour(h, admin, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: %d, want 400", body, rec.Code)
		}
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"no origin":     call(h, admin, http.MethodPost, "tour", "", "application/json", `{"state":"done"}`),
		"other origin":  call(h, admin, http.MethodPost, "tour", "https://evil.test", "application/json", `{"state":"done"}`),
		"form body":     call(h, admin, http.MethodPost, "tour", "https://console.test", "text/plain", `{"state":"done"}`),
		"not signed in": call(h, "", http.MethodPost, "tour", "https://console.test", "application/json", `{"state":"done"}`),
		"wrong method":  call(h, admin, http.MethodPut, "tour", "https://console.test", "application/json", `{"state":"done"}`),
	} {
		want := map[string]int{"not signed in": http.StatusUnauthorized, "wrong method": http.StatusMethodNotAllowed}[name]
		if want == 0 {
			want = http.StatusForbidden
		}
		if rec.Code != want {
			t.Fatalf("%s: %d, want %d", name, rec.Code, want)
		}
	}
	if got := tourState(t, h, admin); got != "pending" {
		t.Fatalf("rejected requests changed the admin tour: %q", got)
	}

	if err := store.RevokeUser(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	if v, err := store.Setting(context.Background(), "tour.alice"); err != nil || v != nil {
		t.Fatalf("revoked user's tour key = %q, %v", v, err)
	}
}
