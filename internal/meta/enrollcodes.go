package meta

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

var (
	ErrCodeInvalid = errors.New("enrollment code not recognised: check it was copied completely, or create a new one in the web console (Account → Devices → Add device)")
	ErrCodeExpired = errors.New("enrollment code expired: create a new one in the web console (Account → Devices → Add device)")
	ErrCodeUsed    = errors.New("enrollment code already used: each code adds one device; create a new one in the web console (Account → Devices → Add device)")

	ErrCodeRevoked = errors.New("enrollment code cancelled, or its user no longer has access: ask an admin")
)

const (
	EnrollCodePrefix     = "ssc_"
	DefaultEnrollCodeTTL = 15 * time.Minute
	MaxEnrollCodeTTL     = 24 * time.Hour
	MinEnrollCodeTTL     = time.Minute

	EnrollCodeRetention = 7 * 24 * time.Hour
	maxDeviceNameLen    = 64
	codeIDLen           = 16
	codeSecretLen       = 32
)

type EnrollCode struct {
	ID           string     `json:"id"`
	User         string     `json:"user"`
	DeviceName   string     `json:"device_name,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	CreatedBy    string     `json:"created_by"`
	ExpiresAt    time.Time  `json:"expires_at"`
	UsedAt       *time.Time `json:"used_at,omitempty"`
	UsedByDevice string     `json:"used_by_device,omitempty"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
}

func FormatEnrollCode(id, secret, caPin string) string {
	return EnrollCodePrefix + id + "_" + secret + "." + caPin
}

func IsEnrollCode(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), EnrollCodePrefix) }

func ParseEnrollCode(code string) (id, secret, pin string, err error) {
	body, pin, _ := strings.Cut(strings.TrimSpace(code), ".")
	rest, ok := strings.CutPrefix(body, EnrollCodePrefix)
	if !ok {
		return "", "", "", ErrCodeInvalid
	}
	id, secret, ok = strings.Cut(rest, "_")
	if !ok || len(id) != codeIDLen || len(secret) != codeSecretLen {
		return "", "", "", ErrCodeInvalid
	}
	if _, err := hex.DecodeString(id); err != nil {
		return "", "", "", ErrCodeInvalid
	}
	return id, secret, pin, nil
}

func cleanDeviceName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if len(n) > maxDeviceNameLen {
		return "", fmt.Errorf("%w: device name longer than %d characters", ErrInvalidRequest, maxDeviceNameLen)
	}
	for _, r := range n {
		if !unicode.IsPrint(r) {
			return "", fmt.Errorf("%w: device name has control characters", ErrInvalidRequest)
		}
	}
	return n, nil
}

