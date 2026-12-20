package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"iacscanner/internal/gateway"
	"iacscanner/internal/platform/identity"
	"iacscanner/internal/platform/token"
)

var secret = []byte("unit-test-secret-0123456789abcdefgh")

// --- routing ---

func TestNewRouterRejectsInvalidModuleURL(t *testing.T) {
	const valid = "http://127.0.0.1:1"
	for _, url := range []string{"", "auth:8080", "://bad"} {
		for name, routes := range map[string]gateway.Routes{
			"AuthURL":     {AuthURL: url, FindingsURL: valid, ScanningURL: valid, PolicyURL: valid},
			"FindingsURL": {AuthURL: valid, FindingsURL: url, ScanningURL: valid, PolicyURL: valid},
			"ScanningURL": {AuthURL: valid, FindingsURL: valid, ScanningURL: url, PolicyURL: valid},
			"PolicyURL":   {AuthURL: valid, FindingsURL: valid, ScanningURL: valid, PolicyURL: url},
		} {
			if _, err := gateway.NewRouter(routes, verifier(t)); err == nil {
				t.Errorf("NewRouter(%s=%q) error = nil, want error", name, url)
			}
		}
	}
}

func TestGatewayHealth(t *testing.T) {
	gw := newGateway(t, "http://127.0.0.1:1")

	resp := send(t, http.MethodGet, gw.URL+"/health", nil)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestGatewayForwardsWithUnchangedPathAndStatus(t *testing.T) {
	auth := newUpstream(t)
	gw := newGateway(t, auth.URL)

	resp := send(t, http.MethodPost, gw.URL+"/auth/login?x=1", nil)

	if resp.StatusCode != http.StatusTeapot || resp.Body != "from auth" {
		t.Errorf("response = %d, want upstream response", resp.StatusCode)
	}
	if got := auth.last(t); got.path != "/auth/login?x=1" || got.header.Get("X-Forwarded-For") == "" {
		t.Errorf("upstream got path %q, X-Forwarded-For %q", got.path, got.header.Get("X-Forwarded-For"))
	}
}

func TestGatewayReturnsBadGatewayWhenModuleIsDown(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	gw := newGateway(t, down.URL)

	resp := send(t, http.MethodPost, gw.URL+"/auth/login", nil)

	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusBadGateway)
	}
}

func TestGatewayReturnsNotFoundForUnknownRoute(t *testing.T) {
	gw := newGateway(t, "http://127.0.0.1:1")

	resp := send(t, http.MethodGet, gw.URL+"/unknown", nil)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func TestGatewayDoesNotExposeInternalModuleRoutes(t *testing.T) {
	module := newUpstream(t)
	gw := newGateway(t, module.URL)
	token := issue(t, secret, identity.Identity{UserID: 1, Permissions: []string{"findings:read"}})

	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/internal/events"},
		{http.MethodGet, "/internal/scans/s1/summary"},
	} {
		resp := send(t, route.method, gw.URL+route.path, http.Header{"Authorization": {"Bearer " + token}})

		if resp.StatusCode != http.StatusNotFound || module.calls() != 0 {
			t.Errorf("%s %s: status = %d, module calls = %d; want 404 and no call",
				route.method, route.path, resp.StatusCode, module.calls())
		}
	}
}

func TestGatewayRoutesFindingsWithIdentity(t *testing.T) {
	module := newUpstream(t)
	gw := newGateway(t, module.URL)
	caller := identity.Identity{UserID: 3, Permissions: []string{"findings:read"}}

	resp := send(t, http.MethodGet, gw.URL+"/findings?status=open",
		http.Header{"Authorization": {"Bearer " + issue(t, secret, caller)}})

	if resp.StatusCode != http.StatusTeapot {
		t.Fatalf("status = %d, want it forwarded", resp.StatusCode)
	}
	got := module.last(t)
	if id, ok := identity.FromHeaders(got.header); got.path != "/findings?status=open" || !ok || id.UserID != 3 {
		t.Errorf("module got path %q, identity %+v", got.path, id)
	}
}

