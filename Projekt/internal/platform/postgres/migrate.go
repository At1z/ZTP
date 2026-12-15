package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrate creates the schema and applies, in file name order, every *.sql file
// from migrations that is not yet recorded in <schema>.schema_migrations.
// Each file runs in its own transaction with search_path set to the schema.
func Migrate(ctx context.Context, pool *pgxpool.Pool, schema string, migrations fs.FS) error {
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := pool.Exec(ctx, fmt.Sprintf(`
		CREATE SCHEMA IF NOT EXISTS %[1]s;
		CREATE TABLE IF NOT EXISTS %[1]s.schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`, ident)); err != nil {
		return fmt.Errorf("prepare schema %s: %w", schema, err)
	}

	files, err := fs.Glob(migrations, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)

	for _, name := range files {
		if err := applyMigration(ctx, pool, ident, migrations, name); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, ident string, migrations fs.FS, name string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Recording the version first also makes a concurrent runner wait and then skip it.
		tag, err := tx.Exec(ctx,
			fmt.Sprintf(`INSERT INTO %s.schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING`, ident), name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}

		sql, err := fs.ReadFile(migrations, name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+ident); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, string(sql))
		return err
	})
}
