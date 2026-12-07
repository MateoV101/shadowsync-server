package e2e

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func waitObjects(t *testing.T, h *Harness, eng string, n int) {
	t.Helper()
	var keys []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if keys, _ = engObjects(t, h, eng); len(keys) == n {
			return
		}
	}
	t.Fatalf("%s: %d stored objects, want %d", eng, len(keys), n)
}

func TestReapReplacedContent(t *testing.T) {
	for _, plain := range []bool{false, true} {
		t.Run(fmt.Sprintf("plaintext=%v", plain), func(t *testing.T) {
			h := Start(t, Options{Plaintext: plain, Reap: true})
			_, ops := h.Engagement("acme", "alice")
			a := ops["alice"]
			put := func(p, d string) {
				t.Helper()
				_, err := a.Put(ctx, "acme", p, []byte(d), client.PutOptions{})
				must(t, err)
			}
			put("operators/alice/a.md", "v1")
			put("operators/alice/a.md", "v2")
			waitObjects(t, h, "acme", 1)

			put("operators/alice/d.md", "v2")
			put("operators/alice/a.md", "v3")
			waitObjects(t, h, "acme", 2)

			put("operators/alice/c.md", "doomed")
			must(t, a.Delete(ctx, "acme", "operators/alice/c.md", ""))
			waitObjects(t, h, "acme", 2)

			put("operators/alice/a.md", "v3")
			put("operators/alice/a.md", "v2")
			waitObjects(t, h, "acme", 1)

			for p, want := range map[string]string{"operators/alice/a.md": "v2", "operators/alice/d.md": "v2"} {
				if got, err := a.Get(ctx, "acme", p); err != nil || string(got.Data) != want {
					t.Fatalf("%s: %v %q", p, err, got.Data)
				}
			}
			if rep := gcCount(t, h, 0); rep.Deleted != 0 || rep.Kept != 1 {
				t.Fatalf("gc after reaping: %+v", rep)
			}
		})
	}
}

func TestReapSkipsInactiveEngagements(t *testing.T) {
	h := Start(t, Options{Reap: true, ReapDelay: 300 * time.Millisecond})
	_, ops := h.Engagement("acme", "alice")
	a := ops["alice"]
	for _, v := range []string{"v1", "v2"} {
		_, err := a.Put(ctx, "acme", "operators/alice/a.md", []byte(v), client.PutOptions{})
		must(t, err)
	}
	must(t, h.Store.SetEngagementState(ctx, "acme", meta.StateActive, meta.StateArchiving))
	time.Sleep(700 * time.Millisecond)
	if keys, _ := engObjects(t, h, "acme"); len(keys) != 2 {
		t.Fatalf("reaper touched an engagement that was not active: %d objects", len(keys))
	}
}

func TestGetAfterContentReclaimed(t *testing.T) {
	h := Start(t, Options{Plaintext: true, Reap: true})
	_, ops := h.Engagement("acme", "alice")
	a := ops["alice"]
	_, err := a.Put(ctx, "acme", "operators/alice/a.md", []byte("v1"), client.PutOptions{})
	must(t, err)
	var once sync.Once
	hook := func(key string) {
		once.Do(func() {

			_, err := a.Put(ctx, "acme", "operators/alice/a.md", []byte("v2"), client.PutOptions{})
			if err != nil {
				t.Errorf("overwrite: %v", err)
				return
			}
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
				if ok, _ := h.Blobs.Backend.Exists(ctx, key); !ok {
					return
				}
			}
			t.Error("v1 was never reclaimed")
		})
	}
	h.Blobs.BeforeGet.Store(&hook)
	got, err := a.Get(ctx, "acme", "operators/alice/a.md")
	if err != nil || string(got.Data) != "v2" {
		t.Fatalf("get across reclaim: %v %q", err, got.Data)
	}
}

func TestReapConcurrentWritersAndReaders(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{Reap: true})
	_, ops := h.Engagement("acme", "w0", "w1", "w2", "w3")
	contents := []string{"alpha", "beta", "gamma", "delta", "epsilon"}
	var mu sync.Mutex
	latest := map[string]string{}
	stop := make(chan struct{})
	var readers, writers sync.WaitGroup
	for i := range 4 {
		op := fmt.Sprintf("w%d", i)
		readers.Add(1)
		go func() {
			defer readers.Done()
			r := rand.New(rand.NewSource(int64(100 + i)))
			for {
				select {
				case <-stop:
					return
				default:
				}
				p := fmt.Sprintf("operators/%s/f%d.md", op, r.Intn(3))
				mu.Lock()
				_, known := latest[p]
				mu.Unlock()
				if !known {
					continue
				}
				if _, err := ops[op].Get(ctx, "acme", p); err != nil {
					t.Errorf("read %s while reaping: %v", p, err)
					return
				}
			}
		}()
		writers.Add(1)
		go func() {
			defer writers.Done()
			r := rand.New(rand.NewSource(int64(i)))
			for range 60 {
				p := fmt.Sprintf("operators/%s/f%d.md", op, r.Intn(3))
				d := contents[r.Intn(len(contents))]
				if _, err := ops[op].Put(ctx, "acme", p, []byte(d), client.PutOptions{}); err != nil {
					t.Errorf("put: %v", err)
					return
				}
				mu.Lock()
				latest[p] = d
				mu.Unlock()
			}
		}()
	}
	writers.Wait()
	close(stop)
	readers.Wait()
	for p, want := range latest {
		op := strings.Split(p, "/")[1]
		if got, err := ops[op].Get(ctx, "acme", p); err != nil || string(got.Data) != want {
			t.Fatalf("%s: %v want %q", p, err, want)
		}
	}
	live, err := h.Store.LiveETags(ctx, "acme")
	must(t, err)
	waitObjects(t, h, "acme", len(live))
}
