package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

type FileMeta struct {
	Path    string    `json:"path"`
	Owner   string    `json:"owner"`
	ETag    string    `json:"etag"`
	Size    int64     `json:"size"`
	Seq     int64     `json:"seq"`
	Deleted bool      `json:"deleted,omitempty"`
	Updated time.Time `json:"updated"`
}

func scanFile(row interface{ Scan(...any) error }) (FileMeta, error) {
	var f FileMeta
	var del int
	var upd int64
	err := row.Scan(&f.Path, &f.Owner, &f.ETag, &f.Size, &f.Seq, &del, &upd)
	f.Deleted, f.Updated = del == 1, time.Unix(upd, 0).UTC()
	return f, err
}

const fileCols = `path, owner, etag, size, seq, deleted, updated_at`

func (s *Store) GetFile(ctx context.Context, eng, path string) (FileMeta, error) {
	return getFile(ctx, s.db, eng, path)
}

type querier interface {
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

func getFile(ctx context.Context, q querier, eng, path string) (FileMeta, error) {
	f, err := scanFile(q.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE eng=? AND path=?`, eng, path))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

type Precondition struct {
	IfMatch     string
	IfNoneMatch bool
}

func (p Precondition) check(cur *FileMeta) error {
	exists := cur != nil && !cur.Deleted
	if p.IfNoneMatch && exists {
		return ErrPrecondition
	}
	if p.IfMatch != "" && (!exists || cur.ETag != p.IfMatch) {
		return ErrPrecondition
	}
	return nil
}

type AuthorizeFunc func(cur *FileMeta) error

type WriteResult struct {
	Seq     int64
	Created bool
	Owner   string

	PrevETag string
}

func (s *Store) Put(ctx context.Context, eng, path, actor, etag string, size int64, pre Precondition, auth AuthorizeFunc) (WriteResult, error) {
	var res WriteResult
	err := s.tx(ctx, func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return err
		}
		cur, err := getFile(ctx, tx, eng, path)
		var curp *FileMeta
		switch {
		case err == nil:
			curp = &cur
		case !errors.Is(err, ErrNotFound):
			return err
		}
		if err := auth(curp); err != nil {
			return err
		}
		if err := pre.check(curp); err != nil {
			return err
		}
		exists := curp != nil && !curp.Deleted
		owner := actor
		if exists {
			owner = curp.Owner
		} else if err := checkCaseCollision(ctx, tx, eng, path); err != nil {
			return err
		}
		seq, err := appendChange(ctx, tx, eng, path, "put", owner, etag, size, actor, s.ts())
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO files(eng, path, fold, owner, etag, size, seq, deleted, updated_at) VALUES(?,?,?,?,?,?,?,0,?)
			 ON CONFLICT(eng, path) DO UPDATE SET owner=excluded.owner, etag=excluded.etag, size=excluded.size,
			   seq=excluded.seq, deleted=0, updated_at=excluded.updated_at`,
			eng, path, pathnorm.Fold(path), owner, etag, size, seq, s.ts())
		res = WriteResult{Seq: seq, Created: !exists, Owner: owner}
		if exists {
			res.PrevETag = curp.ETag
		}
		return err
	})
	return res, err
}

