package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"iacscanner/internal/gateway"
)

func TestNewRouterRejectsInvalidModuleURL(t *testing.T) {
	for _, url := range []string{"", "auth:8080", "://bad"} {
		if _, err := gateway.NewRouter(gateway.Routes{AuthURL: url}); err == nil {
			t.Errorf("NewRouter(AuthURL=%q) error = nil, want error", url)
		}
	}
}

func TestGatewayHealth(t *testing.T) {
	gw := newGateway(t, "http://127.0.0.1:1")

	resp := get(t, gw.URL+"/health")

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestGatewayForwardsAuthRequestsWithUnchangedPath(t *testing.T) {
	var gotPath, gotForwardedFor string
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		gotForwardedFor = r.Header.Get("X-Forwarded-For")
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "from auth")
	}))
	t.Cleanup(auth.Close)
	gw := newGateway(t, auth.URL)

	resp := get(t, gw.URL+"/auth/login?x=1")

	if resp.StatusCode != http.StatusTeapot {
		t.Errorf("status = %d, want upstream status %d", resp.StatusCode, http.StatusTeapot)
	}
	if body := readBody(t, resp); body != "from auth" {
		t.Errorf("body = %q, want upstream body", body)
	}
	if gotPath != "/auth/login?x=1" {
		t.Errorf("upstream path = %q, want %q", gotPath, "/auth/login?x=1")
	}
	if gotForwardedFor == "" {
		t.Error("X-Forwarded-For not set by gateway")
	}
}

func TestGatewayReturnsBadGatewayWhenModuleIsDown(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	gw := newGateway(t, down.URL)

	resp := get(t, gw.URL+"/auth/login")

	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusBadGateway)
	}
}

func TestGatewayReturnsNotFoundForUnknownRoute(t *testing.T) {
	gw := newGateway(t, "http://127.0.0.1:1")

	resp := get(t, gw.URL+"/unknown")

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func newGateway(t *testing.T, authURL string) *httptest.Server {
	t.Helper()
	router, err := gateway.NewRouter(gateway.Routes{AuthURL: authURL})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
