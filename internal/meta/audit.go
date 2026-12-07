package meta

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxAuditName  = 64
	maxAuditShort = 256
	maxAuditLong  = 4096
)

type AuditEntry struct {
	Actor, Device, Action, Eng, Path, Reason string
	Allowed                                  bool
}

func Clip(s string, n int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func (s *Store) Audit(ctx context.Context, e AuditEntry) error {
	_, err := s.db.DB.ExecContext(context.WithoutCancel(ctx), rebind(`INSERT INTO audit(ts, actor, device, action, eng, path, allowed, reason) VALUES(?,?,?,?,?,?,?,?)`),
		storable([]any{s.ts(), Clip(e.Actor, maxAuditShort), Clip(e.Device, maxAuditShort), Clip(e.Action, maxAuditShort),
			Clip(e.Eng, maxAuditShort), Clip(e.Path, maxAuditLong), b2i(e.Allowed), Clip(e.Reason, maxAuditLong)})...)
	if err != nil {
		return fmt.Errorf("audit %s: %w", e.Action, err)
	}
	return nil
}

func (s *Store) PruneAudit(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	for {
		res, err := s.db.ExecContext(ctx, `DELETE FROM audit WHERE id IN (SELECT id FROM audit WHERE ts<? ORDER BY id LIMIT 5000)`, before.Unix())
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
		if n < 5000 {
			return total, nil
		}
	}
}

func (s *Store) CountAudit(ctx context.Context, action string, allowed bool) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit WHERE action=? AND allowed=?`, action, b2i(allowed)).Scan(&n)
	return n, err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