func checkCaseCollision(ctx context.Context, tx *Tx, eng, path string) error {
	var other string
	err := tx.QueryRowContext(ctx, `SELECT path FROM files WHERE eng=? AND fold=? AND path<>? AND deleted=0 LIMIT 1`,
		eng, pathnorm.Fold(path), path).Scan(&other)
	if err == nil {
		return fmt.Errorf("%w: %s", ErrCaseCollision, other)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	fp := pathnorm.Fold(path) + "/"
	err = tx.QueryRowContext(ctx, `SELECT path FROM files WHERE eng=? AND deleted=0 AND fold>=? AND fold<? LIMIT 1`,
		eng, fp, fp[:len(fp)-1]+"0").Scan(&other)
	if err == nil {
		return fmt.Errorf("%w: %q is a folder (contains %q)", ErrCaseCollision, path, other)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	segs := strings.Split(path, "/")
	if len(segs) < 2 {
		return nil
	}
	var folds, lo, hi, plo, phi []string
	for i := 1; i < len(segs); i++ {
		dir := strings.Join(segs[:i], "/")
		fdir := pathnorm.Fold(dir)
		folds = append(folds, fdir)
		lo, hi = append(lo, fdir+"/"), append(hi, fdir+"0")
		plo, phi = append(plo, dir+"/"), append(phi, dir+"0")
	}
	err = tx.QueryRowContext(ctx, `SELECT path FROM files WHERE eng=? AND deleted=0 AND fold = ANY(?) ORDER BY length(fold) LIMIT 1`,
		eng, folds).Scan(&other)
	if err == nil {
		return fmt.Errorf("%w: %q is a file", ErrCaseCollision, other)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var dir string
	err = tx.QueryRowContext(ctx,
		`SELECT d.plo, f.path FROM unnest(?::text[], ?::text[], ?::text[], ?::text[]) WITH ORDINALITY AS d(lo, hi, plo, phi, n)
		 CROSS JOIN LATERAL (SELECT path FROM files WHERE eng=? AND deleted=0 AND fold>=d.lo AND fold<d.hi
		   AND NOT (path>=d.plo AND path<d.phi) LIMIT 1) f
		 ORDER BY d.n LIMIT 1`,
		lo, hi, plo, phi, eng).Scan(&dir, &other)
	if err == nil {
		return fmt.Errorf("%w: folder %q already exists as %q", ErrCaseCollision, strings.TrimSuffix(dir, "/"), other)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, eng, path, actor string, pre Precondition, auth AuthorizeFunc) (WriteResult, error) {
	var res WriteResult
	err := s.tx(ctx, func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return err
		}
		cur, err := getFile(ctx, tx, eng, path)
		if errors.Is(err, ErrNotFound) || (err == nil && cur.Deleted) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := auth(&cur); err != nil {
			return err
		}
		if err := pre.check(&cur); err != nil {
			return err
		}
		seq, err := appendChange(ctx, tx, eng, path, "delete", cur.Owner, "", 0, actor, s.ts())
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE files SET deleted=1, seq=?, updated_at=? WHERE eng=? AND path=?`, seq, s.ts(), eng, path)
		res = WriteResult{Seq: seq, Owner: cur.Owner, PrevETag: cur.ETag}
		return err
	})
	return res, err
}

func appendChange(ctx context.Context, tx *Tx, eng, path, op, owner, etag string, size int64, actor string, ts int64) (int64, error) {
	var seq int64
	err := tx.QueryRowContext(ctx, `INSERT INTO changes(eng, path, op, owner, etag, size, actor, ts) VALUES(?,?,?,?,?,?,?,?) RETURNING seq`,
		eng, path, op, owner, etag, size, actor, ts).Scan(&seq)
	if err != nil {
		return 0, err
	}
	if op == "put" && etag != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO versions(eng, path, etag) VALUES(?,?,?) ON CONFLICT DO NOTHING`, eng, path, etag); err != nil {
			return 0, err
		}
	}
	return seq, nil
}

const MaxHistoryPaths = 1000

func (s *Store) Versions(ctx context.Context, eng string, paths []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(paths) == 0 {
		return out, nil
	}
	if len(paths) > MaxHistoryPaths {
		return nil, fmt.Errorf("%w: at most %d paths per request", ErrInvalidRequest, MaxHistoryPaths)
	}
	q := `SELECT path, etag FROM versions WHERE eng=? AND path IN (?` + strings.Repeat(",?", len(paths)-1) + `)`
	args := []any{eng}
	for _, p := range paths {
		args = append(args, p)
	}
	err := s.db.readTx(ctx, func(tx *Tx) error {
		rows, err := tx.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p, e string
			if err := rows.Scan(&p, &e); err != nil {
				return err
			}
			out[p] = append(out[p], e)
		}
		return rows.Err()
	})
	return out, err
}

type Change struct {
	Seq   int64     `json:"seq"`
	Path  string    `json:"path"`
	Op    string    `json:"op"`
	Owner string    `json:"owner"`
	ETag  string    `json:"etag,omitempty"`
	Size  int64     `json:"size"`
	Actor string    `json:"actor"`
	TS    time.Time `json:"ts"`
}

func (s *Store) Changes(ctx context.Context, eng string, since int64, limit int) (out []Change, next int64, more bool, err error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	err = s.db.readTx(ctx, func(tx *Tx) error {
		var minSeq int64
		if err := tx.QueryRowContext(ctx, `SELECT min_seq FROM engagements WHERE id=?`, eng).Scan(&minSeq); err != nil {
			return err
		}
		head, err := engHead(ctx, tx, eng, minSeq)
		if err != nil {
			return err
		}
		if since < minSeq || since > head {
			return ErrCursorExpired
		}
		rows, err := tx.QueryContext(ctx,
			`SELECT seq, path, op, owner, etag, size, actor, ts FROM changes WHERE eng=? AND seq>? AND seq<=? ORDER BY seq LIMIT ?`,
			eng, since, head, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Change
			var ts int64
			if err := rows.Scan(&c.Seq, &c.Path, &c.Op, &c.Owner, &c.ETag, &c.Size, &c.Actor, &ts); err != nil {
				return err
			}
			c.TS = time.Unix(ts, 0).UTC()
			out = append(out, c)
		}
		if len(out) > limit {
			out, more = out[:limit], true
			next = out[limit-1].Seq
		} else {
			next = head
		}
		return rows.Err()
	})
	return out, next, more, err
}

func (s *Store) Head(ctx context.Context) (int64, error) {
	var h sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(seq) FROM changes`).Scan(&h)
	return h.Int64, err
}

func engHead(ctx context.Context, tx *Tx, eng string, minSeq int64) (int64, error) {
	var h sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(seq) FROM changes WHERE eng=?`, eng).Scan(&h); err != nil {
		return 0, err
	}
	return max(h.Int64, minSeq), nil
}

