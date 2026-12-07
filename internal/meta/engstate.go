package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	StateActive    = "active"
	StateArchiving = "archiving"
	StateArchived  = "archived"
	StateRestoring = "restoring"
)

type EngagementState struct {
	ID              string    `json:"id"`
	State           string    `json:"state"`
	CreatedBy       string    `json:"created_by,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	ArchivedAt      time.Time `json:"archived_at,omitzero"`
	ArchiveKey      string    `json:"-"`
	ArchiveBytes    int64     `json:"archive_bytes,omitempty"`
	LiveBytesAtArch int64     `json:"live_bytes_at_archive,omitempty"`
	FilesAtArchive  int64     `json:"files_at_archive,omitempty"`
}

func (s *Store) EngagementState(ctx context.Context, id string) (EngagementState, error) {
	var e EngagementState
	var by, key sql.NullString
	var created int64
	var archived, ab, lb, fa sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT id, state, created_by, created_at, archived_at, archive_key, archive_bytes,
		live_bytes_at_archive, files_at_archive FROM engagements WHERE id=?`, id).
		Scan(&e.ID, &e.State, &by, &created, &archived, &key, &ab, &lb, &fa)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	e.CreatedBy, e.ArchiveKey = by.String, key.String
	e.CreatedAt = time.Unix(created, 0).UTC()
	if archived.Valid {
		e.ArchivedAt = time.Unix(archived.Int64, 0).UTC()
	}
	e.ArchiveBytes, e.LiveBytesAtArch, e.FilesAtArchive = ab.Int64, lb.Int64, fa.Int64
	return e, nil
}

var ErrFrozen = errors.New("engagement is archived")

func requireActive(ctx context.Context, tx *Tx, eng string) error {
	var st sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT state FROM engagements WHERE id=?`, eng).Scan(&st)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Valid && st.String != StateActive && st.String != "" {
		return ErrFrozen
	}
	return nil
}

func (s *Store) SetEngagementState(ctx context.Context, eng, from, to string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE engagements SET state=? WHERE id=? AND state=?`, to, eng, from)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		cur, err := s.EngagementState(ctx, eng)
		if err != nil {
			return err
		}
		return fmt.Errorf("%w: engagement %s is %s, not %s", ErrInvalidRequest, eng, cur.State, from)
	}
	return nil
}

func (s *Store) MarkArchived(ctx context.Context, eng, key string, archiveBytes, liveStored, files int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE engagements SET state=?, archived_at=?, archive_key=?, archive_bytes=?,
		live_bytes_at_archive=?, files_at_archive=? WHERE id=? AND state=?`,
		StateArchived, s.ts(), key, archiveBytes, liveStored, files, eng, StateArchiving)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: engagement %s is not being archived", ErrInvalidRequest, eng)
	}
	return nil
}

func (s *Store) MarkRestored(ctx context.Context, eng string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE engagements SET state=?, archived_at=NULL, archive_key=NULL, archive_bytes=NULL,
		live_bytes_at_archive=NULL, files_at_archive=NULL WHERE id=? AND state=?`, StateActive, eng, StateRestoring)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: engagement %s is not being restored", ErrInvalidRequest, eng)
	}
	return nil
}

func (s *Store) EngagementsInState(ctx context.Context, state string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM engagements WHERE state=? ORDER BY id`, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