func (s *Store) CreateEnrollCode(ctx context.Context, operator, deviceName string, ttl time.Duration, createdBy string) (EnrollCode, string, error) {
	if ttl == 0 {
		ttl = DefaultEnrollCodeTTL
	}
	if ttl < MinEnrollCodeTTL || ttl > MaxEnrollCodeTTL {
		return EnrollCode{}, "", fmt.Errorf("%w: a code must expire after %s to %s", ErrInvalidRequest, MinEnrollCodeTTL, MaxEnrollCodeTTL)
	}
	name, err := cleanDeviceName(deviceName)
	if err != nil {
		return EnrollCode{}, "", err
	}
	op, err := s.GetOperator(ctx, operator)
	if err != nil {
		return EnrollCode{}, "", err
	}
	if op.Revoked {
		return EnrollCode{}, "", ErrRevoked
	}
	idb := make([]byte, codeIDLen/2)
	if _, err := rand.Read(idb); err != nil {
		return EnrollCode{}, "", err
	}
	now := s.now().Truncate(time.Second)
	c := EnrollCode{ID: hex.EncodeToString(idb), User: operator, DeviceName: name, CreatedAt: now.UTC(), CreatedBy: createdBy,
		ExpiresAt: now.Add(ttl).UTC()}
	secret := randToken(20)
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO enroll_codes(id, operator, hash, created_at, expires_at, created_by, device_name) VALUES(?,?,?,?,?,?,?)`,
		c.ID, operator, sha(secret), c.CreatedAt.Unix(), c.ExpiresAt.Unix(), createdBy, name)
	if err != nil {
		return EnrollCode{}, "", err
	}
	return c, secret, nil
}

func (s *Store) AllPendingEnrollCodes(ctx context.Context) ([]EnrollCode, error) {
	out, err := queryAll(ctx, s.db, scanEnrollCode,
		`SELECT id, operator, device_name, created_at, created_by, expires_at, used_at, used_by_device, revoked_at
		 FROM enroll_codes WHERE used_at IS NULL AND revoked_at IS NULL AND expires_at>? ORDER BY created_at DESC, id`,
		s.ts())
	if out == nil {
		out = []EnrollCode{}
	}
	return out, err
}

func (s *Store) PendingEnrollCodes(ctx context.Context, operator string) ([]EnrollCode, error) {
	out, err := queryAll(ctx, s.db, scanEnrollCode,
		`SELECT id, operator, device_name, created_at, created_by, expires_at, used_at, used_by_device, revoked_at
		 FROM enroll_codes WHERE operator=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at>? ORDER BY created_at DESC, id`,
		operator, s.ts())
	if out == nil {
		out = []EnrollCode{}
	}
	return out, err
}

func (s *Store) EnrollCodeByID(ctx context.Context, id string) (EnrollCode, error) {
	out, err := queryAll(ctx, s.db, scanEnrollCode,
		`SELECT id, operator, device_name, created_at, created_by, expires_at, used_at, used_by_device, revoked_at
		 FROM enroll_codes WHERE id=?`, id)
	if err != nil {
		return EnrollCode{}, err
	}
	if len(out) == 0 {
		return EnrollCode{}, ErrNotFound
	}
	return out[0], nil
}

func scanEnrollCode(rows *sql.Rows) (EnrollCode, error) {
	var c EnrollCode
	var created, exp int64
	var used, rev sql.NullInt64
	var dev sql.NullString
	err := rows.Scan(&c.ID, &c.User, &c.DeviceName, &created, &c.CreatedBy, &exp, &used, &dev, &rev)
	c.CreatedAt, c.ExpiresAt, c.UsedByDevice = time.Unix(created, 0).UTC(), time.Unix(exp, 0).UTC(), dev.String
	if used.Valid {
		t := time.Unix(used.Int64, 0).UTC()
		c.UsedAt = &t
	}
	if rev.Valid {
		t := time.Unix(rev.Int64, 0).UTC()
		c.RevokedAt = &t
	}
	return c, err
}

func (s *Store) RevokeEnrollCode(ctx context.Context, operator, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE enroll_codes SET revoked_at=? WHERE id=? AND operator=? AND used_at IS NULL AND revoked_at IS NULL AND expires_at>?`,
		s.ts(), id, operator, s.ts())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RedeemEnrollCode(ctx context.Context, id, secret string, gate func(user string) error, newID func() string,
	issue func(user, deviceID string) (serial string, notAfter time.Time, err error)) (EnrollCode, string, error) {
	var c EnrollCode
	var device string
	if user, err := s.enrollPrecheck(ctx, id, secret, gate); err != nil {
		c.ID, c.User = id, user
		return c, "", err
	}
	err := s.tx(ctx, func(tx *Tx) error {
		var hash string
		var exp int64
		var used, rev, opRev sql.NullInt64
		err := tx.QueryRowContext(ctx,
			`SELECT c.operator, c.hash, c.expires_at, c.used_at, c.revoked_at, o.revoked_at, c.device_name
			 FROM enroll_codes c JOIN operators o ON o.name=c.operator WHERE c.id=?`, id).
			Scan(&c.User, &hash, &exp, &used, &rev, &opRev, &c.DeviceName)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCodeInvalid
		}
		if err != nil {
			return err
		}
		c.ID = id
		if gate != nil {
			if err := gate(c.User); err != nil {
				return err
			}
		}
		if subtle.ConstantTimeCompare([]byte(hash), []byte(sha(secret))) != 1 {
			return ErrCodeInvalid
		}
		switch now := s.ts(); {
		case rev.Valid || opRev.Valid:
			return ErrCodeRevoked
		case used.Valid:
			return ErrCodeUsed
		case now >= exp:
			return ErrCodeExpired
		}
		device = newID()

		res, err := tx.ExecContext(ctx, `UPDATE enroll_codes SET used_at=?, used_by_device=? WHERE id=? AND used_at IS NULL AND revoked_at IS NULL`,
			s.ts(), device, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrCodeUsed
		}
		serial, notAfter, err := issue(c.User, device)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO devices(id, operator, serial, not_after, created_at) VALUES(?,?,?,?,?)`,
			device, c.User, serial, notAfter.Unix(), s.ts())
		return err
	})
	if err != nil {
		device = ""
	}
	return c, device, err
}

func (s *Store) enrollPrecheck(ctx context.Context, id, secret string, gate func(user string) error) (string, error) {
	var user, hash string
	err := s.db.QueryRowContext(ctx, `SELECT operator, hash FROM enroll_codes WHERE id=?`, id).Scan(&user, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrCodeInvalid
	}
	if err != nil {
		return "", err
	}
	if gate != nil {
		if err := gate(user); err != nil {
			return user, err
		}
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(sha(secret))) != 1 {
		return user, ErrCodeInvalid
	}
	return user, nil
}

func (s *Store) GCEnrollCodes(ctx context.Context, keep time.Duration) (expired, purged int, err error) {
	err = s.tx(ctx, func(tx *Tx) error {
		now := s.ts()
		type exp struct{ id, user string }
		list, err := queryAll(ctx, tx, func(rows *sql.Rows) (exp, error) {
			var e exp
			err := rows.Scan(&e.id, &e.user)
			return e, err
		}, `SELECT id, operator FROM enroll_codes WHERE used_at IS NULL AND revoked_at IS NULL AND expires_at<=? AND expire_audited=0`, now)
		if err != nil {
			return err
		}
		for _, e := range list {

			if _, err := tx.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, path, allowed, reason) VALUES(?,?,?,?,1,?)`,
				now, "system", "enroll_code.expire", e.id, "unused code of "+e.user+" expired"); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE enroll_codes SET expire_audited=1 WHERE id=?`, e.id); err != nil {
				return err
			}
		}
		expired = len(list)
		cutoff := now - int64(keep/time.Second)
		res, err := tx.ExecContext(ctx, `DELETE FROM enroll_codes WHERE expires_at<? OR used_at<? OR revoked_at<?`, cutoff, cutoff, cutoff)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		purged = int(n)
		return nil
	})
	return expired, purged, err
}
