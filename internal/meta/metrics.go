package meta

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type EngMetrics struct {
	Files       int64            `json:"files"`
	LiveBytes   int64            `json:"live_bytes"`
	Changes     int64            `json:"changes"`
	LastWrite   time.Time        `json:"last_write,omitzero"`
	PerOperator map[string]int64 `json:"per_operator_bytes"`

	DistinctSizes []int64 `json:"-"`
}

func (s *Store) EngagementMetrics(ctx context.Context, eng string) (EngMetrics, error) {
	m := EngMetrics{PerOperator: map[string]int64{}}
	var last sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(size),0)::bigint, MAX(updated_at) FROM files WHERE eng=? AND deleted=0`, eng).
		Scan(&m.Files, &m.LiveBytes, &last)
	if err != nil {
		return m, err
	}
	var lastAny sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(ts) FROM changes WHERE eng=?`, eng).Scan(&m.Changes, &lastAny); err != nil {
		return m, err
	}
	if lastAny.Valid && lastAny.Int64 > last.Int64 {
		last = lastAny
	}
	if last.Valid {
		m.LastWrite = time.Unix(last.Int64, 0).UTC()
	}
	type ownerBytes struct {
		owner string
		n     int64
	}
	per, err := queryAll(ctx, s.db, func(rows *sql.Rows) (ownerBytes, error) {
		var o ownerBytes
		err := rows.Scan(&o.owner, &o.n)
		return o, err
	}, `SELECT owner, SUM(size)::bigint FROM files WHERE eng=? AND deleted=0 GROUP BY owner`, eng)
	if err != nil {
		return m, err
	}
	for _, o := range per {
		m.PerOperator[o.owner] = o.n
	}
	m.DistinctSizes, err = queryAll(ctx, s.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		err := rows.Scan(&n)
		return n, err
	}, `SELECT MAX(size) FROM files WHERE eng=? AND deleted=0 GROUP BY etag`, eng)
	return m, err
}

type StorageScan struct {
	BlobObjects    int64     `json:"blob_objects"`
	BlobBytes      int64     `json:"blob_bytes"`
	ArchiveObjects int64     `json:"archive_objects"`
	ArchiveBytes   int64     `json:"archive_bytes"`
	ScannedAt      time.Time `json:"scanned_at"`
}

func (s *Store) SaveStorageScan(ctx context.Context, eng string, sc StorageScan) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO engagement_storage(eng, blob_objects, blob_bytes, archive_objects, archive_bytes, scanned_at)
		VALUES(?,?,?,?,?,?) ON CONFLICT(eng) DO UPDATE SET blob_objects=excluded.blob_objects, blob_bytes=excluded.blob_bytes,
		archive_objects=excluded.archive_objects, archive_bytes=excluded.archive_bytes, scanned_at=excluded.scanned_at`,
		eng, sc.BlobObjects, sc.BlobBytes, sc.ArchiveObjects, sc.ArchiveBytes, sc.ScannedAt.Unix())
	return err
}

func (s *Store) GetStorageScan(ctx context.Context, eng string) (StorageScan, bool, error) {
	var sc StorageScan
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT blob_objects, blob_bytes, archive_objects, archive_bytes, scanned_at FROM engagement_storage WHERE eng=?`, eng).
		Scan(&sc.BlobObjects, &sc.BlobBytes, &sc.ArchiveObjects, &sc.ArchiveBytes, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return sc, false, nil
	}
	sc.ScannedAt = time.Unix(at, 0).UTC()
	return sc, err == nil, err
}
