package meta

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

var (
	ErrBadCredentials = errors.New("invalid credentials")
	ErrSessionInvalid = errors.New("session invalid or expired")
)

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func randToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

type ConsoleUser struct {
	Username   string
	Hash       string
	MustChange bool
	Disabled   bool
	Admin      bool
}

func (s *Store) CountConsoleUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_users`).Scan(&n)
	return n, err
}

func (s *Store) CreateConsoleUser(ctx context.Context, username, hash string, mustChange bool) error {
	if !pathnorm.ValidOperator(username) {
		return fmt.Errorf("%w: username %q", ErrInvalidRequest, username)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO console_users(username, pw_hash, must_change, created_at) VALUES(?,?,?,?)`,
		username, hash, b2i(mustChange), s.ts())
	if err != nil && isUnique(err) {
		return ErrExists
	}
	return err
}

func (s *Store) GetConsoleUser(ctx context.Context, username string) (ConsoleUser, error) {
	var u ConsoleUser
	var mc, admin, revoked int
	var dis sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT u.username, u.pw_hash, u.must_change, u.disabled_at, COALESCE(o.admin, 0), (o.revoked_at IS NOT NULL)::int
		FROM console_users u LEFT JOIN operators o ON o.name=u.username WHERE u.username=?`, username).
		Scan(&u.Username, &u.Hash, &mc, &dis, &admin, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	u.MustChange, u.Disabled, u.Admin = mc == 1, dis.Valid || revoked == 1, admin == 1
	return u, err
}

func (s *Store) SetConsolePassword(ctx context.Context, username, hash string, mustChange bool) error {
	return s.tx(ctx, func(tx *Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE console_users SET pw_hash=?, must_change=?, pw_changed_at=? WHERE username=?`,
			hash, b2i(mustChange), s.ts(), username)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE username=?`, username)
		return err
	})
}

type SessionPolicy struct {
	Idle     time.Duration
	Absolute time.Duration
}

func (s *Store) CreateSession(ctx context.Context, username string) (string, error) {
	tok := randToken(32)
	_, err := s.db.ExecContext(ctx, `INSERT INTO console_sessions(token_hash, username, created_at, last_seen) VALUES(?,?,?,?)`,
		sha(tok), username, s.ts(), s.ts())
	return tok, err
}

func (s *Store) Session(ctx context.Context, token string, p SessionPolicy) (ConsoleUser, error) {
	var u ConsoleUser
	var one int
	switch err := s.db.QueryRowContext(ctx, `SELECT 1 FROM console_sessions WHERE token_hash=?`, sha(token)).Scan(&one); {
	case errors.Is(err, sql.ErrNoRows):
		return u, ErrSessionInvalid
	case err != nil:
		return u, err
	}
	err := s.tx(ctx, func(tx *Tx) error {
		var created, seen int64
		var mc, admin int
		err := tx.QueryRowContext(ctx,
			`SELECT s.username, s.created_at, s.last_seen, u.must_change, COALESCE(o.admin, 0) FROM console_sessions s
			 JOIN console_users u ON u.username=s.username LEFT JOIN operators o ON o.name=u.username
			 WHERE s.token_hash=? AND u.disabled_at IS NULL AND o.revoked_at IS NULL`, sha(token)).
			Scan(&u.Username, &created, &seen, &mc, &admin)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSessionInvalid
		}
		if err != nil {
			return err
		}
		now := s.ts()
		if now-seen > int64(p.Idle/time.Second) || now-created > int64(p.Absolute/time.Second) {
			_, _ = tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE token_hash=?`, sha(token))
			return ErrSessionInvalid
		}
		u.MustChange, u.Admin = mc == 1, admin == 1
		_, err = tx.ExecContext(ctx, `UPDATE console_sessions SET last_seen=? WHERE token_hash=?`, now, sha(token))
		return err
	})
	if errors.Is(err, ErrSessionInvalid) {

		_, _ = s.db.ExecContext(ctx, `DELETE FROM console_sessions WHERE token_hash=? AND (?-last_seen>? OR ?-created_at>?)`,
			sha(token), s.ts(), int64(p.Idle/time.Second), s.ts(), int64(p.Absolute/time.Second))
	}
	return u, err
}

