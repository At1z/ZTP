package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"iacscanner/internal/auth/app"
	"iacscanner/internal/auth/domain"
	"iacscanner/internal/auth/httpapi"
	authdb "iacscanner/internal/auth/postgres"
	"iacscanner/internal/platform/identity"
	"iacscanner/internal/platform/postgres"
	"iacscanner/internal/platform/token"
	"iacscanner/test/integration/testdb"
)

const (
	adminLogin    = "admin"
	adminPassword = "admin-password"
)

var secret = []byte("integration-test-secret-0123456789abc")

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// --- registration and login ---

func TestRegisteredUserLogsInWithDefaultRolePermissions(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	resp := api.call(t, http.MethodPost, "/auth/register", credentials("alice", "alice-password"), nil)
	resp.expect(t, http.StatusCreated)
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	resp.decode(t, &user)

	caller := api.login(t, "alice", "alice-password")

	if user.Login != "alice" || caller.UserID != user.ID {
		t.Errorf("registered %+v, token for user %d", user, caller.UserID)
	}
	if !caller.Has("findings:triage") || caller.Has("findings:accept-critical") || caller.Has(domain.PermissionManageIAM) {
		t.Errorf("permissions = %v, want those of role %s only", caller.Permissions, domain.RoleDefault)
	}
}

func TestLoginReturnsBearerTokenValidForTenMinutes(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	resp := api.call(t, http.MethodPost, "/auth/login", credentials(adminLogin, adminPassword), nil)
	resp.expect(t, http.StatusOK)
	var body struct {
		TokenType string `json:"token_type"`
		ExpiresIn int    `json:"expires_in"`
	}
	resp.decode(t, &body)

	if body.TokenType != "Bearer" || body.ExpiresIn != 600 {
		t.Errorf("token_type = %q, expires_in = %d; want Bearer, 600", body.TokenType, body.ExpiresIn)
	}
}

func TestRegisterRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	for name, body := range map[string]any{
		"too short login":    credentials("al", "alice-password"),
		"too short password": credentials("alice", "short"),
		"unknown field":      map[string]string{"login": "alice", "password": "alice-password", "role": "admin"},
		"malformed JSON":     rawBody(`{"login":`),
	} {
		t.Run(name, func(t *testing.T) {
			api.call(t, http.MethodPost, "/auth/register", body, nil).expect(t, http.StatusBadRequest)
		})
	}
}

func TestRegisterRejectsTakenLogin(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.register(t, "alice")

	api.call(t, http.MethodPost, "/auth/register", credentials("alice", "other-password"), nil).
		expect(t, http.StatusConflict)
}

func TestLoginRejectsWrongCredentialsWithTheSameMessage(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.register(t, "alice")

	wrongPassword := api.call(t, http.MethodPost, "/auth/login", credentials("alice", "wrong-password"), nil)
	unknownLogin := api.call(t, http.MethodPost, "/auth/login", credentials("nobody", "alice-password"), nil)

	wrongPassword.expect(t, http.StatusUnauthorized)
	unknownLogin.expect(t, http.StatusUnauthorized)
	if !bytes.Equal(wrongPassword.body, unknownLogin.body) {
		t.Errorf("messages differ: %s vs %s; they must not reveal which logins exist", wrongPassword.body, unknownLogin.body)
	}
}

// --- access to management endpoints ---

func TestManagementRequiresIAMPermission(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.register(t, "alice")
	analyst := api.login(t, "alice", "alice-password")
	admin := api.login(t, adminLogin, adminPassword)

	api.call(t, http.MethodGet, "/auth/roles", nil, nil).expect(t, http.StatusUnauthorized)
	api.call(t, http.MethodGet, "/auth/roles", nil, &analyst).expect(t, http.StatusForbidden)
	api.call(t, http.MethodGet, "/auth/roles", nil, &admin).expect(t, http.StatusOK)
}

// --- managing roles and permissions ---

func TestAdministratorGrantsNewPermissionThroughNewRole(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	aliceID := api.register(t, "alice")
	admin := api.login(t, adminLogin, adminPassword)

	api.call(t, http.MethodPost, "/auth/permissions", map[string]string{"name": "reports:read"}, &admin).expect(t, http.StatusCreated)
	api.call(t, http.MethodPost, "/auth/roles", map[string]string{"name": "auditor"}, &admin).expect(t, http.StatusCreated)
	for range 2 { // assignments are idempotent
		api.call(t, http.MethodPut, "/auth/roles/auditor/permissions/reports:read", nil, &admin).expect(t, http.StatusNoContent)
		api.call(t, http.MethodPut, userRolePath("auditor", aliceID), nil, &admin).expect(t, http.StatusNoContent)
	}

	if alice := api.login(t, "alice", "alice-password"); !alice.Has("reports:read") {
		t.Errorf("alice permissions = %v, want reports:read", alice.Permissions)
	}
	if roles := api.roles(t, admin); !equal(roles["auditor"], []string{"reports:read"}) {
		t.Errorf("auditor permissions = %v, want [reports:read]", roles["auditor"])
	}
}

