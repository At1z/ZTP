package postgres_test

import (
	"context"
	"os"
	"testing"
	"testing/fstest"

	"iacscanner/internal/platform/postgres"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

func TestConnectToRealDatabase(t *testing.T) {
	ctx := context.Background()

	pool, err := postgres.Connect(ctx, testdb.NewDatabaseURL(t))
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	defer pool.Close()

	var one int
	if err := pool.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("SELECT 1 = %d, %v; want 1, nil", one, err)
	}
}

func TestConnectFailsWhenDatabaseIsUnreachable(t *testing.T) {
	_, err := postgres.Connect(context.Background(),
		"postgres://test:test@127.0.0.1:1/test?sslmode=disable&connect_timeout=1")
	if err == nil {
		t.Fatal("Connect() error = nil, want error")
	}
}

func TestMigrateAppliesEachFileOnceInOrder(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewPool(t)
	migrations := fstest.MapFS{
		"002_insert.sql": {Data: []byte(`INSERT INTO items (name) VALUES ('first');`)},
		"001_create.sql": {Data: []byte(`CREATE TABLE items (name TEXT NOT NULL);`)},
		"README.md":      {Data: []byte(`not a migration`)},
	}

	for range 2 {
		if err := postgres.Migrate(ctx, pool, "module", migrations); err != nil {
			t.Fatalf("Migrate() error = %v", err)
		}
	}

	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM module.items`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("rows in module.items = %d, want 1 (each migration applied once)", rows)
	}
}

func TestMigrateRollsBackFailedFile(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewPool(t)
	broken := fstest.MapFS{
		"001_broken.sql": {Data: []byte(`CREATE TABLE half_done (id INT); SELECT * FROM missing_table;`)},
	}

	if err := postgres.Migrate(ctx, pool, "module", broken); err == nil {
		t.Fatal("Migrate() error = nil, want error")
	}

	var tables, versions int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'module' AND table_name = 'half_done'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM module.schema_migrations`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || versions != 0 {
		t.Errorf("after failed migration: tables = %d, recorded versions = %d; want 0, 0", tables, versions)
	}
}
