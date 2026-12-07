package storage

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const (
	chunkSize = 64 << 10
	tagSize   = 16
	saltSize  = 32
	magic     = "SSB1"
	headerLen = len(magic) + saltSize
)

var ErrCorrupt = errors.New("encrypted blob failed authentication")

type Keyring interface {
	DEK(ctx context.Context, eng string) ([]byte, error)
}

type Encrypted struct {
	Inner Backend
	Keys  Keyring
}

func CiphertextSize(n int64) int64 {
	chunks := (n + chunkSize - 1) / chunkSize
	if chunks == 0 {
		chunks = 1
	}
	return int64(headerLen) + n + chunks*tagSize
}

func subkey(secret []byte, salt []byte, info string) ([]byte, error) {
	return hkdf.Key(sha256.New, secret, salt, info, 32)
}

func splitLogical(key string) (eng, sha string, err error) {
	parts := strings.Split(key, "/")
	if len(parts) == 3 && parts[1] == "archive" && archiveRe.MatchString(parts[2]) {
		return parts[0], "", nil
	}
	if len(parts) != 4 || parts[1] != "blobs" || !hexRe.MatchString(parts[3]) || parts[2] != parts[3][:2] {
		return "", "", fmt.Errorf("not a blob key: %q", key)
	}
	return parts[0], parts[3], nil
}

var archiveRe = regexp.MustCompile(`^[0-9A-Za-z._-]+\.zip$`)

func ArchiveKey(eng, name string) string { return eng + "/archive/" + name + ".zip" }

func (e *Encrypted) Physical(ctx context.Context, logical string) (string, error) {
	eng, sha, err := splitLogical(logical)
	if err != nil {
		return "", err
	}
	if sha == "" {
		return logical, nil
	}
	dek, err := e.Keys.DEK(ctx, eng)
	if err != nil {
		return "", err
	}
	nk, err := subkey(dek, nil, "shadowsync name v1")
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, nk)
	m.Write([]byte(sha))
	name := hex.EncodeToString(m.Sum(nil))
	return eng + "/e/" + name[:2] + "/" + name, nil
}

func (e *Encrypted) blobKey(ctx context.Context, eng string, salt []byte) (cipher.AEAD, error) {
	dek, err := e.Keys.DEK(ctx, eng)
	if err != nil {
		return nil, err
	}
	ek, err := subkey(dek, nil, "shadowsync enc v1")
	if err != nil {
		return nil, err
	}
	bk, err := subkey(ek, salt, "shadowsync blob v1")
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(bk)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func nonce(counter uint64, final bool) []byte {
	n := make([]byte, 12)
	if final {
		n[0] = 1
	}
	binary.BigEndian.PutUint64(n[4:], counter)
	return n
}

func (e *Encrypted) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	eng, _, err := splitLogical(key)
	if err != nil {
		return err
	}
	phys, err := e.Physical(ctx, key)
	if err != nil {
		return err
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	aead, err := e.blobKey(ctx, eng, salt)
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	go func() {
		pw.CloseWithError(sealStream(pw, r, size, aead, salt, []byte(phys)))
	}()
	err = e.Inner.Put(ctx, phys, pr, CiphertextSize(size))
	pr.CloseWithError(err)
	return err
}

func sealStream(w io.Writer, r io.Reader, size int64, aead cipher.AEAD, salt, aad []byte) error {
	if _, err := w.Write(append([]byte(magic), salt...)); err != nil {
		return err
	}
	buf := make([]byte, chunkSize)
	out := make([]byte, 0, chunkSize+tagSize)
	var done int64
	for i := uint64(0); ; i++ {
		want := int64(chunkSize)
		if rest := size - done; rest < want {
			want = rest
		}
		n, err := io.ReadFull(r, buf[:want])
		if err != nil && !(want == 0 && err == io.EOF) {
			return fmt.Errorf("reading plaintext: %w", err)
		}
		done += int64(n)
		final := done == size
		out = aead.Seal(out[:0], nonce(i, final), buf[:n], aad)
		if _, err := w.Write(out); err != nil {
			return err
		}
		if final {
			return nil
		}
	}
}

func (e *Encrypted) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	eng, _, err := splitLogical(key)
	if err != nil {
		return nil, err
	}
	phys, err := e.Physical(ctx, key)
	if err != nil {
		return nil, err
	}
	rc, err := e.Inner.Get(ctx, phys)
	if err != nil {
		return nil, err
	}
	hdr := make([]byte, headerLen)
	if _, err := io.ReadFull(rc, hdr); err != nil || string(hdr[:len(magic)]) != magic {
		rc.Close()
		return nil, ErrCorrupt
	}
	aead, err := e.blobKey(ctx, eng, hdr[len(magic):])
	if err != nil {
		rc.Close()
		return nil, err
	}
	return &openReader{src: rc, aead: aead, aad: []byte(phys), in: make([]byte, chunkSize+tagSize+1)}, nil
}

type openReader struct {
	src      io.ReadCloser
	aead     cipher.AEAD
	aad      []byte
	in       []byte
	have     int
	plain    []byte
	counter  uint64
	finished bool
	err      error
}

func (o *openReader) Read(p []byte) (int, error) {
	for len(o.plain) == 0 {
		if o.err != nil {
			return 0, o.err
		}
		if o.finished {
			return 0, io.EOF
		}
		o.err = o.next()
	}
	n := copy(p, o.plain)
	o.plain = o.plain[n:]
	return n, nil
}

func (o *openReader) next() error {
	full := chunkSize + tagSize
	n, err := io.ReadFull(o.src, o.in[o.have:full+1])
	n += o.have
	o.have = 0
	switch {
	case err == nil:
	case errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF):
		if n < tagSize {
			return ErrCorrupt
		}
		pt, oerr := o.aead.Open(o.in[:0:0], nonce(o.counter, true), o.in[:n], o.aad)
		if oerr != nil {
			return ErrCorrupt
		}
		o.plain, o.finished = pt, true
		return nil
	default:
		return err
	}
	pt, oerr := o.aead.Open(nil, nonce(o.counter, false), o.in[:full], o.aad)
	if oerr != nil {
		return ErrCorrupt
	}
	o.in[0] = o.in[full]
	o.have = 1
	o.counter++
	o.plain = pt
	return nil
}

func (o *openReader) Close() error { return o.src.Close() }

func (e *Encrypted) Exists(ctx context.Context, key string) (bool, error) {
	phys, err := e.Physical(ctx, key)
	if err != nil {
		return false, err
	}
	return e.Inner.Exists(ctx, phys)
}

func (e *Encrypted) Delete(ctx context.Context, key string) error {
	phys, err := e.Physical(ctx, key)
	if err != nil {
		return err
	}
	return e.Inner.Delete(ctx, phys)
}

func (e *Encrypted) List(ctx context.Context, prefix string, fn func(Object) error) error {
	l, ok := e.Inner.(Lister)
	if !ok {
		return errors.New("storage backend cannot list objects")
	}
	return l.List(ctx, prefix, fn)
}

func (e *Encrypted) DeletePhysical(ctx context.Context, phys string) error {
	return e.Inner.Delete(ctx, phys)
}