func (s *Store) Snapshot(ctx context.Context, eng string) ([]FileMeta, int64, error) {
	var out []FileMeta
	var head int64
	err := s.db.readTx(ctx, func(tx *Tx) error {
		var minSeq int64
		if err := tx.QueryRowContext(ctx, `SELECT min_seq FROM engagements WHERE id=?`, eng).Scan(&minSeq); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var err error
		if head, err = engHead(ctx, tx, eng, minSeq); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+fileCols+` FROM files WHERE eng=? AND deleted=0 ORDER BY path`, eng)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			f, err := scanFile(rows)
			if err != nil {
				return err
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	return out, head, err
}

func (s *Store) Compact(ctx context.Context, eng string, upTo int64) error {
	return s.tx(ctx, func(tx *Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM changes WHERE eng=? AND seq<=?`, eng, upTo); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE engagements SET min_seq=GREATEST(min_seq, ?::bigint) WHERE id=?`, upTo, eng)
		return err
	})
}

func (s *Store) PruneHistory(ctx context.Context, before time.Time) error {
	type floor struct {
		eng string
		seq int64
	}
	floors, err := queryAll(ctx, s.db, func(rows *sql.Rows) (floor, error) {
		var f floor
		err := rows.Scan(&f.eng, &f.seq)
		return f, err
	}, `SELECT eng, MAX(seq) FROM changes WHERE ts<? GROUP BY eng`, before.Unix())
	if err != nil {
		return err
	}
	for _, f := range floors {
		if err := s.Compact(ctx, f.eng, f.seq); err != nil {
			return err
		}
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM versions v
		WHERE NOT EXISTS (SELECT 1 FROM changes c WHERE c.eng=v.eng AND c.path=v.path AND c.etag=v.etag)
		  AND NOT EXISTS (SELECT 1 FROM files f WHERE f.eng=v.eng AND f.path=v.path AND f.etag=v.etag)`)
	return err
}

func (s *Store) UserBytes(ctx context.Context, owner string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM files WHERE owner=? AND deleted=0`, owner).Scan(&n)
	return n, err
}
