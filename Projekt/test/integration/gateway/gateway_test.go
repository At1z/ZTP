// End-to-end: client -> gateway -> auth module -> PostgreSQL.
package gateway_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"iacscanner/internal/gateway"
	"iacscanner/internal/platform/identity"
	"iacscanner/test/integration/authserver"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

func TestAdministratorManagesRolesWithTokenFromLogin(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	token := gw.login(t, authserver.AdminLogin, authserver.AdminPassword)

	resp := gw.call(t, http.MethodPost, "/auth/roles", `{"name":"auditor"}`, bearer(token))

	resp.expect(t, http.StatusCreated)
}

func TestRegisteredUserCannotManageRoles(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	gw.call(t, http.MethodPost, "/auth/register", `{"login":"alice","password":"alice-password"}`, nil).
		expect(t, http.StatusCreated)
	token := gw.login(t, "alice", "alice-password")

	gw.call(t, http.MethodPost, "/auth/roles", `{"name":"auditor"}`, bearer(token)).
		expect(t, http.StatusForbidden)
}

func TestForgedIdentityDoesNotGrantAccess(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	forged := http.Header{
		identity.HeaderUserID:      {"1"},
		identity.HeaderPermissions: {"iam:manage"},
	}

	gw.call(t, http.MethodPost, "/auth/roles", `{"name":"auditor"}`, forged).
		expect(t, http.StatusUnauthorized)
}

func TestTamperedTokenIsRejected(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	token := gw.login(t, authserver.AdminLogin, authserver.AdminPassword)

	gw.call(t, http.MethodGet, "/auth/roles", "", bearer(token[:len(token)-2]+"xx")).
		expect(t, http.StatusUnauthorized)
}

// --- helpers ---

type testGateway struct{ url string }

// newGateway starts the real auth module and the gateway in front of it.
func newGateway(t *testing.T) *testGateway {
	t.Helper()
	auth := authserver.Start(t)
	router, err := gateway.NewRouter(gateway.Routes{AuthURL: auth.URL}, authserver.Verifier(t))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return &testGateway{url: srv.URL}
}

type response struct {
	status int
	body   []byte
}

func (r response) expect(t *testing.T, status int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d; body: %s", r.status, status, r.body)
	}
}

func (g *testGateway) call(t *testing.T, method, path, body string, header http.Header) response {
	t.Helper()
	req, err := http.NewRequest(method, g.url+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: resp.StatusCode, body: b}
}

func (g *testGateway) login(t *testing.T, login, password string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"login": login, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	resp := g.call(t, http.MethodPost, "/auth/login", string(body), nil)
	resp.expect(t, http.StatusOK)
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(resp.body, &token); err != nil {
		t.Fatal(err)
	}
	return token.AccessToken
}

func bearer(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}}
}
