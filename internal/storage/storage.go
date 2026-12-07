package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var ErrNotFound = errors.New("blob not found")

type Object struct {
	Key     string
	ModTime time.Time
	Size    int64
}

type Lister interface {
	List(ctx context.Context, prefix string, fn func(Object) error) error
}

type Mapper interface {
	Physical(ctx context.Context, logical string) (string, error)
}

func PhysicalKey(ctx context.Context, b Backend, logical string) (string, error) {
	if m, ok := b.(Mapper); ok {
		return m.Physical(ctx, logical)
	}
	return logical, nil
}

func DeletePhysical(ctx context.Context, b Backend, phys string) error {
	if d, ok := b.(interface {
		DeletePhysical(context.Context, string) error
	}); ok {
		return d.DeletePhysical(ctx, phys)
	}
	return b.Delete(ctx, phys)
}

type Backend interface {
	Put(ctx context.Context, key string, r io.Reader, size int64) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Exists(ctx context.Context, key string) (bool, error)
	Delete(ctx context.Context, key string) error
}

var hexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func BlobKey(eng, sha string) (string, error) {
	if !hexRe.MatchString(sha) {
		return "", fmt.Errorf("invalid sha %q", sha)
	}
	return eng + "/blobs/" + sha[:2] + "/" + sha, nil
}

type FS struct{ Root string }

func (f FS) path(key string) string { return filepath.Join(f.Root, filepath.FromSlash(key)) }

func (f FS) Put(_ context.Context, key string, r io.Reader, size int64) error {
	dst := f.path(key)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, r)
	if err == nil && n != size {
		err = fmt.Errorf("short write: %d of %d bytes", n, size)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func (f FS) Get(_ context.Context, key string) (io.ReadCloser, error) {
	fh, err := os.Open(f.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return fh, err
}

func (f FS) Exists(_ context.Context, key string) (bool, error) {
	_, err := os.Stat(f.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (f FS) Delete(_ context.Context, key string) error {
	err := os.Remove(f.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (f FS) List(_ context.Context, prefix string, fn func(Object) error) error {
	root := f.path(strings.TrimSuffix(prefix, "/"))
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if fi.IsDir() || strings.HasPrefix(fi.Name(), ".upload-") {
			return nil
		}
		rel, err := filepath.Rel(f.Root, p)
		if err != nil {
			return err
		}
		return fn(Object{Key: filepath.ToSlash(rel), ModTime: fi.ModTime(), Size: fi.Size()})
	})
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
