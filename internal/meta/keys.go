package meta

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"sync"
)

var ErrWrongMasterKey = errors.New("master key does not match this data dir")

func (s *Store) Setting(ctx context.Context, k string) ([]byte, error) {
	var v []byte
	err := s.db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, k).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

func (s *Store) SetSettingOnce(ctx context.Context, k string, v []byte) ([]byte, error) {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(k, v) VALUES(?, ?) ON CONFLICT DO NOTHING`, k, v); err != nil {
		return nil, err
	}
	return s.Setting(ctx, k)
}

func (s *Store) HasContent(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM files LIMIT 1)`).Scan(&n)
	return n > 0, err
}

type Keyring struct {
	store *Store
	kek   cipher.AEAD
	mu    sync.Mutex
	cache map[string][]byte
}

const kekCheckValue = "shadowsync master key check v1"

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(key))
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func wrap(a cipher.AEAD, plain []byte, aad string) ([]byte, error) {
	n := make([]byte, a.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	return a.Seal(n, n, plain, []byte(aad)), nil
}

func unwrap(a cipher.AEAD, blob []byte, aad string) ([]byte, error) {
	ns := a.NonceSize()
	if len(blob) < ns+a.Overhead() {
		return nil, ErrWrongMasterKey
	}
	p, err := a.Open(nil, blob[:ns], blob[ns:], []byte(aad))
	if err != nil {
		return nil, ErrWrongMasterKey
	}
	return p, nil
}

func (s *Store) OpenKeyring(ctx context.Context, kek []byte) (*Keyring, error) {
	a, err := newAEAD(kek)
	if err != nil {
		return nil, err
	}
	check, err := s.Setting(ctx, "kek_check")
	if err != nil {
		return nil, err
	}
	if check == nil {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM engagement_keys`).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, errors.New("data keys exist but no master key check value: refusing to continue")
		}
		w, err := wrap(a, []byte(kekCheckValue), "kek_check")
		if err != nil {
			return nil, err
		}
		if check, err = s.SetSettingOnce(ctx, "kek_check", w); err != nil {
			return nil, err
		}
	}
	if p, err := unwrap(a, check, "kek_check"); err != nil || string(p) != kekCheckValue {
		return nil, ErrWrongMasterKey
	}
	return &Keyring{store: s, kek: a, cache: map[string][]byte{}}, nil
}

func dekAAD(eng string) string { return "shadowsync dek v1:" + eng }

func (k *Keyring) DEK(ctx context.Context, eng string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if d, ok := k.cache[eng]; ok {
		return d, nil
	}
	var w []byte
	err := k.store.db.QueryRowContext(ctx, `SELECT wrapped FROM engagement_keys WHERE eng=?`, eng).Scan(&w)
	if errors.Is(err, sql.ErrNoRows) {
		dek := make([]byte, 32)
		if _, err := rand.Read(dek); err != nil {
			return nil, err
		}
		nw, werr := wrap(k.kek, dek, dekAAD(eng))
		if werr != nil {
			return nil, werr
		}
		if _, err := k.store.db.ExecContext(ctx, `INSERT INTO engagement_keys(eng, wrapped, created_at) VALUES(?,?,?) ON CONFLICT DO NOTHING`,
			eng, nw, k.store.now().Unix()); err != nil {
			return nil, err
		}
		err = k.store.db.QueryRowContext(ctx, `SELECT wrapped FROM engagement_keys WHERE eng=?`, eng).Scan(&w)
	}
	if err != nil {
		return nil, err
	}
	dek, err := unwrap(k.kek, w, dekAAD(eng))
	if err != nil {
		return nil, fmt.Errorf("unwrapping data key of %s: %w", eng, err)
	}
	k.cache[eng] = dek
	return dek, nil
}

func (s *Store) ETagInUse(ctx context.Context, eng, etag string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM files WHERE eng=? AND etag=? AND deleted=0 LIMIT 1`, eng, etag).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) LiveETags(ctx context.Context, eng string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT etag FROM files WHERE eng=? AND deleted=0`, eng)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) EngagementIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM engagements ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
