// Package scanningserver starts the real scanning module on a fresh test database.
// The outbox relay does not run in the background: a test delivers events when it wants to.
package scanningserver

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"iacscanner/internal/platform/postgres"
	"iacscanner/internal/scanning/app"
	"iacscanner/internal/scanning/domain"
	"iacscanner/internal/scanning/findingsclient"
	"iacscanner/internal/scanning/httpapi"
	scanningdb "iacscanner/internal/scanning/postgres"
	"iacscanner/internal/scanning/terraform"
	"iacscanner/test/integration/testclock"
	"iacscanner/test/integration/testdb"
)

// Server is a running scanning module.
type Server struct {
	URL   string
	Clock *testclock.Clock
	Pool  *pgxpool.Pool // the module's database, to check what it saved
	relay *app.Relay
	store *scanningdb.Store
}

// Start migrates a fresh database and serves the scanning API; events go to findingsURL.
// It requires testdb.Main in the package's TestMain.
func Start(t *testing.T, findingsURL string) *Server {
	t.Helper()
	pool := testdb.NewPool(t)
	if err := postgres.Migrate(context.Background(), pool, scanningdb.Schema, scanningdb.Migrations()); err != nil {
		t.Fatal(err)
	}
	clock := testclock.New()
	store := scanningdb.NewStore(pool)
	svc := app.NewService(store, []app.Parser{terraform.Parser{}}, domain.DefaultRules(), clock.Now, uuid.NewString)
	srv := httptest.NewServer(httpapi.NewRouter(svc))
	t.Cleanup(srv.Close)
	return &Server{
		URL:   srv.URL,
		Clock: clock,
		Pool:  pool,
		relay: app.NewRelay(store, findingsclient.NewPublisher(findingsURL), clock.Now),
		store: store,
	}
}

// DeliverPending runs the outbox relay once and returns how many events it tried to deliver.
func (s *Server) DeliverPending(t *testing.T) int {
	t.Helper()
	n, err := s.relay.DeliverPending(context.Background())
	if err != nil {
		t.Fatalf("deliver pending events: %v", err)
	}
	return n
}

// NewRelay creates another relay on the same outbox, e.g. to run two at once.
func (s *Server) NewRelay(publisher app.Publisher) *app.Relay {
	return app.NewRelay(s.store, publisher, s.Clock.Now)
}