func (s *Store) PruneSessions(ctx context.Context, p SessionPolicy) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM console_sessions WHERE ?-last_seen>? OR ?-created_at>?`,
		s.ts(), int64(p.Idle/time.Second), s.ts(), int64(p.Absolute/time.Second))
	return err
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM console_sessions WHERE token_hash=?`, sha(token))
	return err
}

type EngagementInfo struct {
	ID      string            `json:"id"`
	Members map[string]string `json:"members"`
}

func (s *Store) ListEngagements(ctx context.Context) ([]EngagementInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.id, m.operator, m.role FROM engagements e LEFT JOIN members m ON m.eng=e.id ORDER BY e.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EngagementInfo{}
	idx := map[string]int{}
	for rows.Next() {
		var id string
		var op, role sql.NullString
		if err := rows.Scan(&id, &op, &role); err != nil {
			return nil, err
		}
		i, ok := idx[id]
		if !ok {
			i = len(out)
			idx[id] = i
			out = append(out, EngagementInfo{ID: id, Members: map[string]string{}})
		}
		if op.Valid {
			out[i].Members[op.String] = role.String
		}
	}
	return out, rows.Err()
}

type AuditRow struct {
	ID      int64     `json:"id"`
	TS      time.Time `json:"ts"`
	Actor   string    `json:"actor"`
	Device  string    `json:"device,omitempty"`
	Action  string    `json:"action"`
	Eng     string    `json:"engagement,omitempty"`
	Path    string    `json:"path,omitempty"`
	Allowed bool      `json:"allowed"`
	Reason  string    `json:"reason,omitempty"`

	Group string `json:"group"`
}

var actionGroups = map[string][]string{
	"read":   {"get", "read", "export", "export-start", "export-download"},
	"create": {"create-engagement", "create-team", "create-user", "create-operator", "team-add", "enroll_code.create"},
	"update": {"put", "set-member", "user-admin", "unblock-user", "password-policy", "archive", "archive-start", "restore", "restore-start"},
	"delete": {"delete", "delete-team", "remove-member", "team-remove", "revoke", "revoke-user", "delete-user", "revoke-device", "enroll_code.revoke", "enroll_code.expire"},
	"auth":   {"auth", "login", "renew", "password", "reset-password", "setup", "enroll_code.redeem"},
}

func ActionGroup(action string) string {
	a := strings.TrimPrefix(action, "console-")
	for g, list := range actionGroups {
		for _, x := range list {
			if x == a {
				return g
			}
		}
	}
	return "other"
}

func actionGroupCond(g string) (string, []any) {
	norm := `(CASE WHEN action LIKE 'console-%' THEN substr(action, 9) ELSE action END)`
	in := func(list []string) (string, []any) {
		args := make([]any, len(list))
		for i, x := range list {
			args[i] = x
		}
		return strings.TrimSuffix(strings.Repeat("?,", len(list)), ","), args
	}
	if list, ok := actionGroups[g]; ok {
		q, args := in(list)
		return norm + " IN (" + q + ")", args
	}
	var all []string
	for _, list := range actionGroups {
		all = append(all, list...)
	}
	q, args := in(all)
	return norm + " NOT IN (" + q + ")", args
}

func (s *Store) RecentAudit(ctx context.Context, limit int) ([]AuditRow, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ts, COALESCE(actor,''), COALESCE(device,''), action, COALESCE(eng,''), COALESCE(path,''), allowed, COALESCE(reason,'')
		 FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditRow{}
	for rows.Next() {
		var r AuditRow
		var ts int64
		var allowed int
		if err := rows.Scan(&r.ID, &ts, &r.Actor, &r.Device, &r.Action, &r.Eng, &r.Path, &allowed, &r.Reason); err != nil {
			return nil, err
		}
		r.TS, r.Allowed, r.Group = time.Unix(ts, 0).UTC(), allowed == 1, ActionGroup(r.Action)
		out = append(out, r)
	}
	return out, rows.Err()
}

