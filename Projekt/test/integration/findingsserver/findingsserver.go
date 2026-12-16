// Package findingsserver starts the real findings module on a fresh test database.
package findingsserver

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/httpapi"
	findingsdb "iacscanner/internal/findings/postgres"
	"iacscanner/internal/platform/postgres"
	"iacscanner/test/integration/testdb"
)

// Clock is a time source the test moves forward by hand.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// Now returns the current test time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the test time forward by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Server is a running findings module.
type Server struct {
	URL   string
	Clock *Clock
}

// Start migrates a fresh database and serves the findings API.
// It requires testdb.Main in the package's TestMain.
func Start(t *testing.T) *Server {
	t.Helper()
	pool := testdb.NewPool(t)
	if err := postgres.Migrate(context.Background(), pool, findingsdb.Schema, findingsdb.Migrations()); err != nil {
		t.Fatal(err)
	}
	clock := &Clock{now: time.Now().UTC().Truncate(time.Second)}
	srv := httptest.NewServer(httpapi.NewRouter(app.NewService(findingsdb.NewStore(pool), clock.Now)))
	t.Cleanup(srv.Close)
	return &Server{URL: srv.URL, Clock: clock}
}
