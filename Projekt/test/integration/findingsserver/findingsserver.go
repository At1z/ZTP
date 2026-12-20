// Package findingsserver starts the real findings module on a fresh test database.
package findingsserver

import (
	"context"
	"net/http/httptest"
	"testing"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/httpapi"
	"iacscanner/internal/findings/mcpapi"
	findingsdb "iacscanner/internal/findings/postgres"
	"iacscanner/internal/platform/postgres"
	"iacscanner/test/integration/testclock"
	"iacscanner/test/integration/testdb"
)

// Clock is a time source the test moves forward by hand.
type Clock = testclock.Clock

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
	clock := testclock.New()
	svc := app.NewService(findingsdb.NewStore(pool), clock.Now)
	srv := httptest.NewServer(httpapi.NewRouter(svc, mcpapi.NewHandler(svc)))
	t.Cleanup(srv.Close)
	return &Server{URL: srv.URL, Clock: clock}
}
