package postgres

import (
	"context"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier runs SQL on a pool or inside a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

// DB is a connection pool or one of its transactions. A store queries through its DB,
// so the same store code runs both outside and inside a transaction.
type DB struct {
	Querier
	pool *pgxpool.Pool // nil inside a transaction
}

// NewDB wraps a pool.
func NewDB(pool *pgxpool.Pool) DB {
	return DB{Querier: pool, pool: pool}
}

// InTx runs fn in a transaction: committed when fn returns nil, rolled back otherwise.
// Called inside a transaction, it reuses it.
func (db DB) InTx(ctx context.Context, fn func(tx DB) error) error {
	if db.pool == nil {
		return fn(db)
	}
	return pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		return fn(DB{Querier: tx})
	})
}

// EmbeddedMigrations returns the migrations directory of a module's embedded files,
// declared as //go:embed migrations/*.sql.
func EmbeddedMigrations(files fs.FS) fs.FS {
	sub, err := fs.Sub(files, "migrations")
	if err != nil {
		panic(err) // the directory is embedded at compile time
	}
	return sub
}
