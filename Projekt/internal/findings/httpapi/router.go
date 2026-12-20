// Package httpapi exposes the findings use cases over REST.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/identity"
)

// Permissions checked by the findings API.
const (
	permissionRead   = "findings:read"
	permissionTriage = "findings:triage"
)

type handler struct {
	svc *app.Service
}

// NewRouter returns the findings REST API.
//
// Routes under /internal are for other modules only: the gateway does not expose them,
// so they are reachable only inside the Docker network and carry no user identity.
//
// mcp, if not nil, is served at /findings/mcp: the same use cases as MCP tools.
func NewRouter(svc *app.Service, mcp http.Handler) http.Handler {
	h := &handler{svc: svc}
	r := chi.NewRouter()

	r.Route("/findings", func(r chi.Router) {
		r.Get("/health", httpserver.Health)
		if mcp != nil {
			r.Post("/mcp", mcp.ServeHTTP) // stateless MCP: every call is one POST
		}

		r.With(identity.RequirePermission(permissionRead)).Get("/", h.listFindings)
		r.With(identity.RequirePermission(permissionRead)).Get("/{findingID}", h.getFinding)
		r.With(identity.RequirePermission(permissionTriage)).Patch("/{findingID}/status", h.triageFinding)
	})

	r.Post("/internal/events", h.receiveEvent)
	r.Get("/internal/scans/{scanID}/summary", h.getScanSummary)
	return r
}
