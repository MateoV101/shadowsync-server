package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type staticKeys map[string][]byte

func (k staticKeys) DEK(_ context.Context, eng string) ([]byte, error) {
	if d, ok := k[eng]; ok {
		return d, nil
	}
	return nil, errors.New("no key for " + eng)
}

func newEnc(t *testing.T) (*Encrypted, FS) {
	t.Helper()
	fs := FS{Root: t.TempDir()}
	keys := staticKeys{"acme": bytes.Repeat([]byte{1}, 32), "globex": bytes.Repeat([]byte{2}, 32)}
	return &Encrypted{Inner: fs, Keys: keys}, fs
}

func blob(t *testing.T, eng string, data []byte) (key, sha string) {
	t.Helper()
	sum := sha256.Sum256(data)
	sha = hex.EncodeToString(sum[:])
	key, err := BlobKey(eng, sha)
	if err != nil {
		t.Fatal(err)
	}
	return key, sha
}

func readAll(e *Encrypted, key string) ([]byte, error) {
	rc, err := e.Get(context.Background(), key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func TestEncryptedRoundTripSizes(t *testing.T) {
	t.Parallel()
	e, fs := newEnc(t)
	ctx := context.Background()
	for _, n := range []int{0, 1, 15, 16, chunkSize - 1, chunkSize, chunkSize + 1, 3 * chunkSize, 3*chunkSize + 7, 1 << 20} {
		data := make([]byte, n)
		_, _ = rand.Read(data)
		key, sha := blob(t, "acme", data)
		if err := e.Put(ctx, key, bytes.NewReader(data), int64(n)); err != nil {
			t.Fatalf("put %d: %v", n, err)
		}
		got, err := readAll(e, key)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("roundtrip %d: err=%v len=%d", n, err, len(got))
		}
		phys, _ := e.Physical(ctx, key)
		fi, err := os.Stat(filepath.Join(fs.Root, filepath.FromSlash(phys)))
		if err != nil || fi.Size() != CiphertextSize(int64(n)) {
			t.Fatalf("size %d: stored %v, want %d", n, fi, CiphertextSize(int64(n)))
		}
		if strings.Contains(phys, sha) || strings.Contains(phys, sha[:16]) {
			t.Fatalf("object name leaks plaintext sha: %s", phys)
		}
		if ok, _ := e.Exists(ctx, key); !ok {
			t.Fatal("exists")
		}
	}
}

func TestEncryptedNoPlaintextAtRest(t *testing.T) {
	t.Parallel()
	e, fs := newEnc(t)
	secret := []byte(strings.Repeat("Administrator:Winter2026! ", 5000))
	key, _ := blob(t, "acme", secret)
	if err := e.Put(context.Background(), key, bytes.NewReader(secret), int64(len(secret))); err != nil {
		t.Fatal(err)
	}
	_ = filepath.Walk(fs.Root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			if bytes.Contains(b, []byte("Winter2026")) {
				t.Fatalf("plaintext found in %s", p)
			}
		}
		return nil
	})
}

func tamper(t *testing.T, e *Encrypted, fs FS, key string, f func([]byte) []byte) error {
	t.Helper()
	phys, _ := e.Physical(context.Background(), key)
	p := filepath.Join(fs.Root, filepath.FromSlash(phys))
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, f(append([]byte(nil), raw...)), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.WriteFile(p, raw, 0o600) }()
	_, err = readAll(e, key)
	return err
}

func TestEncryptedTamperDetection(t *testing.T) {
	t.Parallel()
	e, fs := newEnc(t)
	ctx := context.Background()
	data := make([]byte, 3*chunkSize+100)
	_, _ = rand.Read(data)
	key, _ := blob(t, "acme", data)
	if err := e.Put(ctx, key, bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	full := chunkSize + tagSize
	cases := map[string]func([]byte) []byte{
		"flip byte in chunk 1": func(b []byte) []byte { b[headerLen+full+10] ^= 1; return b },
		"flip salt":            func(b []byte) []byte { b[5] ^= 1; return b },
		"bad magic":            func(b []byte) []byte { b[0] = 'X'; return b },
		"truncate at boundary": func(b []byte) []byte { return b[:headerLen+2*full] },
		"truncate mid chunk":   func(b []byte) []byte { return b[:headerLen+full+100] },
		"drop last chunk":      func(b []byte) []byte { return b[:headerLen+3*full] },
		"swap chunks 0 and 1": func(b []byte) []byte {
			c0 := append([]byte(nil), b[headerLen:headerLen+full]...)
			copy(b[headerLen:], b[headerLen+full:headerLen+2*full])
			copy(b[headerLen+full:], c0)
			return b
		},
		"append garbage": func(b []byte) []byte { return append(b, 1, 2, 3) },
		"header only":    func(b []byte) []byte { return b[:headerLen] },
		"empty":          func([]byte) []byte { return nil },
	}
	for name, f := range cases {
		if err := tamper(t, e, fs, key, f); err == nil {
			t.Errorf("%s: tampering not detected", name)
		}
	}
	if got, err := readAll(e, key); err != nil || !bytes.Equal(got, data) {
		t.Fatal("restore failed")
	}
}

func TestEncryptedBlobBoundToEngagementAndName(t *testing.T) {
	t.Parallel()
	e, fs := newEnc(t)
	ctx := context.Background()
	a := []byte("acme secret notes")
	b := []byte("other file")
	ka, _ := blob(t, "acme", a)
	kb, _ := blob(t, "acme", b)
	kg, _ := blob(t, "globex", a)
	for k, d := range map[string][]byte{ka: a, kb: b} {
		if err := e.Put(ctx, k, bytes.NewReader(d), int64(len(d))); err != nil {
			t.Fatal(err)
		}
	}
	pa, _ := e.Physical(ctx, ka)
	pb, _ := e.Physical(ctx, kb)
	pg, _ := e.Physical(ctx, kg)
	if pa == pg {
		t.Fatal("same content must map to different names per engagement")
	}
	raw, _ := os.ReadFile(filepath.Join(fs.Root, filepath.FromSlash(pa)))

	_ = os.MkdirAll(filepath.Dir(filepath.Join(fs.Root, filepath.FromSlash(pg))), 0o700)
	_ = os.WriteFile(filepath.Join(fs.Root, filepath.FromSlash(pg)), raw, 0o600)
	if _, err := readAll(e, kg); err == nil {
		t.Fatal("blob moved across engagements decrypted")
	}

	_ = os.WriteFile(filepath.Join(fs.Root, filepath.FromSlash(pb)), raw, 0o600)
	if _, err := readAll(e, kb); err == nil {
		t.Fatal("blob moved to another name decrypted")
	}
}

func TestEncryptedShortReader(t *testing.T) {
	t.Parallel()
	e, _ := newEnc(t)
	key, _ := blob(t, "acme", []byte("abcdef"))
	if err := e.Put(context.Background(), key, strings.NewReader("abc"), 6); err == nil {
		t.Fatal("short plaintext stream must fail the put")
	}
	if ok, _ := e.Exists(context.Background(), key); ok {
		t.Fatal("failed put left an object")
	}
}
