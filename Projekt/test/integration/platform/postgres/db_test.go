package postgres_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"

	"iacscanner/internal/platform/postgres"
	"iacscanner/test/integration/testdb"
)

func newCounterDB(t *testing.T) postgres.DB {
	t.Helper()
	pool := testdb.NewPool(t)
	if _, err := pool.Exec(context.Background(), `CREATE TABLE counter (n INT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return postgres.NewDB(pool)
}

func rows(t *testing.T, db postgres.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM counter`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func insert(ctx context.Context, db postgres.DB) error {
	_, err := db.Exec(ctx, `INSERT INTO counter (n) VALUES (1)`)
	return err
}

func TestInTxCommitsWhenFnSucceeds(t *testing.T) {
	db := newCounterDB(t)

	err := db.InTx(context.Background(), func(tx postgres.DB) error { return insert(context.Background(), tx) })

	if err != nil || rows(t, db) != 1 {
		t.Errorf("InTx() = %v, rows = %d; want nil and 1", err, rows(t, db))
	}
}

func TestInTxRollsBackWhenFnFails(t *testing.T) {
	db := newCounterDB(t)
	failure := errors.New("rule violated")

	err := db.InTx(context.Background(), func(tx postgres.DB) error {
		if err := insert(context.Background(), tx); err != nil {
			return err
		}
		return failure
	})

	if !errors.Is(err, failure) || rows(t, db) != 0 {
		t.Errorf("InTx() = %v, rows = %d; want the failure and 0", err, rows(t, db))
	}
}

func TestNestedInTxReusesTransaction(t *testing.T) {
	db := newCounterDB(t)
	failure := errors.New("outer fails")

	err := db.InTx(context.Background(), func(tx postgres.DB) error {
		if err := tx.InTx(context.Background(), func(inner postgres.DB) error {
			return insert(context.Background(), inner)
		}); err != nil {
			return err
		}
		return failure
	})

	// The inner insert was part of the outer transaction, so it is rolled back too.
	if !errors.Is(err, failure) || rows(t, db) != 0 {
		t.Errorf("InTx() = %v, rows = %d; want the failure and 0", err, rows(t, db))
	}
}

func TestEmbeddedMigrationsReadsMigrationsDirectory(t *testing.T) {
	files := fstest.MapFS{
		"migrations/001_a.sql": {Data: []byte("SELECT 1")},
		"other.txt":            {Data: []byte("x")},
	}

	got := postgres.EmbeddedMigrations(files)

	if _, err := got.Open("001_a.sql"); err != nil {
		t.Errorf("Open(001_a.sql) = %v, want the migration", err)
	}
	if _, err := got.Open("other.txt"); err == nil {
		t.Error("files outside migrations/ are visible")
	}
}