func TestRevokedRoleNoLongerGrantsPermissions(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	aliceID := api.register(t, "alice")
	admin := api.login(t, adminLogin, adminPassword)
	api.call(t, http.MethodPut, userRolePath("approver", aliceID), nil, &admin).expect(t, http.StatusNoContent)

	api.call(t, http.MethodDelete, userRolePath("approver", aliceID), nil, &admin).expect(t, http.StatusNoContent)

	if alice := api.login(t, "alice", "alice-password"); alice.Has("findings:accept-critical") {
		t.Errorf("alice permissions = %v, want no findings:accept-critical", alice.Permissions)
	}
}

func TestDeletedRoleIsRemovedFromUsers(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	aliceID := api.register(t, "alice")
	admin := api.login(t, adminLogin, adminPassword)
	api.call(t, http.MethodPut, userRolePath("approver", aliceID), nil, &admin).expect(t, http.StatusNoContent)

	api.call(t, http.MethodDelete, "/auth/roles/approver", nil, &admin).expect(t, http.StatusNoContent)

	if alice := api.login(t, "alice", "alice-password"); alice.Has("findings:accept-critical") {
		t.Errorf("alice permissions = %v, want no findings:accept-critical", alice.Permissions)
	}
	if _, ok := api.roles(t, admin)["approver"]; ok {
		t.Error("role approver still listed after deletion")
	}
}

func TestDeletedPermissionIsRemovedFromRoles(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	admin := api.login(t, adminLogin, adminPassword)

	api.call(t, http.MethodDelete, "/auth/permissions/findings:accept-critical", nil, &admin).expect(t, http.StatusNoContent)

	if perms := api.roles(t, admin)["approver"]; contains(perms, "findings:accept-critical") {
		t.Errorf("approver permissions = %v, want no findings:accept-critical", perms)
	}
}

func TestManagementRejectsBadRequests(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	aliceID := api.register(t, "alice")
	admin := api.login(t, adminLogin, adminPassword)

	tests := []struct {
		name         string
		method, path string
		body         any
		want         int
	}{
		{"invalid role name", http.MethodPost, "/auth/roles", map[string]string{"name": "Bad Name"}, http.StatusBadRequest},
		{"invalid permission name", http.MethodPost, "/auth/permissions", map[string]string{"name": "noaction"}, http.StatusBadRequest},
		{"invalid user id", http.MethodPut, "/auth/roles/approver/users/abc", nil, http.StatusBadRequest},
		{"duplicate role", http.MethodPost, "/auth/roles", map[string]string{"name": "approver"}, http.StatusConflict},
		{"duplicate permission", http.MethodPost, "/auth/permissions", map[string]string{"name": "iam:manage"}, http.StatusConflict},
		{"grant to missing role", http.MethodPut, "/auth/roles/ghost/permissions/iam:manage", nil, http.StatusNotFound},
		{"grant missing permission", http.MethodPut, "/auth/roles/approver/permissions/ghost:read", nil, http.StatusNotFound},
		{"assign missing user", http.MethodPut, userRolePath("approver", 9999), nil, http.StatusNotFound},
		{"assign missing role", http.MethodPut, userRolePath("ghost", aliceID), nil, http.StatusNotFound},
		{"revoke role user lacks", http.MethodDelete, userRolePath("approver", aliceID), nil, http.StatusNotFound},
		{"revoke permission role lacks", http.MethodDelete, "/auth/roles/ci/permissions/iam:manage", nil, http.StatusNotFound},
		{"delete missing role", http.MethodDelete, "/auth/roles/ghost", nil, http.StatusNotFound},
		{"delete missing permission", http.MethodDelete, "/auth/permissions/ghost:read", nil, http.StatusNotFound},
		{"delete default role", http.MethodDelete, "/auth/roles/" + domain.RoleDefault, nil, http.StatusUnprocessableEntity},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api.call(t, tc.method, tc.path, tc.body, &admin).expect(t, tc.want)
		})
	}
}

// --- the system always keeps an administrator ---

func TestLastAdministratorCannotLoseIAMPermission(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	admin := api.login(t, adminLogin, adminPassword)

	for name, path := range map[string]string{
		"revoke admin role from user":  userRolePath(domain.RoleAdmin, admin.UserID),
		"revoke iam:manage from role":  "/auth/roles/admin/permissions/" + domain.PermissionManageIAM,
		"delete admin role":            "/auth/roles/" + domain.RoleAdmin,
		"delete iam:manage permission": "/auth/permissions/" + domain.PermissionManageIAM,
	} {
		t.Run(name, func(t *testing.T) {
			api.call(t, http.MethodDelete, path, nil, &admin).expect(t, http.StatusUnprocessableEntity)
		})
	}

	if again := api.login(t, adminLogin, adminPassword); !again.Has(domain.PermissionManageIAM) {
		t.Errorf("administrator permissions = %v, want %s kept", again.Permissions, domain.PermissionManageIAM)
	}
}

