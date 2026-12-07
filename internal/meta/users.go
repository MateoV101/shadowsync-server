package meta

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

var (
	ErrSetupDone   = errors.New("setup is already complete")
	ErrSetupCode   = errors.New("wrong or expired setup code")
	errNoSetupCode = errors.New("no setup code: restart the server or run ss-server setup-code")
	setupCodeKey   = "setup_code_hash"
)

func (s *Store) SetupNeeded(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_users`).Scan(&n)
	return n == 0, err
}

func (s *Store) SetSetupCode(ctx context.Context, code string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(k, v) VALUES(?, ?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, setupCodeKey, []byte(sha(code)))
	return err
}

func (s *Store) SetupPrecheck(ctx context.Context, code string) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrSetupDone
	}
	var want []byte
	err := s.db.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, setupCodeKey).Scan(&want)
	if errors.Is(err, sql.ErrNoRows) {
		return errNoSetupCode
	}
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(want, []byte(sha(strings.TrimSpace(code)))) != 1 {
		return ErrSetupCode
	}
	return nil
}

func (s *Store) CompleteSetup(ctx context.Context, code, name, pwHash string) error {
	if !pathnorm.ValidOperator(name) {
		return fmt.Errorf("%w: username %q (lowercase letters, digits, - and _)", ErrInvalidRequest, name)
	}
	if err := s.SetupPrecheck(ctx, code); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_users`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSetupDone
		}
		var want []byte
		err := tx.QueryRowContext(ctx, `SELECT v FROM settings WHERE k=?`, setupCodeKey).Scan(&want)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoSetupCode
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare(want, []byte(sha(strings.TrimSpace(code)))) != 1 {
			return ErrSetupCode
		}

		var revoked sql.NullInt64
		switch err := tx.QueryRowContext(ctx, `SELECT revoked_at FROM operators WHERE name=?`, name).Scan(&revoked); {
		case err == nil && revoked.Valid:
			return fmt.Errorf("%w: %q belongs to a blocked or deleted user; choose another name", ErrInvalidRequest, name)
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO operators(name, admin, created_at) VALUES(?,1,?)
			ON CONFLICT(name) DO UPDATE SET admin=1`, name, s.ts()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO console_users(username, pw_hash, must_change, created_at, pw_changed_at) VALUES(?,?,0,?,?)`,
			name, pwHash, s.ts(), s.ts()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE k=?`, setupCodeKey)
		return err
	})
}

type UserInfo struct {
	Name       string    `json:"name"`
	Admin      bool      `json:"admin"`
	Revoked    bool      `json:"revoked"`
	Deleted    bool      `json:"deleted"`
	Login      bool      `json:"login"`
	MustChange bool      `json:"must_change"`
	Devices    int       `json:"devices"`
	CreatedAt  time.Time `json:"created_at"`
}

func (s *Store) ListUsers(ctx context.Context) ([]UserInfo, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT o.name, o.admin, (o.revoked_at IS NOT NULL)::int, (u.username IS NOT NULL AND u.disabled_at IS NULL)::int, COALESCE(u.must_change, 0), o.created_at,
		  (SELECT COUNT(*) FROM devices d WHERE d.operator=o.name AND d.revoked_at IS NULL),
		  (SELECT COUNT(*) FROM settings st WHERE st.k = 'deleted.' || o.name)
		FROM operators o LEFT JOIN console_users u ON u.username=o.name ORDER BY o.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserInfo{}
	for rows.Next() {
		var u UserInfo
		var admin, rev, login, mc, del int
		var created int64
		if err := rows.Scan(&u.Name, &admin, &rev, &login, &mc, &created, &u.Devices, &del); err != nil {
			return nil, err
		}
		u.Admin, u.Revoked, u.Login, u.MustChange, u.CreatedAt, u.Deleted = admin == 1, rev == 1, login == 1, mc == 1, time.Unix(created, 0).UTC(), del > 0
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreateUser(ctx context.Context, name, pwHash string, admin bool) error {
	if !pathnorm.ValidOperator(name) {
		return fmt.Errorf("%w: username %q (lowercase letters, digits, - and _)", ErrInvalidRequest, name)
	}
	return s.tx(ctx, func(tx *Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO operators(name, admin, created_at) VALUES(?,?,?)`, name, b2i(admin), s.ts()); err != nil {
			if isUnique(err) {
				return ErrExists
			}
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO console_users(username, pw_hash, must_change, created_at) VALUES(?,?,1,?)
			ON CONFLICT(username) DO UPDATE SET pw_hash=excluded.pw_hash, must_change=1, disabled_at=NULL`, name, pwHash, s.ts())
		return err
	})
}

func (s *Store) SetTemporaryPassword(ctx context.Context, name, pwHash string) error {
	return s.tx(ctx, func(tx *Tx) error {
		var revoked sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT revoked_at FROM operators WHERE name=?`, name).Scan(&revoked)
		switch {
		case errors.Is(err, sql.ErrNoRows):

			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_users WHERE username=?`, name).Scan(&n); err != nil || n == 0 {
				if err == nil {
					err = ErrNotFound
				}
				return err
			}
		case err != nil:
			return err
		case revoked.Valid:
			var deleted int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE k=?`, "deleted."+name).Scan(&deleted); err != nil {
				return err
			}
			if deleted > 0 {
				return ErrRevoked
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO console_users(username, pw_hash, must_change, created_at) VALUES(?,?,1,?)
			ON CONFLICT(username) DO UPDATE SET pw_hash=excluded.pw_hash, must_change=1, disabled_at=NULL, pw_changed_at=?`,
			name, pwHash, s.ts(), s.ts()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE username=?`, name)
		return err
	})
}