func TestGatewayRoutesScansWithIdentity(t *testing.T) {
	module := newUpstream(t)
	gw := newGateway(t, module.URL)
	caller := identity.Identity{UserID: 4, Permissions: []string{"scans:create"}}

	resp := send(t, http.MethodPost, gw.URL+"/scans",
		http.Header{"Authorization": {"Bearer " + issue(t, secret, caller)}, "Idempotency-Key": {"k1"}})

	if resp.StatusCode != http.StatusTeapot {
		t.Fatalf("status = %d, want it forwarded", resp.StatusCode)
	}
	got := module.last(t)
	if id, ok := identity.FromHeaders(got.header); got.path != "/scans" || !ok || id.UserID != 4 {
		t.Errorf("module got path %q, identity %+v", got.path, id)
	}
	if got.header.Get("Idempotency-Key") != "k1" {
		t.Errorf("module got Idempotency-Key %q, want k1", got.header.Get("Idempotency-Key"))
	}
}

func TestScansNeedToken(t *testing.T) {
	module := newUpstream(t)
	gw := newGateway(t, module.URL)

	for _, path := range []string{"/scans", "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11"} {
		if resp := send(t, http.MethodGet, gw.URL+path, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s status = %d, want %d", path, resp.StatusCode, http.StatusUnauthorized)
		}
	}
	if module.calls() != 0 {
		t.Errorf("module called %d times, want 0", module.calls())
	}
}

func TestGatewayRoutesGatesWithIdentity(t *testing.T) {
	module := newUpstream(t)
	gw := newGateway(t, module.URL)
	caller := identity.Identity{UserID: 5, Permissions: []string{"gates:read"}}

	resp := send(t, http.MethodGet, gw.URL+"/gates/s1",
		http.Header{"Authorization": {"Bearer " + issue(t, secret, caller)}})

	if resp.StatusCode != http.StatusTeapot {
		t.Fatalf("status = %d, want it forwarded", resp.StatusCode)
	}
	got := module.last(t)
	if id, ok := identity.FromHeaders(got.header); got.path != "/gates/s1" || !ok || id.UserID != 5 {
		t.Errorf("module got path %q, identity %+v", got.path, id)
	}
}

func TestGatesNeedToken(t *testing.T) {
	module := newUpstream(t)
	gw := newGateway(t, module.URL)

	if resp := send(t, http.MethodGet, gw.URL+"/gates/s1", nil); resp.StatusCode != http.StatusUnauthorized || module.calls() != 0 {
		t.Errorf("status = %d, module calls = %d; want 401 and no call", resp.StatusCode, module.calls())
	}
}

// --- authentication ---

func TestPublicRoutesNeedNoToken(t *testing.T) {
	auth := newUpstream(t)
	gw := newGateway(t, auth.URL)

	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/auth/register"},
		{http.MethodPost, "/auth/login"},
		{http.MethodGet, "/auth/health"},
		{http.MethodGet, "/findings/health"},
		{http.MethodGet, "/scans/health"},
		{http.MethodGet, "/gates/health"},
	} {
		resp := send(t, route.method, gw.URL+route.path, nil)
		if resp.StatusCode != http.StatusTeapot {
			t.Errorf("%s %s status = %d, want it forwarded", route.method, route.path, resp.StatusCode)
		}
	}
}

func TestProtectedRouteRejectsMissingOrInvalidToken(t *testing.T) {
	auth := newUpstream(t)
	gw := newGateway(t, auth.URL)

	for name, authorization := range map[string]string{
		"no header":         "",
		"other scheme":      "Basic YWRtaW46YWRtaW4=",
		"bearer, no token":  "Bearer ",
		"garbage token":     "Bearer not-a-jwt",
		"token from others": "Bearer " + issue(t, []byte("another-secret-0123456789abcdefghij"), identity.Identity{UserID: 1}),
	} {
		t.Run(name, func(t *testing.T) {
			resp := send(t, http.MethodGet, gw.URL+"/auth/roles", http.Header{"Authorization": {authorization}})

			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
			}
			if resp.Header.Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("WWW-Authenticate = %q, want Bearer", resp.Header.Get("WWW-Authenticate"))
			}
		})
	}
	if auth.calls() != 0 {
		t.Errorf("upstream called %d times, want 0", auth.calls())
	}
}

