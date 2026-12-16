// Package testdb gives integration tests a real PostgreSQL started with testcontainers.
// One container serves a whole test package; every test gets its own empty database.
package testdb

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"iacscanner/internal/platform/postgres"
)

// postgresImage is the official image from the AWS ECR Public mirror of Docker Hub,
// so CI runners do not hit Docker Hub rate limits.
const postgresImage = "public.ecr.aws/docker/library/postgres:17-alpine"

var (
	container *tcpostgres.PostgresContainer
	databases atomic.Int64
)

// Main starts PostgreSQL, runs the package tests and removes the container.
// Call it from TestMain: os.Exit(testdb.Main(m)).
func Main(m *testing.M) int {
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, postgresImage,
		tcpostgres.WithDatabase("test"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start postgres container:", err)
		return 1
	}
	defer func() { _ = c.Terminate(ctx) }()

	container = c
	return m.Run()
}

// NewDatabaseURL creates an empty database for one test and returns its URL.
func NewDatabaseURL(t *testing.T) string {
	t.Helper()
	ctx := context.Background()

	base, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	name := fmt.Sprintf("test_%d", databases.Add(1))
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

// NewPool creates an empty database for one test and connects to it.
func NewPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := postgres.Connect(context.Background(), NewDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
