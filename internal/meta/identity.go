package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

type Operator struct {
	Name    string
	Admin   bool
	Revoked bool
}

func (s *Store) EnsureOperator(ctx context.Context, name string, admin bool) error {
	if !pathnorm.ValidOperator(name) {
		return fmt.Errorf("%w: operator name %q", ErrInvalidRequest, name)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO operators(name, admin, created_at) VALUES(?,?,?)
		 ON CONFLICT(name) DO UPDATE SET admin = GREATEST(operators.admin, excluded.admin)`, name, b2i(admin), s.ts())
	return err
}

func (s *Store) GetOperator(ctx context.Context, name string) (Operator, error) {
	var o Operator
	var admin int
	var rev sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT name, admin, revoked_at FROM operators WHERE name=?`, name).Scan(&o.Name, &admin, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	o.Admin, o.Revoked = admin == 1, rev.Valid
	return o, err
}

func (s *Store) CreateEngagement(ctx context.Context, id string) error {
	return s.CreateEngagementBy(ctx, id, "")
}

func (s *Store) CreateEngagementBy(ctx context.Context, id, by string) error {
	return s.createEngagement(ctx, id, by, false)
}

func (s *Store) CreateOwnedEngagement(ctx context.Context, id, owner string) error {
	return s.createEngagement(ctx, id, owner, true)
}

func (s *Store) createEngagement(ctx context.Context, id, by string, owned bool) error {
	if !pathnorm.ValidEngagement(id) {
		return fmt.Errorf("%w: engagement id %q", ErrInvalidRequest, id)
	}
	err := s.tx(ctx, func(tx *Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO engagements(id, created_at, created_by) VALUES(?,?,?)`, id, s.ts(), by); err != nil || !owned {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO member_grants(eng, operator, source, role) VALUES(?,?,'direct',?)`,
			id, by, string(authz.RoleLead)); err != nil {
			return err
		}
		return recompute(ctx, tx, id, by)
	})
	if isUnique(err) {
		return ErrExists
	}
	return err
}

func (s *Store) EngagementExists(ctx context.Context, id string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM engagements WHERE id=?`, id).Scan(&n)
	return n == 1, err
}

func (s *Store) Role(ctx context.Context, eng, operator string) (authz.Role, error) {
	var r string
	err := s.db.QueryRowContext(ctx, `SELECT role FROM members WHERE eng=? AND operator=?`, eng, operator).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return authz.Role(r), err
}

type Membership struct {
	Engagement string     `json:"engagement"`
	Role       authz.Role `json:"role"`
}

func (s *Store) Memberships(ctx context.Context, operator string) ([]Membership, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT eng, role FROM members WHERE operator=? ORDER BY eng`, operator)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Membership
	for rows.Next() {
		var m Membership
		if err := rows.Scan(&m.Engagement, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Members(ctx context.Context, eng string) (map[string]authz.Role, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT operator, role FROM members WHERE eng=?`, eng)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]authz.Role{}
	for rows.Next() {
		var o, r string
		if err := rows.Scan(&o, &r); err != nil {
			return nil, err
		}
		out[o] = authz.Role(r)
	}
	return out, rows.Err()
}

const RenewGrace = 10 * time.Minute

func (s *Store) CheckIdentity(ctx context.Context, operator, deviceID, serial string) error {
	return s.checkIdentity(ctx, s.db, operator, deviceID, serial)
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) checkIdentity(ctx context.Context, q queryer, operator, deviceID, serial string) error {
	var devOp, cur string
	var prev sql.NullString
	var devRev, opRev, prevUntil sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT d.operator, d.serial, d.prev_serial, d.prev_until, d.revoked_at, o.revoked_at
		 FROM devices d JOIN operators o ON o.name=d.operator
		 WHERE d.id=?`,
		deviceID).Scan(&devOp, &cur, &prev, &prevUntil, &devRev, &opRev)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnknownDevice
	}
	if err != nil {
		return err
	}
	if devOp != operator {
		return ErrUnknownDevice
	}

	if devRev.Valid || opRev.Valid {
		return ErrRevoked
	}
	if !strings.EqualFold(serial, cur) && !(prev.Valid && strings.EqualFold(serial, prev.String) && prevUntil.Valid && s.ts() <= prevUntil.Int64) {
		return ErrReplacedCert
	}
	return nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *Store) RecordRenewal(ctx context.Context, deviceID, serial string, notAfter time.Time) error {
	return s.recordRenewal(ctx, s.db, deviceID, serial, notAfter)
}

