// Package httpapi exposes the auth use cases over REST.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/auth/app"
	"iacscanner/internal/auth/domain"
	"iacscanner/internal/platform/httpserver"
	"iacscanner/internal/platform/identity"
)

type handler struct {
	svc *app.Service
}

// NewRouter returns the auth REST API. Management endpoints require iam:manage.
func NewRouter(svc *app.Service) http.Handler {
	h := &handler{svc: svc}
	r := chi.NewRouter()
	r.Route("/auth", func(r chi.Router) {
		r.Get("/health", httpserver.Health)
		r.Post("/register", h.register)
		r.Post("/login", h.login)

		r.Group(func(r chi.Router) {
			r.Use(identity.RequirePermission(domain.PermissionManageIAM))

			r.Get("/users", h.listUsers)

			r.Get("/roles", h.listRoles)
			r.Post("/roles", h.createRole)
			r.Delete("/roles/{role}", h.deleteRole)
			r.Put("/roles/{role}/permissions/{permission}", h.grantPermission)
			r.Delete("/roles/{role}/permissions/{permission}", h.revokePermission)
			r.Put("/roles/{role}/users/{userID}", h.assignRole)
			r.Delete("/roles/{role}/users/{userID}", h.revokeRole)

			r.Get("/permissions", h.listPermissions)
			r.Post("/permissions", h.createPermission)
			r.Delete("/permissions/{permission}", h.deletePermission)
		})
	})
	return r
}