var ErrLastAdmin = errors.New("at least one admin who can sign in must remain")

type ConsoleUserInfo struct {
	Username   string    `json:"username"`
	MustChange bool      `json:"must_change"`
	Disabled   bool      `json:"disabled"`
	CreatedAt  time.Time `json:"created_at"`
}

func (s *Store) ListConsoleUsers(ctx context.Context) ([]ConsoleUserInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT username, must_change, (disabled_at IS NOT NULL)::int, created_at FROM console_users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConsoleUserInfo{}
	for rows.Next() {
		var u ConsoleUserInfo
		var mc, dis int
		var created int64
		if err := rows.Scan(&u.Username, &mc, &dis, &created); err != nil {
			return nil, err
		}
		u.MustChange, u.Disabled, u.CreatedAt = mc == 1, dis == 1, time.Unix(created, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) SetConsoleUserDisabled(ctx context.Context, username string, disabled bool) error {
	return s.tx(ctx, func(tx *Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM console_users WHERE username=?`, username).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		if !disabled {
			_, err := tx.ExecContext(ctx, `UPDATE console_users SET disabled_at=NULL WHERE username=?`, username)
			return err
		}
		others, err := activeAdminsExcept(ctx, tx, username)
		if err != nil {
			return err
		}
		var isAdmin int
		_ = tx.QueryRowContext(ctx, `SELECT admin FROM operators WHERE name=?`, username).Scan(&isAdmin)
		if isAdmin == 1 && others == 0 {
			return ErrLastAdmin
		}
		if _, err := tx.ExecContext(ctx, `UPDATE console_users SET disabled_at=? WHERE username=?`, s.ts(), username); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE username=?`, username)
		return err
	})
}

func (s *Store) SetOperatorAdmin(ctx context.Context, name string, admin bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE operators SET admin=? WHERE name=? AND revoked_at IS NULL`, b2i(admin), name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type AuditFilter struct {
	Text    string
	Eng     string
	Allowed *bool
	Group   string
	Since   time.Time
}

func (s *Store) AuditPage(ctx context.Context, f AuditFilter, before int64, limit int) ([]AuditRow, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where, args := []string{"1=1"}, []any{}
	if f.Text != "" {
		like := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(strings.ToLower(f.Text)) + "%"
		where = append(where, `LOWER(COALESCE(actor,'')||' '||action||' '||COALESCE(eng,'')||' '||COALESCE(path,'')||' '||COALESCE(reason,'')) LIKE ? ESCAPE '\'`)
		args = append(args, like)
	}
	if f.Eng != "" {
		where = append(where, "eng=?")
		args = append(args, f.Eng)
	}
	if f.Allowed != nil {
		where = append(where, "allowed=?")
		args = append(args, b2i(*f.Allowed))
	}
	if f.Group != "" {
		c, a := actionGroupCond(f.Group)
		where = append(where, c)
		args = append(args, a...)
	}
	if !f.Since.IsZero() {
		where = append(where, "ts>=?")
		args = append(args, f.Since.Unix())
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	pageCond, pageArgs := cond, append([]any{}, args...)
	if before > 0 {
		pageCond += " AND id<?"
		pageArgs = append(pageArgs, before)
	}

	q := `SELECT id, ts, COALESCE(actor,''), COALESCE(device,''), action, COALESCE(eng,''), COALESCE(path,''), allowed, COALESCE(reason,'')
		 FROM audit WHERE ` + pageCond + ` ORDER BY id DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, append(pageArgs, limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditRow{}
	for rows.Next() {
		var r AuditRow
		var ts int64
		var allowed int
		if err := rows.Scan(&r.ID, &ts, &r.Actor, &r.Device, &r.Action, &r.Eng, &r.Path, &allowed, &r.Reason); err != nil {
			return nil, 0, err
		}
		r.TS, r.Allowed, r.Group = time.Unix(ts, 0).UTC(), allowed == 1, ActionGroup(r.Action)
		out = append(out, r)
	}
	return out, total, rows.Err()
}
