package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MateoV101/shadowsync-server/internal/meta"
)

type EncryptionOptions struct {
	Mode    string
	KeyFile string
	KeyB64  string
}

func SetupEncryption(ctx context.Context, dir DataDir, store *meta.Store, o EncryptionOptions) (kr *meta.Keyring, note string, err error) {
	mode, err := store.Setting(ctx, "encryption")
	if err != nil {
		return nil, "", err
	}
	if mode == nil {
		want := "on"
		switch o.Mode {
		case "off":
			want = "off"
		case "", "auto", "on":
			if has, err := store.HasContent(ctx); err != nil {
				return nil, "", err
			} else if has {
				if o.Mode == "on" {
					return nil, "", errors.New("this data dir already holds unencrypted files; encryption can only be chosen for a new data dir")
				}
				want = "off"
			}
		default:
			return nil, "", fmt.Errorf("unknown encryption mode %q", o.Mode)
		}
		if mode, err = store.SetSettingOnce(ctx, "encryption", []byte(want)); err != nil {
			return nil, "", err
		}
	}
	switch string(mode) {
	case "off":
		if o.Mode == "on" {
			return nil, "", errors.New("this data dir was created without encryption at rest; it cannot be switched on later")
		}
		return nil, "encryption at rest is OFF for this data dir (it was created unencrypted)", nil
	case "on":
	default:
		return nil, "", fmt.Errorf("corrupt encryption setting %q", mode)
	}
	if o.Mode == "off" {
		return nil, "", errors.New("this data dir is encrypted; --encryption off is not possible")
	}
	key, created, err := loadMasterKey(ctx, dir, store, o)
	if err != nil {
		return nil, "", err
	}
	kr, err = store.OpenKeyring(ctx, key)
	if err != nil {
		return nil, "", err
	}
	note = "encryption at rest is on"
	if created {
		note = "generated a new master key at " + firstNonEmpty(o.KeyFile, dir.MasterKey()) +
			": BACK IT UP somewhere other than this server's data volume; without it all stored files are unreadable"
	}
	return kr, note, nil
}

func loadMasterKey(ctx context.Context, dir DataDir, store *meta.Store, o EncryptionOptions) ([]byte, bool, error) {
	decode := func(s string) ([]byte, error) {
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
		if err != nil || len(k) != 32 {
			return nil, errors.New("master key must be 32 bytes, base64-encoded")
		}
		return k, nil
	}
	if o.KeyB64 != "" {
		k, err := decode(o.KeyB64)
		return k, false, err
	}
	path := firstNonEmpty(o.KeyFile, dir.MasterKey())
	b, err := os.ReadFile(path)
	if err == nil {
		k, err := decode(string(b))
		return k, false, err
	}
	if errors.Is(err, os.ErrPermission) {
		return nil, false, fmt.Errorf("master key %s isn't readable by uid %d: on the host, chown 65532:65532 the key file and chmod it 0400: %w", path, os.Getuid(), err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}

	if check, err := store.Setting(ctx, "kek_check"); err != nil {
		return nil, false, err
	} else if check != nil {
		return nil, false, fmt.Errorf("master key %s is missing but this data dir is encrypted: restore it (or pass SS_MASTER_KEY); refusing to start", path)
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(k) + "\n"); err != nil {
		return nil, false, err
	}
	return k, true, nil
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}