func TestValidTokenIsReplacedWithIdentityHeaders(t *testing.T) {
	auth := newUpstream(t)
	gw := newGateway(t, auth.URL)
	caller := identity.Identity{UserID: 7, Permissions: []string{"iam:manage"}}

	resp := send(t, http.MethodGet, gw.URL+"/auth/roles",
		http.Header{"Authorization": {"bearer " + issue(t, secret, caller)}})

	if resp.StatusCode != http.StatusTeapot {
		t.Fatalf("status = %d, want it forwarded", resp.StatusCode)
	}
	got := auth.last(t)
	if id, ok := identity.FromHeaders(got.header); !ok || id.UserID != 7 || !id.Has("iam:manage") {
		t.Errorf("upstream identity = %+v, %v; want user 7 with iam:manage", id, ok)
	}
	if got.header.Get("Authorization") != "" {
		t.Error("Authorization header forwarded, want it removed")
	}
}

func TestForgedIdentityHeadersNeverReachModule(t *testing.T) {
	auth := newUpstream(t)
	gw := newGateway(t, auth.URL)
	forged := http.Header{
		identity.HeaderUserID:      {"1"},
		identity.HeaderPermissions: {"iam:manage"},
	}

	t.Run("on protected route without token", func(t *testing.T) {
		resp := send(t, http.MethodGet, gw.URL+"/auth/roles", forged)

		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
		}
	})

	t.Run("on public route", func(t *testing.T) {
		send(t, http.MethodPost, gw.URL+"/auth/login", forged)

		if _, ok := identity.FromHeaders(auth.last(t).header); ok {
			t.Error("forged identity reached the module")
		}
	})

	t.Run("next to a valid token", func(t *testing.T) {
		h := forged.Clone()
		h.Set("Authorization", "Bearer "+issue(t, secret, identity.Identity{UserID: 9, Permissions: []string{"findings:read"}}))

		send(t, http.MethodGet, gw.URL+"/auth/roles", h)

		id, _ := identity.FromHeaders(auth.last(t).header)
		if id.UserID != 9 || id.Has("iam:manage") {
			t.Errorf("upstream identity = %+v, want the one from the token", id)
		}
	})
}

// --- helpers ---

type received struct {
	path   string
	header http.Header
}

type upstream struct {
	*httptest.Server
	requests chan received
}

// newUpstream is a fake module that records requests and answers 418 "from auth".
// Tests use it for every module behind the gateway.
func newUpstream(t *testing.T) *upstream {
	t.Helper()
	u := &upstream{requests: make(chan received, 100)}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.requests <- received{path: r.URL.RequestURI(), header: r.Header.Clone()}
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "from auth")
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *upstream) last(t *testing.T) received {
	t.Helper()
	var r received
	for {
		select {
		case r = <-u.requests:
		default:
			if r.header == nil {
				t.Fatal("upstream received no request")
			}
			return r
		}
	}
}

func (u *upstream) calls() int { return len(u.requests) }

// newGateway routes every module to moduleURL.
func newGateway(t *testing.T, moduleURL string) *httptest.Server {
	t.Helper()
	router, err := gateway.NewRouter(gateway.Routes{AuthURL: moduleURL, FindingsURL: moduleURL, ScanningURL: moduleURL, PolicyURL: moduleURL}, verifier(t))
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv
}

func verifier(t *testing.T) *token.Verifier {
	t.Helper()
	v, err := token.NewVerifier(secret)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func issue(t *testing.T, key []byte, id identity.Identity) string {
	t.Helper()
	issuer, err := token.NewIssuer(key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := issuer.Issue(id)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type reply struct {
	StatusCode int
	Header     http.Header
	Body       string
}

func send(t *testing.T, method, url string, header http.Header) reply {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{StatusCode: resp.StatusCode, Header: resp.Header, Body: string(b)}
}
