package meta

import (
	"context"
	"fmt"
)

const dropLegacyAuthSchema = `
ALTER TABLE devices DROP COLUMN IF EXISTS api_key_id;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS invites;
DELETE FROM settings WHERE k = 'update.token';
`

const revokeLegacyKeyDevices = `
UPDATE devices d SET revoked_at = COALESCE(k.revoked_at, k.expires_at)
FROM api_keys k
WHERE k.id = d.api_key_id AND d.revoked_at IS NULL
  AND (k.revoked_at IS NOT NULL OR (k.expires_at IS NOT NULL AND k.expires_at < ?))
`

const clientVersionsSchema = `
ALTER TABLE devices ADD COLUMN client_version TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN client_platform TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN plugin_version TEXT COLLATE "C" NOT NULL DEFAULT '';
`

type migration struct {
	name  string
	apply func(ctx context.Context, tx *Tx, now int64) error
}

var migrations = []migration{
	{"baseline", execAll(baselineSchema)},
	{"team broadcasts", execAll(broadcastsSchema)},
	{"client versions", execAll(clientVersionsSchema)},
	{"remove API keys and invites", dropLegacyAuth},
}

var SchemaVersion = len(migrations)

func migrate(ctx context.Context, db *DB, now int64) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version(v BIGINT NOT NULL)`); err != nil {
		return fmt.Errorf("create schema_version: %w", err)
	}
	return db.writeTx(ctx, func(tx *Tx) error {
		var v int
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(v), -1) FROM schema_version`).Scan(&v)
		if err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
		if v < 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version(v) VALUES(0)`); err != nil {
				return err
			}
			v = 0
		}
		if v > len(migrations) {
			return fmt.Errorf("database schema version %d is newer than this server supports (%d): upgrade ss-server", v, len(migrations))
		}
		for i := v; i < len(migrations); i++ {
			m := migrations[i]
			if err := m.apply(ctx, tx, now); err != nil {
				return fmt.Errorf("migrate to schema version %d (%s): %w", i+1, m.name, err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET v=?`, i+1); err != nil {
				return err
			}
		}
		return nil
	})
}

func dropLegacyAuth(ctx context.Context, tx *Tx, now int64) error {
	var keyed bool
	err := tx.QueryRowContext(ctx, `SELECT to_regclass('api_keys') IS NOT NULL AND EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'devices' AND column_name = 'api_key_id')`).Scan(&keyed)
	if err != nil {
		return err
	}
	if keyed {
		if _, err := tx.ExecContext(ctx, revokeLegacyKeyDevices, now); err != nil {
			return fmt.Errorf("revoke devices of revoked or expired API keys: %w", err)
		}
	}
	return execAll(dropLegacyAuthSchema)(ctx, tx, now)
}

func execAll(stmts ...string) func(context.Context, *Tx, int64) error {
	return func(ctx context.Context, tx *Tx, _ int64) error {
		for _, q := range stmts {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	}
}