func activeAdminsExcept(ctx context.Context, tx *Tx, name string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM operators o JOIN console_users u ON u.username=o.name
		WHERE o.admin=1 AND o.revoked_at IS NULL AND u.disabled_at IS NULL AND o.name<>?`, name).Scan(&n)
	return n, err
}

func (s *Store) SetUserAdmin(ctx context.Context, name string, admin bool) error {
	return s.tx(ctx, func(tx *Tx) error {
		if !admin {
			if n, err := activeAdminsExcept(ctx, tx, name); err != nil {
				return err
			} else if n == 0 {
				return ErrLastAdmin
			}
		}
		res, err := tx.ExecContext(ctx, `UPDATE operators SET admin=? WHERE name=? AND revoked_at IS NULL`, b2i(admin), name)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) RevokeUser(ctx context.Context, name string) error {
	return s.tx(ctx, func(tx *Tx) error {
		var admin int
		err := tx.QueryRowContext(ctx, `SELECT admin FROM operators WHERE name=? AND revoked_at IS NULL`, name).Scan(&admin)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if admin == 1 {
			if n, err := activeAdminsExcept(ctx, tx, name); err != nil {
				return err
			} else if n == 0 {
				return ErrLastAdmin
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE operators SET revoked_at=? WHERE name=?`, s.ts(), name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE username=?`, name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE k=?`, "tour."+name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE enroll_codes SET revoked_at=? WHERE operator=? AND used_at IS NULL AND revoked_at IS NULL`, s.ts(), name); err != nil {
			return err
		}
		return recomputeOperator(ctx, tx, name)
	})
}

func (s *Store) UnblockUser(ctx context.Context, name string) error {
	return s.tx(ctx, func(tx *Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM operators o JOIN console_users u ON u.username=o.name
			WHERE o.name=? AND o.revoked_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM settings WHERE k = 'deleted.' || o.name)`, name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `UPDATE operators SET revoked_at=NULL WHERE name=?`, name); err != nil {
			return err
		}
		return recomputeOperator(ctx, tx, name)
	})
}

func (s *Store) DeleteUser(ctx context.Context, name string) error {
	return s.tx(ctx, func(tx *Tx) error {
		var revoked sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT revoked_at FROM operators WHERE name=?`, name).Scan(&revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !revoked.Valid {
			return fmt.Errorf("%w: block %s before deleting them", ErrInvalidRequest, name)
		}
		var owned string
		err = tx.QueryRowContext(ctx, `SELECT eng FROM member_grants WHERE operator=? AND role='lead' ORDER BY eng LIMIT 1`, name).Scan(&owned)
		if err == nil {
			return fmt.Errorf("%w: %s owns %s; hand it to someone else first", ErrInvalidRequest, name, owned)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		for _, q := range []string{
			`DELETE FROM console_sessions WHERE username=?`,
			`DELETE FROM console_users WHERE username=?`,
			`DELETE FROM enroll_codes WHERE operator=?`,
			`DELETE FROM devices WHERE operator=?`,
			`DELETE FROM team_members WHERE operator=?`,
			`DELETE FROM member_grants WHERE operator=?`,
			`DELETE FROM members WHERE operator=?`,
		} {
			if _, err := tx.ExecContext(ctx, q, name); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE k=?`, "tour."+name); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings(k, v) VALUES(?, ?) ON CONFLICT(k) DO NOTHING`, "deleted."+name, []byte(time.Unix(s.ts(), 0).UTC().Format(time.RFC3339)))
		return err
	})
}
