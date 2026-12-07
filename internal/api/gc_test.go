package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type testKeys map[string][]byte

func (k testKeys) DEK(_ context.Context, eng string) ([]byte, error) { return k[eng], nil }

func TestGCRefusesWhenOneEngagementsBlobsAreUnlisted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := meta.Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	keys := testKeys{}
	blobs := &storage.Encrypted{Inner: storage.FS{Root: t.TempDir()}, Keys: keys}
	s := New(Config{ReapDelay: -1, TempDir: t.TempDir()}, store, blobs, nil)
	defer s.Close()
	var bKey string
	for _, e := range []string{"aaa", "bbb"} {
		keys[e] = bytes.Repeat([]byte{e[0]}, 32)
		if err := store.CreateEngagement(ctx, e); err != nil {
			t.Fatal(err)
		}
		body := []byte("live note of " + e)
		sum := sha256.Sum256(body)
		sha := hex.EncodeToString(sum[:])
		key, _ := storage.BlobKey(e, sha)
		if err := blobs.Put(ctx, key, bytes.NewReader(body), int64(len(body))); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Put(ctx, e, "facts/x.md", "alice", sha, int64(len(body)), meta.Precondition{}, func(*meta.FileMeta) error { return nil }); err != nil {
			t.Fatal(err)
		}
		bKey = key
	}
	keys["bbb"] = bytes.Repeat([]byte{'z'}, 32)
	time.Sleep(10 * time.Millisecond)
	rep, gcErr := s.GC(ctx, 0)
	keys["bbb"] = bytes.Repeat([]byte{'b'}, 32)
	if ok, err := blobs.Exists(ctx, bKey); err != nil || !ok {
		t.Fatalf("bbb's live blob was deleted (report %+v, gc error %v)", rep, gcErr)
	}
	if gcErr == nil {
		t.Fatalf("gc deleted nothing but didn't refuse: %+v", rep)
	}
}
