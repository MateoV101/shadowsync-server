package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type gatedFS struct {
	storage.FS
	once sync.Once
	gate chan struct{}
}

func (g *gatedFS) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	g.once.Do(func() { <-g.gate })
	return g.FS.Get(ctx, key)
}

func TestExportSurvivesConcurrentEdit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := meta.Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	blobs := &gatedFS{FS: storage.FS{Root: t.TempDir()}, gate: make(chan struct{})}
	s := New(Config{ReapDelay: time.Millisecond, TempDir: t.TempDir()}, store, blobs, nil)
	defer s.Close()
	if err := store.CreateEngagement(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	put := func(p, body string) meta.WriteResult {
		t.Helper()
		sum := sha256.Sum256([]byte(body))
		sha := hex.EncodeToString(sum[:])
		key, _ := storage.BlobKey("acme", sha)
		if err := blobs.Put(ctx, key, bytes.NewReader([]byte(body)), int64(len(body))); err != nil {
			t.Fatal(err)
		}
		res, err := store.Put(ctx, "acme", p, "alice", sha, int64(len(body)), meta.Precondition{}, func(*meta.FileMeta) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	del := func(p string) meta.WriteResult {
		t.Helper()
		res, err := store.Delete(ctx, "acme", p, "alice", meta.Precondition{}, func(*meta.FileMeta) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	put("facts/a.md", "a1")
	put("facts/b.md", "b1")
	put("facts/c.md", "c1")
	j, err := s.StartJob(ctx, "export", "acme", "admin")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	var reaped []string
	for _, res := range []meta.WriteResult{put("facts/b.md", "b2"), del("facts/c.md")} {
		s.reap("acme", res.PrevETag)
		key, _ := storage.BlobKey("acme", res.PrevETag)
		reaped = append(reaped, key)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, key := range reaped {
		for ok := true; ok; ok, _ = blobs.Exists(ctx, key) {
			if time.Now().After(deadline) {
				t.Fatalf("%s was never reaped", key)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	close(blobs.gate)
	for {
		got, _ := s.GetJob(j.ID)
		if got.State == "done" {
			break
		}
		if got.State != "running" || time.Now().After(deadline) {
			t.Fatalf("export while a file is edited: state %s, error %q", got.State, got.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := s.GetJob(j.ID)
	zr, err := zip.OpenReader(got.file)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	want := map[string]string{"facts/a.md": "a1", "facts/b.md": "b2"}
	for _, f := range zr.File {
		if f.Name == manifestName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		if want[f.Name] != string(b) {
			t.Errorf("%s = %q, want %q", f.Name, b, want[f.Name])
		}
		delete(want, f.Name)
	}
	if len(want) != 0 {
		t.Errorf("missing from the export: %v", want)
	}
}
