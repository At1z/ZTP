// Package gateway is the single REST entry point: it authenticates callers
// and routes requests to modules.
package gateway

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"iacscanner/internal/platform/httpserver"
)

// Routes holds the base URLs of the modules behind the gateway.
type Routes struct {
	AuthURL     string
	FindingsURL string
	ScanningURL string
	PolicyURL   string
}

// NewRouter builds the gateway router. Every route requires a valid token
// unless it is listed as public here. Module routes under /internal are never exposed.
func NewRouter(routes Routes, verifier TokenVerifier) (http.Handler, error) {
	authProxy, err := newProxy(routes.AuthURL)
	if err != nil {
		return nil, fmt.Errorf("auth route: %w", err)
	}
	findingsProxy, err := newProxy(routes.FindingsURL)
	if err != nil {
		return nil, fmt.Errorf("findings route: %w", err)
	}
	scanningProxy, err := newProxy(routes.ScanningURL)
	if err != nil {
		return nil, fmt.Errorf("scanning route: %w", err)
	}
	policyProxy, err := newProxy(routes.PolicyURL)
	if err != nil {
		return nil, fmt.Errorf("policy route: %w", err)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Logger, middleware.Recoverer)
	r.Use(clearIdentity)

	r.Get("/health", httpserver.Health)

	// Public: a caller without a token can only get one.
	r.Post("/auth/register", authProxy.ServeHTTP)
	r.Post("/auth/login", authProxy.ServeHTTP)
	r.Get("/auth/health", authProxy.ServeHTTP)
	r.Get("/findings/health", findingsProxy.ServeHTTP)
	r.Get("/scans/health", scanningProxy.ServeHTTP)
	r.Get("/gates/health", policyProxy.ServeHTTP)

	r.Group(func(r chi.Router) {
		r.Use(authenticate(verifier))
		r.Mount("/auth", authProxy)
		r.Mount("/findings", findingsProxy)
		r.Mount("/scans", scanningProxy)
		r.Mount("/gates", policyProxy)
	})

	return r, nil
}

func newProxy(target string) (http.Handler, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid module url %q", target)
	}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			pr.SetXForwarded()
		},
	}, nil
}
