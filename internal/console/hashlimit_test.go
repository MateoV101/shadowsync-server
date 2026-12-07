package console

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func fillHashSlots(c *Console) func() {
	for range cap(c.hashing) {
		c.hashing <- struct{}{}
	}
	return func() {
		for range cap(c.hashing) {
			<-c.hashing
		}
	}
}

func TestBusyHashingAnswers503Quickly(t *testing.T) {
	t.Parallel()
	c, _, h := newTestConsole(t)
	c.busyFor = 20 * time.Millisecond
	drain := fillHashSlots(c)
	for range 20 {
		start := time.Now()
		rec := login(h, "198.51.100.30", "admin", "wrong")
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("full semaphore: %d %s", rec.Code, rec.Body)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("busy answer took %v", d)
		}
	}
	drain()
	if rec := login(h, "198.51.100.30", "admin", testPW); rec.Code != http.StatusOK {
		t.Fatalf("busy answers used up the address's attempts: %d %s", rec.Code, rec.Body)
	}
}

func TestSetupAfterCompletionSkipsHashing(t *testing.T) {
	t.Parallel()
	c, _, h := newTestConsole(t)
	c.busyFor = 20 * time.Millisecond
	drain := fillHashSlots(c)
	defer drain()
	body, _ := json.Marshal(map[string]string{"code": "AAAA-BBBB-CCCC-DDDD", "username": "evil", "password": "a long enough password"})
	req := httptest.NewRequest(http.MethodPost, "https://console.test/console/api/setup", bytes.NewReader(body))
	req.RemoteAddr = "198.51.100.31:40000"
	req.Header.Set("Origin", "https://console.test")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("setup after completion: %d %s (hashing before the setup check?)", rec.Code, rec.Body)
	}
}

func TestLoginLimitKeysIPv6By64(t *testing.T) {
	t.Parallel()
	_, _, h := newTestConsole(t)
	for i := range 12 {
		ip := fmt.Sprintf("[2001:db8:5:5::%x]", i+1)
		if rec := login(h, ip, "nobody"+ip, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	if rec := login(h, "[2001:db8:5:5:ffff::1]", "someone", "wrong"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("new address in the same /64 not limited: %d", rec.Code)
	}
	if rec := login(h, "[2001:db8:5:6::1]", "admin", testPW); rec.Code != http.StatusOK {
		t.Fatalf("another /64 limited: %d", rec.Code)
	}
}
