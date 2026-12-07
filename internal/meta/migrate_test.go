package meta

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestMigration4KeepsKeyRevocations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := metatest.URL(t)
	sqldb, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	db := &DB{sqldb}
	now := int64(1_000_000_000)
	err = db.writeTx(ctx, func(tx *Tx) error {
		for _, m := range migrations[:3] {
			if err := m.apply(ctx, tx, now); err != nil {
				return err
			}
		}
		for _, q := range []string{
			`CREATE TABLE schema_version(v BIGINT NOT NULL)`,
			`INSERT INTO schema_version(v) VALUES(3)`,
			`INSERT INTO operators(name, created_at) VALUES('alice', 1)`,
			`INSERT INTO api_keys(id, operator, label, secret_hash, created_at, created_by, expires_at, revoked_at) VALUES
			   ('k-revoked', 'alice', 'l', 'h', 1, 'admin', NULL, 1700000000),
			   ('k-expired', 'alice', 'l', 'h', 1, 'admin', 1700000001, NULL),
			   ('k-future',  'alice', 'l', 'h', 1, 'admin', 4000000000, NULL),
			   ('k-forever', 'alice', 'l', 'h', 1, 'admin', NULL, NULL)`,
			`INSERT INTO devices(id, operator, serial, not_after, created_at, revoked_at, api_key_id) VALUES
			   ('d-revoked-key', 'alice', 's1', 1900000000, 1, NULL, 'k-revoked'),
			   ('d-expired-key', 'alice', 's2', 1900000000, 1, NULL, 'k-expired'),
			   ('d-future-key',  'alice', 's3', 1900000000, 1, NULL, 'k-future'),
			   ('d-forever-key', 'alice', 's4', 1900000000, 1, NULL, 'k-forever'),
			   ('d-code',        'alice', 's5', 1900000000, 1, NULL, NULL),
			   ('d-revoked',     'alice', 's6', 1900000000, 1, 1600000000, 'k-revoked')`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	sqldb.Close()
	if err != nil {
		t.Fatal(err)
	}

	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for dev, want := range map[string]error{
		"d-revoked-key": ErrRevoked, "d-expired-key": ErrRevoked, "d-revoked": ErrRevoked,
		"d-future-key": nil, "d-forever-key": nil, "d-code": nil,
	} {
		var serial string
		if err := s.db.QueryRowContext(ctx, `SELECT serial FROM devices WHERE id=?`, dev).Scan(&serial); err != nil {
			t.Fatal(err)
		}
		if err := s.CheckIdentity(ctx, "alice", dev, serial); !errors.Is(err, want) {
			t.Errorf("%s after migration 4: %v, want %v", dev, err, want)
		}
	}
	var rev int64
	if err := s.db.QueryRowContext(ctx, `SELECT revoked_at FROM devices WHERE id='d-revoked'`).Scan(&rev); err != nil || rev != 1600000000 {
		t.Fatalf("earlier revocation time overwritten: %d %v", rev, err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT revoked_at FROM devices WHERE id='d-expired-key'`).Scan(&rev); err != nil || rev != 1700000001 {
		t.Fatalf("expired key's device revoked at %d %v, want the key's expiry", rev, err)
	}
}

func TestOpenRejectsUnescapedPassword(t *testing.T) {
	t.Parallel()
	for _, pw := range []string{"ab/cd", "ab#cd", "ab?cd", "ab%zz", "12/34", "12#34", "12?34"} {
		_, err := Open(context.Background(), "postgres://shadowsync:"+pw+"@postgres:5432/shadowsync?sslmode=disable")
		if err == nil || !strings.Contains(err.Error(), "openssl rand -hex") || strings.Contains(err.Error(), pw) {
			t.Errorf("password %q: %v", pw, err)
		}
	}
}
