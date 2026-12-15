// Package authserver starts the real auth module on a fresh test database.
package authserver

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"iacscanner/internal/auth/app"
	"iacscanner/internal/auth/httpapi"
	authdb "iacscanner/internal/auth/postgres"
	"iacscanner/internal/platform/postgres"
	"iacscanner/internal/platform/token"
	"iacscanner/test/integration/testdb"
)

// Credentials of the administrator created at start.
const (
	AdminLogin    = "admin"
	AdminPassword = "admin-password"
)

// Secret signs the tokens issued by the test auth module.
var Secret = []byte("integration-test-secret-0123456789abc")

// Server is a running auth module.
type Server struct {
	URL     string
	Service *app.Service
}

// Start migrates a fresh database, creates the administrator and serves the auth API.
// It requires testdb.Main in the package's TestMain.
func Start(t *testing.T) *Server {
	t.Helper()
	ctx := context.Background()
	pool := testdb.NewPool(t)
	if err := postgres.Migrate(ctx, pool, authdb.Schema, authdb.Migrations()); err != nil {
		t.Fatal(err)
	}
	issuer, err := token.NewIssuer(Secret, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	svc := app.NewService(authdb.NewStore(pool), issuer)
	if err := svc.EnsureAdministrator(ctx, AdminLogin, AdminPassword); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.NewRouter(svc))
	t.Cleanup(srv.Close)
	return &Server{URL: srv.URL, Service: svc}
}

// Verifier checks tokens issued by the test auth module.
func Verifier(t *testing.T) *token.Verifier {
	t.Helper()
	v, err := token.NewVerifier(Secret)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
