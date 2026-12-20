// Package httpapi exposes the scanning use cases over REST.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/identity"
	"iacscanner/internal/scanning/app"
)

// Permissions checked by the scanning API.
const (
	permissionCreate = "scans:create"
	permissionRead   = "scans:read"
)

type handler struct {
	svc *app.Service
}

// NewRouter returns the scanning REST API.
func NewRouter(svc *app.Service) http.Handler {
	h := &handler{svc: svc}
	r := chi.NewRouter()

	r.Route("/scans", func(r chi.Router) {
		r.Get("/health", httpserver.Health)

		r.With(identity.RequirePermission(permissionCreate)).Post("/", h.startScan)
		r.With(identity.RequirePermission(permissionRead)).Get("/{scanID}", h.getScan)
	})
	return r
}
