// Package httpapi exposes the quality gate over REST.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/identity"
	"iacscanner/internal/policy/app"
)

// permissionRead allows asking the quality gate.
const permissionRead = "gates:read"

type handler struct {
	svc *app.Service
}

// NewRouter returns the policy REST API.
func NewRouter(svc *app.Service) http.Handler {
	h := &handler{svc: svc}
	r := chi.NewRouter()

	r.Route("/gates", func(r chi.Router) {
		r.Get("/health", httpserver.Health)

		r.With(identity.RequirePermission(permissionRead)).Get("/{scanID}", h.getGate)
	})
	return r
}
