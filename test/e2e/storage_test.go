package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/api"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/internal/server"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func shaHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func rawObjects(_ *testing.T, h *Harness) map[string][]byte {
	out := map[string][]byte{}
	_ = filepath.Walk(h.Dir.Blobs(), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			rel, _ := filepath.Rel(h.Dir.Blobs(), p)
			b, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = b
		}
		return nil
	})
	return out
}

func TestEncryptionAtRest(t *testing.T) {
	t.Parallel()
	if os.Getenv("SS_TEST_S3") != "" {
		t.Skip("inspects the fs backend")
	}
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	secret := []byte("loot: Administrator:Winter2026! " + strings.Repeat("x", 200000))
	_, err := ops["alice"].Put(ctx, "acme", "operators/alice/loot/creds.txt", secret, client.PutOptions{})
	must(t, err)
	got, err := ops["alice"].Get(ctx, "acme", "operators/alice/loot/creds.txt")
	must(t, err)
	if !bytes.Equal(got.Data, secret) {
		t.Fatal("round trip through encryption failed")
	}
	objs := rawObjects(t, h)
	if len(objs) == 0 {
		t.Fatal("nothing stored")
	}
	sum := shaHex(secret)
	for k, b := range objs {
		if bytes.Contains(b, []byte("Winter2026")) || strings.Contains(k, sum) || strings.Contains(k, "/blobs/") {
			t.Fatalf("plaintext or plaintext hash at rest: %s", k)
		}
	}

	fi, err := os.Stat(h.Dir.MasterKey())
	must(t, err)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("master key mode %v", fi.Mode().Perm())
	}
	keyB, _ := os.ReadFile(h.Dir.MasterKey())

	reopen := func(o server.EncryptionOptions) error {
		_, _, err := server.SetupEncryption(ctx, h.Dir, h.Store, o)
		return err
	}
	if err := reopen(server.EncryptionOptions{}); err != nil {
		t.Fatalf("restart with the same key: %v", err)
	}
	if err := reopen(server.EncryptionOptions{KeyB64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong master key: %v", err)
	}
	if err := reopen(server.EncryptionOptions{Mode: "off"}); err == nil {
		t.Fatal("encrypted dir switched off")
	}
	must(t, os.Rename(h.Dir.MasterKey(), h.Dir.MasterKey()+".moved"))
	if err := reopen(server.EncryptionOptions{}); err == nil || !strings.Contains(err.Error(), "refusing to start") {
		t.Fatalf("missing master key: %v", err)
	}
	if _, err := os.Stat(h.Dir.MasterKey()); err == nil {
		t.Fatal("a new master key was minted over encrypted data")
	}

	if err := reopen(server.EncryptionOptions{KeyB64: string(keyB)}); err != nil {
		t.Fatalf("key from env: %v", err)
	}

	for k, b := range objs {
		b[len(b)-1] ^= 1
		must(t, os.WriteFile(filepath.Join(h.Dir.Blobs(), filepath.FromSlash(k)), b, 0o600))
	}
	if _, err := ops["alice"].Get(ctx, "acme", "operators/alice/loot/creds.txt"); err == nil {
		t.Fatal("tampered blob served")
	}
}

func TestEncryptionModeFixedAtCreation(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{Plaintext: true})
	_, ops := h.Engagement("acme", "alice")
	_, err := ops["alice"].Put(ctx, "acme", "operators/alice/a.md", []byte("plain"), client.PutOptions{})
	must(t, err)
	if _, _, err := server.SetupEncryption(ctx, h.Dir, h.Store, server.EncryptionOptions{Mode: "on"}); err == nil {
		t.Fatal("plaintext dir switched to encrypted")
	}
	kr, note, err := server.SetupEncryption(ctx, h.Dir, h.Store, server.EncryptionOptions{})
	if err != nil || kr != nil || !strings.Contains(note, "OFF") {
		t.Fatalf("auto on plaintext dir: %v %v %q", kr, err, note)
	}

	dir := server.DataDir(t.TempDir())
	st, err := meta.Open(ctx, metatest.URL(t))
	must(t, err)
	defer st.Close()
	must(t, st.CreateEngagement(ctx, "old"))
	_, err = st.Put(ctx, "old", "operators/x/a.md", "x", shaHex([]byte("a")), 1, meta.Precondition{}, func(*meta.FileMeta) error { return nil })
	must(t, err)
	if kr, _, err := server.SetupEncryption(ctx, dir, st, server.EncryptionOptions{}); err != nil || kr != nil {
		t.Fatalf("legacy dir: %v %v", kr, err)
	}
}

