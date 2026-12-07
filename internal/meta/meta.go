package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	neturl "net/url"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrPrecondition   = errors.New("precondition failed")
	ErrCaseCollision  = errors.New("path collides case-insensitively with an existing file")
	ErrCursorExpired  = errors.New("change cursor expired; resync from snapshot")
	ErrRevoked        = errors.New("identity revoked")
	ErrUnknownDevice  = errors.New("unknown device")
	ErrReplacedCert   = errors.New("certificate was replaced by a newer one")
	ErrExists         = errors.New("already exists")
	ErrNotMember      = errors.New("not a member")
	ErrLastLead       = errors.New("engagement must keep at least one owner")
	ErrInvalidRequest = errors.New("invalid request")
)

type Store struct {
	db  *DB
	now func() time.Time
}

const maxConns = 16

func Open(ctx context.Context, url string) (*Store, error) {
	if !strings.HasPrefix(url, "postgres://") && !strings.HasPrefix(url, "postgresql://") {
		return nil, errors.New("database URL must start with postgres:// (SS_DATABASE_URL)")
	}
	if u, err := neturl.Parse(url); err != nil || (u.User == nil && strings.Contains(u.Path+u.RawQuery+u.Fragment, "@")) {
		return nil, errors.New("database URL is malformed (SS_DATABASE_URL): use a hex password, e.g. openssl rand -hex 24, or percent-encode it")
	}
	sqldb, err := sql.Open("pgx", url)
	if err != nil {
		return nil, err
	}
	sqldb.SetMaxOpenConns(maxConns)
	sqldb.SetMaxIdleConns(maxConns)
	sqldb.SetConnMaxIdleTime(5 * time.Minute)
	db := &DB{sqldb}
	if err := sqldb.PingContext(ctx); err != nil {
		sqldb.Close()
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	if err := migrate(ctx, db, time.Now().Unix()); err != nil {
		sqldb.Close()
		return nil, err
	}
	return &Store{db: db, now: time.Now}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) SetClock(f func() time.Time) { s.now = f }

func (s *Store) ts() int64 { return s.now().Unix() }

func (s *Store) Now() time.Time { return s.now() }

func (s *Store) tx(ctx context.Context, f func(*Tx) error) error {
	return s.db.writeTx(ctx, f)
}
