package console

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
)

func TestParallelLoginBurstCappedPerAddress(t *testing.T) {
	t.Parallel()
	_, store, _ := newTestConsole(t)
	h := New(Config{LoginAttempts: 3, BcryptCost: 10}, store).Handler()
	codes := map[int]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := range 300 {
		wg.Go(func() {
			rec := login(h, "198.51.100.77", fmt.Sprintf("user%d", i), "wrong")
			mu.Lock()
			codes[rec.Code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[http.StatusUnauthorized] > 12 {
		t.Fatalf("%d of 300 parallel attempts from one address ran bcrypt, limit is 12 (%v)", codes[http.StatusUnauthorized], codes)
	}
	if codes[http.StatusUnauthorized]+codes[http.StatusTooManyRequests]+codes[http.StatusServiceUnavailable] != 300 {
		t.Fatalf("unexpected answers: %v", codes)
	}
}