func gcCount(t *testing.T, h *Harness, grace time.Duration) api.GCReport {
	t.Helper()
	rep, err := h.Server.GC(ctx, grace)
	must(t, err)
	return rep
}

func TestStorageGC(t *testing.T) {
	for _, plain := range []bool{false, true} {
		t.Run(fmt.Sprintf("plaintext=%v", plain), func(t *testing.T) {
			h := Start(t, Options{Plaintext: plain})
			_, ops := h.Engagement("acme", "alice")
			a := ops["alice"]
			put := func(p, d string) {
				_, err := a.Put(ctx, "acme", p, []byte(d), client.PutOptions{})
				must(t, err)
			}
			put("operators/alice/a.md", "v1")
			put("operators/alice/a.md", "v2")
			put("operators/alice/b.md", "keep")
			put("operators/alice/c.md", "doomed")
			must(t, a.Delete(ctx, "acme", "operators/alice/c.md", ""))
			put("operators/alice/d.md", "v2")

			if rep := gcCount(t, h, time.Hour); rep.Deleted != 0 || rep.Young != 2 {
				t.Fatalf("grace must protect young orphans: %+v", rep)
			}
			if rep := gcCount(t, h, 0); rep.Deleted != 2 || rep.Kept != 2 {
				t.Fatalf("gc: %+v", rep)
			}
			for p, want := range map[string]string{"operators/alice/a.md": "v2", "operators/alice/b.md": "keep", "operators/alice/d.md": "v2"} {
				got, err := a.Get(ctx, "acme", p)
				if err != nil || string(got.Data) != want {
					t.Fatalf("%s after gc: %v %q", p, err, got.Data)
				}
			}

			put("operators/alice/e.md", "v1")
			if got, err := a.Get(ctx, "acme", "operators/alice/e.md"); err != nil || string(got.Data) != "v1" {
				t.Fatalf("re-upload after gc: %v", err)
			}
			if rep := gcCount(t, h, 0); rep.Deleted != 0 {
				t.Fatalf("second gc deleted live data: %+v", rep)
			}

			put("operators/alice/e.md", "v4")
			h.Blobs.FailList.Store(true)
			if _, err := h.Server.GC(ctx, 0); err == nil {
				t.Fatal("gc must fail when listing fails")
			}
			h.Blobs.FailList.Store(false)
			if rep := gcCount(t, h, 0); rep.Deleted != 1 {
				t.Fatalf("after listing recovered: %+v", rep)
			}
		})
	}
}

func TestStorageGCConcurrentWriters(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "w0", "w1", "w2", "w3")
	stop := make(chan struct{})
	gcDone := make(chan error, 1)
	gcRuns := 0
	go func() {
		for {
			select {
			case <-stop:
				gcDone <- nil
				return
			default:
			}
			if _, err := h.Server.GC(context.Background(), 0); err != nil {
				gcDone <- err
				return
			}
			gcRuns++
		}
	}()
	contents := []string{"alpha", "beta", "gamma", "delta", "epsilon"}
	var mu sync.Mutex
	latest := map[string]string{}
	var writers sync.WaitGroup
	for i := range 4 {
		writers.Add(1)
		go func(i int) {
			defer writers.Done()
			op := fmt.Sprintf("w%d", i)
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
		}(i)
	}
	writers.Wait()
	close(stop)
	if err := <-gcDone; err != nil {
		t.Fatalf("gc: %v", err)
	}
	if gcRuns == 0 {
		t.Fatal("gc never ran")
	}
	for p, want := range latest {
		op := strings.Split(p, "/")[1]
		got, err := ops[op].Get(ctx, "acme", p)
		if err != nil || string(got.Data) != want {
			t.Fatalf("%s lost after concurrent gc (%d runs): %v want %q", p, gcRuns, err, want)
		}
	}
	rep := gcCount(t, h, 0)
	live, _ := h.Store.LiveETags(ctx, "acme")
	if rep.Kept != len(live) {
		t.Fatalf("kept %d, live %d", rep.Kept, len(live))
	}
	t.Logf("%d gc runs raced %d writes", gcRuns, 240)
}

func TestConsoleStorageGC(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	con := h.adminConsole()
	_, ops := h.Engagement("acme", "alice")
	for _, v := range []string{"1", "2", "3"} {
		_, err := ops["alice"].Put(ctx, "acme", "operators/alice/x.md", []byte(v), client.PutOptions{})
		must(t, err)
	}
	out := con.want(200, "POST", "maintenance/gc", map[string]any{})
	if out["deleted"].(float64) != 2 {
		t.Fatalf("console gc: %v", out)
	}
}
