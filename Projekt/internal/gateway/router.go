// Package gateway is the single REST entry point that routes requests to modules.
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
	AuthURL string
}

// NewRouter builds the gateway router that forwards requests to modules.
func NewRouter(routes Routes) (http.Handler, error) {
	authProxy, err := newProxy(routes.AuthURL)
	if err != nil {
		return nil, fmt.Errorf("auth route: %w", err)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Logger, middleware.Recoverer)

	r.Get("/health", httpserver.Health)
	r.Mount("/auth", authProxy)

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
