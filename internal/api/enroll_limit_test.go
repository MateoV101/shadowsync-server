package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestRefusedLoginsAddNoLimiterKeys(t *testing.T) {
	t.Parallel()
	store, err := meta.Open(context.Background(), metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for name, addr := range map[string]func(int) string{
		"one IPv4 address": func(int) string { return "203.0.113.50:40000" },
		"one IPv6 /64":     func(i int) string { return fmt.Sprintf("[2001:db8:7:7:%x::1]:40000", i) },
	} {
		s := New(Config{EnrollRate: 2}, store, nil, nil)
		h := s.EnrollHandler()
		limited := 0
		for i := range 300 {
			code := meta.FormatEnrollCode(fmt.Sprintf("%016x", i), strings.Repeat("a", 32), "pin")
			body, _ := json.Marshal(map[string]string{"key": code, "csr": "x"})
			req := httptest.NewRequest(http.MethodPost, "/v1/login", bytes.NewReader(body))
			req.RemoteAddr = addr(i)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code == http.StatusTooManyRequests {
				limited++
			}
		}
		s.Close()
		if limited != 280 {
			t.Fatalf("%s: %d of 300 attempts limited, want 280", name, limited)
		}
		if n := s.limiter.Len(); n > 20 {
			t.Fatalf("%s: refused attempts left %d per-code keys in the limiter, want at most 20", name, n)
		}
	}
}