func (s *Store) recordRenewal(ctx context.Context, e execer, deviceID, serial string, notAfter time.Time) error {
	_, err := e.ExecContext(ctx, `UPDATE devices SET prev_serial=serial, prev_until=?, serial=?, not_after=?, renewed_at=? WHERE id=?`,
		s.ts()+int64(RenewGrace/time.Second), serial, notAfter.Unix(), s.ts(), deviceID)
	return err
}

func (s *Store) RenewDevice(ctx context.Context, operator, deviceID, serial string, issue func() (newSerial string, notAfter time.Time, err error)) error {
	return s.tx(ctx, func(tx *Tx) error {
		if err := s.checkIdentity(ctx, tx, operator, deviceID, serial); err != nil {
			return err
		}
		ns, notAfter, err := issue()
		if err != nil {
			return err
		}
		return s.recordRenewal(ctx, tx, deviceID, ns, notAfter)
	})
}

func (s *Store) RevokeDevice(ctx context.Context, operator, deviceID string) error {
	return s.tx(ctx, func(tx *Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE devices SET revoked_at=? WHERE id=? AND operator=? AND revoked_at IS NULL`, s.ts(), deviceID, operator)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) RevokeOperator(ctx context.Context, operator string) error {
	return s.tx(ctx, func(tx *Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE operators SET revoked_at=? WHERE name=? AND revoked_at IS NULL`, s.ts(), operator)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE username=?`, operator); err != nil {
			return err
		}
		return recomputeOperator(ctx, tx, operator)
	})
}

type Device struct {
	ID        string     `json:"id"`
	Operator  string     `json:"operator"`
	NotAfter  time.Time  `json:"not_after"`
	Revoked   bool       `json:"revoked"`
	CreatedAt time.Time  `json:"created_at"`
	RenewedAt *time.Time `json:"renewed_at,omitempty"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`

	ClientVersion  string `json:"client_version,omitempty"`
	ClientPlatform string `json:"client_platform,omitempty"`
	PluginVersion  string `json:"plugin_version,omitempty"`
}

func (s *Store) Devices(ctx context.Context, operator string) ([]Device, error) {
	q := `SELECT id, operator, not_after, revoked_at, created_at, renewed_at, last_seen, client_version, client_platform, plugin_version FROM devices`
	var args []any
	if operator != "" {
		q += ` WHERE operator=?`
		args = append(args, operator)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	opt := func(v sql.NullInt64) *time.Time {
		if !v.Valid {
			return nil
		}
		t := time.Unix(v.Int64, 0).UTC()
		return &t
	}
	for rows.Next() {
		var d Device
		var na, created int64
		var rev, renewed, seen sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Operator, &na, &rev, &created, &renewed, &seen, &d.ClientVersion, &d.ClientPlatform, &d.PluginVersion); err != nil {
			return nil, err
		}
		d.NotAfter, d.Revoked, d.CreatedAt = time.Unix(na, 0).UTC(), rev.Valid, time.Unix(created, 0).UTC()
		d.RenewedAt, d.LastSeen = opt(renewed), opt(seen)
		out = append(out, d)
	}
	return out, rows.Err()
}

const DeviceSeenEvery = 5 * time.Minute

type DeviceClient struct {
	Version  string
	Platform string
	Plugin   string
}

func (s *Store) TouchDevice(ctx context.Context, id string, c DeviceClient) error {
	now := s.ts()
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET last_seen=?,
		client_version=CASE WHEN ?='' THEN client_version ELSE ? END,
		client_platform=CASE WHEN ?='' THEN client_platform ELSE ? END,
		plugin_version=CASE WHEN ?='' THEN plugin_version ELSE ? END
		WHERE id=? AND (last_seen IS NULL OR last_seen<?
			OR (?<>'' AND client_version<>?) OR (?<>'' AND client_platform<>?) OR (?<>'' AND plugin_version<>?))`,
		now, c.Version, c.Version, c.Platform, c.Platform, c.Plugin, c.Plugin,
		id, now-int64(DeviceSeenEvery/time.Second),
		c.Version, c.Version, c.Platform, c.Platform, c.Plugin, c.Plugin)
	return err
}
