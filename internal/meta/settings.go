package meta

import "context"

func (s *Store) SetSetting(ctx context.Context, k string, v []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(k, v) VALUES(?, ?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}
