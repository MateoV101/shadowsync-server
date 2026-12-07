package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func exercise(t *testing.T, b Backend) {
	t.Helper()
	ctx := context.Background()
	key, err := BlobKey("acme", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := b.Exists(ctx, key); err != nil || ok {
		t.Fatalf("Exists before put = %v, %v", ok, err)
	}
	if _, err := b.Get(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing = %v", err)
	}
	data := []byte("hello blob")
	if err := b.Put(ctx, key, bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatalf("Put: %v", err)
	}

	if err := b.Put(ctx, key, bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatalf("re-Put: %v", err)
	}
	if ok, err := b.Exists(ctx, key); err != nil || !ok {
		t.Fatalf("Exists after put = %v, %v", ok, err)
	}
	rc, err := b.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(got, data) {
		t.Fatalf("Get = %q", got)
	}
	if err := b.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, key); err != nil {
		t.Fatalf("Delete missing = %v", err)
	}
}

func TestFS(t *testing.T) { exercise(t, FS{Root: t.TempDir()}) }

func TestFSShortWrite(t *testing.T) {
	t.Parallel()
	f := FS{Root: t.TempDir()}
	key, _ := BlobKey("acme", strings.Repeat("cd", 32))
	if err := f.Put(context.Background(), key, strings.NewReader("abc"), 10); err == nil {
		t.Fatal("short write accepted")
	}
	if ok, _ := f.Exists(context.Background(), key); ok {
		t.Fatal("partial blob left behind")
	}
}

func TestBlobKeyRejectsNonHex(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "../../etc/passwd", strings.Repeat("g", 64), strings.Repeat("A", 64)} {
		if _, err := BlobKey("acme", s); err == nil {
			t.Errorf("BlobKey(%q) accepted", s)
		}
	}
}

func TestS3(t *testing.T) {
	t.Parallel()
	if os.Getenv("SS_TEST_S3") == "" {
		t.Skip("set SS_TEST_S3=1 with an S3 endpoint on 127.0.0.1:9000")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := NewS3(ctx, S3Config{Endpoint: "127.0.0.1:9000", AccessKey: "shadowsync", SecretKey: "shadowsync-test-secret",
		Bucket: "ss-unit-" + time.Now().Format("150405"), Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, b)
}
