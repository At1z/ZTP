// End-to-end: client -> gateway -> auth, scanning and findings modules -> PostgreSQL.
package gateway_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"iacscanner/internal/gateway"
	"iacscanner/internal/platform/identity"
	"iacscanner/test/integration/apitest"
	"iacscanner/test/integration/authserver"
	"iacscanner/test/integration/findingsserver"
	"iacscanner/test/integration/scanningserver"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

func TestAdministratorManagesRolesWithTokenFromLogin(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	token := gw.login(t, authserver.AdminLogin, authserver.AdminPassword)

	resp := gw.call(t, http.MethodPost, "/auth/roles", `{"name":"auditor"}`, bearer(token))

	resp.Expect(t, http.StatusCreated)
}

func TestRegisteredUserCannotManageRoles(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	gw.call(t, http.MethodPost, "/auth/register", `{"login":"alice","password":"alice-password"}`, nil).
		Expect(t, http.StatusCreated)
	token := gw.login(t, "alice", "alice-password")

	gw.call(t, http.MethodPost, "/auth/roles", `{"name":"auditor"}`, bearer(token)).
		Expect(t, http.StatusForbidden)
}

func TestForgedIdentityDoesNotGrantAccess(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	forged := http.Header{
		identity.HeaderUserID:      {"1"},
		identity.HeaderPermissions: {"iam:manage"},
	}

	gw.call(t, http.MethodPost, "/auth/roles", `{"name":"auditor"}`, forged).
		Expect(t, http.StatusUnauthorized)
}

func TestTamperedTokenIsRejected(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	token := gw.login(t, authserver.AdminLogin, authserver.AdminPassword)

	gw.call(t, http.MethodGet, "/auth/roles", "", bearer(token[:len(token)-2]+"xx")).
		Expect(t, http.StatusUnauthorized)
}

func TestAnalystTriagesScannedFindingThroughGateway(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	gw.call(t, http.MethodPost, "/auth/register", `{"login":"alice","password":"alice-password"}`, nil).
		Expect(t, http.StatusCreated)
	token := gw.login(t, "alice", "alice-password")
	gw.deliverScan(t, `[{"rule_id":"S3_PUBLIC_READ","severity":"HIGH","file":"main.tf","resource":"aws_s3_bucket.logs","message":"public"}]`)

	resp := gw.call(t, http.MethodGet, "/findings?status=open", "", bearer(token))
	resp.Expect(t, http.StatusOK)
	var list []struct {
		ID      int64 `json:"id"`
		Version int64 `json:"version"`
	}
	if err := json.Unmarshal(resp.Body, &list); err != nil || len(list) != 1 {
		t.Fatalf("findings = %s, want one", resp.Body)
	}

	h := bearer(token)
	h.Set("If-Match", `"1"`)
	gw.call(t, http.MethodPatch, fmt.Sprintf("/findings/%d/status", list[0].ID), `{"status":"acknowledged"}`, h).
		Expect(t, http.StatusOK)
	gw.call(t, http.MethodPatch, fmt.Sprintf("/findings/%d/status", list[0].ID), `{"status":"acknowledged"}`, h).
		Expect(t, http.StatusConflict)
}

func TestFindingsNeedTokenAndPermission(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	admin := gw.login(t, authserver.AdminLogin, authserver.AdminPassword) // iam:manage only

	gw.call(t, http.MethodGet, "/findings", "", nil).Expect(t, http.StatusUnauthorized)
	gw.call(t, http.MethodGet, "/findings", "", bearer(admin)).Expect(t, http.StatusForbidden)
}

func TestScanThroughGatewayCreatesFindings(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	gw.call(t, http.MethodPost, "/auth/register", `{"login":"carol","password":"carol-password"}`, nil).
		Expect(t, http.StatusCreated)
	token := gw.login(t, "carol", "carol-password") // analyst: scans:create, findings:read

	header := bearer(token)
	header.Set("Idempotency-Key", "commit-1")
	body := `{"repository":"acme/infra","files":[{"path":"main.tf",` +
		`"content":"resource \"aws_db_instance\" \"main\" {\n  publicly_accessible = true\n}\n"}]}`
	gw.call(t, http.MethodPost, "/scans", body, header).Expect(t, http.StatusCreated)
	gw.call(t, http.MethodPost, "/scans", body, header).Expect(t, http.StatusCreated) // retry: no second scan
	if n := gw.scanning.DeliverPending(t); n != 1 {
		t.Fatalf("relay delivered %d events, want 1", n)
	}

	resp := gw.call(t, http.MethodGet, "/findings?repository=acme/infra", "", bearer(token))
	resp.Expect(t, http.StatusOK)
	var found []struct {
		RuleID string `json:"rule_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(resp.Body, &found); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].RuleID != "RDS_PUBLICLY_ACCESSIBLE" || found[0].Status != "open" {
		t.Errorf("findings = %+v, want one open RDS_PUBLICLY_ACCESSIBLE", found)
	}
}

func TestInternalEventsAreNotReachableThroughGateway(t *testing.T) {
	t.Parallel()
	gw := newGateway(t)
	token := gw.login(t, authserver.AdminLogin, authserver.AdminPassword)

	gw.call(t, http.MethodPost, "/internal/events", `{}`, bearer(token)).Expect(t, http.StatusNotFound)
}

// --- helpers ---

type testGateway struct {
	url         string
	findingsURL string // direct access, as scanning has inside the Docker network
	scanning    *scanningserver.Server
}

// newGateway starts the real auth, scanning and findings modules and the gateway in front of them.
func newGateway(t *testing.T) *testGateway {
	t.Helper()
	auth := authserver.Start(t)
	findings := findingsserver.Start(t)
	scanning := scanningserver.Start(t, findings.URL)
	router, err := gateway.NewRouter(
		gateway.Routes{AuthURL: auth.URL, FindingsURL: findings.URL, ScanningURL: scanning.URL},
		authserver.Verifier(t))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return &testGateway{url: srv.URL, findingsURL: findings.URL, scanning: scanning}
}

// deliverScan sends a ScanCompleted event straight to findings, as the scanning module will.
func (g *testGateway) deliverScan(t *testing.T, violations string) {
	t.Helper()
	body := fmt.Sprintf(`{"event_id":"e1","type":"ScanCompleted","scan_id":"s1","repository":"acme/infra",`+
		`"scanned_at":%q,"violations":%s}`, time.Now().UTC().Format(time.RFC3339), violations)
	resp, err := http.Post(g.findingsURL+"/internal/events", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("deliver scan: status %d: %s", resp.StatusCode, b)
	}
}

type response = apitest.Response

func (g *testGateway) call(t *testing.T, method, path, body string, header http.Header) response {
	t.Helper()
	return apitest.Call(t, g.url, method, path, body, nil, header)
}

func (g *testGateway) login(t *testing.T, login, password string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"login": login, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	resp := g.call(t, http.MethodPost, "/auth/login", string(body), nil)
	resp.Expect(t, http.StatusOK)
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(resp.Body, &token); err != nil {
		t.Fatal(err)
	}
	return token.AccessToken
}

func bearer(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}}
}
