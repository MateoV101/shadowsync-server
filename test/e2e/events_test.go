package e2e

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func TestClientEvents(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var mu sync.Mutex
	var got []string
	hello := make(chan struct{})
	seq := make(chan struct{}, 8)
	done := make(chan error, 1)
	go func() {
		done <- ops["bob"].Events(cctx, "acme", time.Minute, func(name string) {
			mu.Lock()
			got = append(got, name)
			mu.Unlock()
			switch name {
			case "hello":
				close(hello)
			case "seq":
				seq <- struct{}{}
			}
		})
	}()
	<-hello
	_, err := ops["alice"].Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
	select {
	case <-seq:
	case <-cctx.Done():
		t.Fatal("no event for a teammate's write")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("after cancel: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got[0] != "hello" {
		t.Fatalf("events %v", got)
	}
}

func TestEventsMaxAgeAndIdle(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EventsMaxAge: 300 * time.Millisecond})
	_, ops := h.Engagement("acme", "alice")
	start := time.Now()
	err := ops["alice"].Events(ctx, "acme", time.Minute, func(string) {})
	if !errors.Is(err, io.EOF) || time.Since(start) > 5*time.Second {
		t.Fatalf("stream end: %v after %s", err, time.Since(start))
	}

	err = ops["alice"].Events(ctx, "acme", 80*time.Millisecond, func(string) {})
	if err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("silent stream: %v", err)
	}
}

func TestEventsNeedMembership(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	h.Engagement("acme", "alice")
	_, ops := h.Engagement("other", "mallory")
	err := ops["mallory"].Events(ctx, "acme", time.Minute, func(string) {})
	if s := client.StatusOf(err); s != 403 && s != 404 {
		t.Fatalf("non-member stream: %v", err)
	}
}
