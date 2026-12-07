package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

const broadcastsSchema = `
CREATE TABLE broadcasts(
  engagement TEXT COLLATE "C" NOT NULL, id BIGINT NOT NULL,
  operator TEXT COLLATE "C" NOT NULL, device_id TEXT COLLATE "C" NOT NULL,
  agent TEXT COLLATE "C" NOT NULL DEFAULT '', kind TEXT COLLATE "C" NOT NULL, severity TEXT COLLATE "C" NOT NULL,
  title TEXT COLLATE "C" NOT NULL, body TEXT COLLATE "C" NOT NULL DEFAULT '', path TEXT COLLATE "C" NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL, PRIMARY KEY(engagement, id));
CREATE INDEX broadcasts_created ON broadcasts(created_at);
CREATE TABLE broadcast_seq(engagement TEXT COLLATE "C" PRIMARY KEY, last BIGINT NOT NULL);
`

const (
	BroadcastTitleMax    = 120
	BroadcastBodyMax     = 1000
	BroadcastPathMax     = 300
	BroadcastListDefault = 50
	BroadcastListMax     = 200

	BroadcastDailyMax = 500
)

var ErrBroadcastQuota = errors.New("too many broadcasts: at most " + strconv.Itoa(BroadcastDailyMax) + " per 24 hours per engagement")

type Broadcast struct {
	ID        int64     `json:"id"`
	Operator  string    `json:"operator"`
	Device    string    `json:"device"`
	Agent     string    `json:"agent"`
	Kind      string    `json:"kind"`
	Severity  string    `json:"severity"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"created_at"`
}

type BroadcastList struct {
	Broadcasts []Broadcast `json:"broadcasts"`
	Latest     int64       `json:"latest"`
}

var (
	broadcastKinds      = map[string]bool{"finding": true, "data": true, "note": true}
	broadcastSeverities = map[string]bool{"info": true, "low": true, "medium": true, "high": true, "critical": true}
	broadcastAgents     = map[string]bool{"": true, "claude": true, "codex": true}
)

func badBroadcast(f string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRequest, fmt.Sprintf(f, a...))
}

func bidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C
}

func invisibleChar(r rune) bool {
	switch {
	case r == 0xFE0F, r == 0x200D:
		return false
	case r >= 0xE0000 && r <= 0xE0FFF,
		r == 0x180E, r == 0x2028, r == 0x2029:
		return true
	}
	return unicode.In(r, unicode.Cf, unicode.Co, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

func checkText(field, s string, newlines bool) error {
	if !utf8.ValidString(s) {
		return badBroadcast("%s is not valid UTF-8", field)
	}
	for _, r := range s {
		switch {
		case r == '\n' && newlines:
		case unicode.IsControl(r):
			return badBroadcast("%s contains a control character (%U)", field, r)
		case bidiControl(r):
			return badBroadcast("%s contains a text-direction control character (%U)", field, r)
		case invisibleChar(r):
			return badBroadcast("%s contains an invisible or zero-width character (%U)", field, r)
		}
	}
	return nil
}

func NormalizeBroadcast(b Broadcast) (Broadcast, error) {
	if !broadcastKinds[b.Kind] {
		return b, badBroadcast("kind must be finding, data or note")
	}
	if !broadcastSeverities[b.Severity] {
		return b, badBroadcast("severity must be info, low, medium, high or critical")
	}
	if !broadcastAgents[b.Agent] {
		return b, badBroadcast(`agent must be claude, codex or ""`)
	}
	b.Title = strings.ReplaceAll(b.Title, "\t", " ")
	b.Body = strings.ReplaceAll(b.Body, "\t", " ")

	if err := checkText("title", b.Title, false); err != nil {
		return b, err
	}
	b.Title = strings.TrimSpace(b.Title)
	if n := utf8.RuneCountInString(b.Title); n == 0 || n > BroadcastTitleMax {
		return b, badBroadcast("title must be 1-%d characters", BroadcastTitleMax)
	}
	if err := checkText("body", b.Body, true); err != nil {
		return b, err
	}
	if utf8.RuneCountInString(b.Body) > BroadcastBodyMax {
		return b, badBroadcast("body must be at most %d characters", BroadcastBodyMax)
	}
	if b.Path != "" {
		if len(b.Path) > BroadcastPathMax {
			return b, badBroadcast("path must be at most %d bytes", BroadcastPathMax)
		}
		if err := checkText("path", b.Path, false); err != nil {
			return b, err
		}

		if p, err := pathnorm.Clean(b.Path); err != nil || p != b.Path || pathnorm.Ignored(p) {
			return b, badBroadcast("path must be a clean vault-relative path")
		}
	}
	return b, nil
}

func (s *Store) AddBroadcast(ctx context.Context, eng string, b Broadcast) (Broadcast, error) {
	b, err := NormalizeBroadcast(b)
	if err != nil {
		return b, err
	}
	b.CreatedAt = time.Unix(s.ts(), 0).UTC()
	err = s.tx(ctx, func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return err
		}

		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM broadcasts WHERE engagement=? AND operator=? AND created_at>?`,
			eng, b.Operator, b.CreatedAt.Unix()-86400).Scan(&n); err != nil {
			return err
		}
		if n >= BroadcastDailyMax {
			return ErrBroadcastQuota
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO broadcast_seq(engagement, last) VALUES(?, 1)
			ON CONFLICT(engagement) DO UPDATE SET last=broadcast_seq.last+1 RETURNING last`, eng).Scan(&b.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO broadcasts(engagement, id, operator, device_id, agent, kind, severity, title, body, path, created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, eng, b.ID, b.Operator, b.Device, b.Agent, b.Kind, b.Severity, b.Title, b.Body, b.Path, b.CreatedAt.Unix())
		return err
	})
	return b, err
}

func (s *Store) ListBroadcasts(ctx context.Context, eng string, after int64, limit int) ([]Broadcast, int64, error) {
	if limit <= 0 {
		limit = BroadcastListDefault
	}
	limit = min(limit, BroadcastListMax)
	var latest int64
	err := s.db.QueryRowContext(ctx, `SELECT last FROM broadcast_seq WHERE engagement=?`, eng).Scan(&latest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, 0, err
	}
	const cols = `id, operator, device_id, agent, kind, severity, title, body, path, created_at`
	var out []Broadcast
	if after < 0 {
		out, err = queryAll(ctx, s.db, scanBroadcast, `SELECT `+cols+` FROM broadcasts WHERE engagement=? AND id<=?
			ORDER BY id DESC LIMIT ?`, eng, latest, limit)
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	} else {
		out, err = queryAll(ctx, s.db, scanBroadcast, `SELECT `+cols+` FROM broadcasts WHERE engagement=? AND id>? AND id<=?
			ORDER BY id LIMIT ?`, eng, after, latest, limit)
	}
	if err != nil {
		return nil, 0, err
	}
	if out == nil {
		out = []Broadcast{}
	}
	return out, latest, nil
}

func scanBroadcast(rows *sql.Rows) (Broadcast, error) {
	var b Broadcast
	var created int64
	err := rows.Scan(&b.ID, &b.Operator, &b.Device, &b.Agent, &b.Kind, &b.Severity, &b.Title, &b.Body, &b.Path, &created)
	b.CreatedAt = time.Unix(created, 0).UTC()
	return b, err
}

func (s *Store) PruneBroadcasts(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	for {
		res, err := s.db.ExecContext(ctx, `DELETE FROM broadcasts WHERE (engagement, id) IN
			(SELECT engagement, id FROM broadcasts WHERE created_at<? LIMIT 5000)`, before.Unix())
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