func TestAdministratorCanStepDownWhenAnotherRemains(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	bobID := api.register(t, "bob")
	admin := api.login(t, adminLogin, adminPassword)
	api.call(t, http.MethodPut, userRolePath(domain.RoleAdmin, bobID), nil, &admin).expect(t, http.StatusNoContent)

	api.call(t, http.MethodDelete, userRolePath(domain.RoleAdmin, admin.UserID), nil, &admin).expect(t, http.StatusNoContent)
}

func TestConcurrentRemovalsKeepOneAdministrator(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	bobID := api.register(t, "bob")
	admin := api.login(t, adminLogin, adminPassword)
	api.call(t, http.MethodPut, userRolePath(domain.RoleAdmin, bobID), nil, &admin).expect(t, http.StatusNoContent)

	statuses := make([]int, 2)
	var wg sync.WaitGroup
	for i, userID := range []int64{admin.UserID, bobID} {
		wg.Go(func() {
			statuses[i] = api.call(t, http.MethodDelete, userRolePath(domain.RoleAdmin, userID), nil, &admin).status
		})
	}
	wg.Wait()

	if !equalInts(sorted(statuses), []int{http.StatusNoContent, http.StatusUnprocessableEntity}) {
		t.Errorf("statuses = %v, want one 204 and one 422", statuses)
	}
}

func TestEnsureAdministratorRunsOnlyOnce(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	if err := api.svc.EnsureAdministrator(context.Background(), "second-admin", "second-password"); err != nil {
		t.Fatalf("EnsureAdministrator() error = %v", err)
	}

	api.call(t, http.MethodPost, "/auth/login", credentials("second-admin", "second-password"), nil).
		expect(t, http.StatusUnauthorized)
}

// --- helpers ---

type api struct {
	url      string
	svc      *app.Service
	verifier *token.Verifier
}

// newAPI starts the auth module on its own fresh database, with the first administrator created.
func newAPI(t *testing.T) *api {
	t.Helper()
	ctx := context.Background()
	pool := testdb.NewPool(t)
	if err := postgres.Migrate(ctx, pool, authdb.Schema, authdb.Migrations()); err != nil {
		t.Fatal(err)
	}
	issuer, err := token.NewIssuer(secret, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := token.NewVerifier(secret)
	if err != nil {
		t.Fatal(err)
	}
	svc := app.NewService(authdb.NewStore(pool), issuer)
	if err := svc.EnsureAdministrator(ctx, adminLogin, adminPassword); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.NewRouter(svc))
	t.Cleanup(srv.Close)
	return &api{url: srv.URL, svc: svc, verifier: verifier}
}

// rawBody is sent as is, e.g. to test malformed JSON.
type rawBody string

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

func (r response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

// call sends a request; a non-nil caller is passed in identity headers, as the gateway does.
func (a *api) call(t *testing.T, method, path string, body any, caller *identity.Identity) response {
	t.Helper()
	var reader io.Reader
	if raw, ok := body.(rawBody); ok {
		reader = bytes.NewReader([]byte(raw))
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.url+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if caller != nil {
		caller.WriteHeaders(req.Header)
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

// register creates a user with password "<login>-password" and returns their id.
func (a *api) register(t *testing.T, login string) int64 {
	t.Helper()
	resp := a.call(t, http.MethodPost, "/auth/register", credentials(login, login+"-password"), nil)
	resp.expect(t, http.StatusCreated)
	var user struct {
		ID int64 `json:"id"`
	}
	resp.decode(t, &user)
	return user.ID
}

// login returns the identity carried by the issued token.
func (a *api) login(t *testing.T, login, password string) identity.Identity {
	t.Helper()
	resp := a.call(t, http.MethodPost, "/auth/login", credentials(login, password), nil)
	resp.expect(t, http.StatusOK)
	var body struct {
		AccessToken string `json:"access_token"`
	}
	resp.decode(t, &body)
	id, err := a.verifier.Verify(body.AccessToken)
	if err != nil {
		t.Fatalf("issued token does not verify: %v", err)
	}
	return id
}

// roles returns permissions by role name.
func (a *api) roles(t *testing.T, admin identity.Identity) map[string][]string {
	t.Helper()
	resp := a.call(t, http.MethodGet, "/auth/roles", nil, &admin)
	resp.expect(t, http.StatusOK)
	var list []struct {
		Name        string   `json:"name"`
		Permissions []string `json:"permissions"`
	}
	resp.decode(t, &list)
	roles := make(map[string][]string, len(list))
	for _, r := range list {
		roles[r.Name] = r.Permissions
	}
	return roles
}

func credentials(login, password string) map[string]string {
	return map[string]string{"login": login, "password": password}
}

func userRolePath(role string, userID int64) string {
	return fmt.Sprintf("/auth/roles/%s/users/%d", role, userID)
}
