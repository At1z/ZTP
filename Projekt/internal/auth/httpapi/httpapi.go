// Package httpapi exposes the auth use cases over REST.
package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/auth/app"
	"iacscanner/internal/auth/domain"
	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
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

type credentialsRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type nameRequest struct {
	Name string `json:"name"`
}

type userResponse struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

type userSummaryResponse struct {
	ID    int64    `json:"id"`
	Login string   `json:"login"`
	Roles []string `json:"roles"`
}

type roleResponse struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

func (h *handler) register(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	user, err := h.svc.Register(r.Context(), req.Login, req.Password)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, userResponse{ID: user.ID, Login: user.Login})
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	token, err := h.svc.Login(r.Context(), req.Login, req.Password)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, tokenResponse{
		AccessToken: token.Value,
		TokenType:   "Bearer",
		ExpiresIn:   int(token.ExpiresIn.Seconds()),
	})
}

func (h *handler) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.svc.ListUsers(r.Context())
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	resp := make([]userSummaryResponse, 0, len(users))
	for _, u := range users {
		resp = append(resp, userSummaryResponse{ID: u.ID, Login: u.Login, Roles: nonNil(u.Roles)})
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *handler) listRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := h.svc.ListRoles(r.Context())
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	resp := make([]roleResponse, 0, len(roles))
	for _, role := range roles {
		resp = append(resp, roleResponse{Name: role.Name, Permissions: nonNil(role.Permissions)})
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *handler) createRole(w http.ResponseWriter, r *http.Request) {
	var req nameRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	if err := h.svc.CreateRole(r.Context(), req.Name); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, roleResponse{Name: req.Name, Permissions: []string{}})
}

func (h *handler) deleteRole(w http.ResponseWriter, r *http.Request) {
	noContent(w, h.svc.DeleteRole(r.Context(), chi.URLParam(r, "role")))
}

func (h *handler) grantPermission(w http.ResponseWriter, r *http.Request) {
	noContent(w, h.svc.GrantPermission(r.Context(), chi.URLParam(r, "role"), chi.URLParam(r, "permission")))
}

func (h *handler) revokePermission(w http.ResponseWriter, r *http.Request) {
	noContent(w, h.svc.RevokePermission(r.Context(), chi.URLParam(r, "role"), chi.URLParam(r, "permission")))
}

func (h *handler) assignRole(w http.ResponseWriter, r *http.Request) {
	userID, err := userIDParam(r)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	noContent(w, h.svc.AssignRole(r.Context(), userID, chi.URLParam(r, "role")))
}

func (h *handler) revokeRole(w http.ResponseWriter, r *http.Request) {
	userID, err := userIDParam(r)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	noContent(w, h.svc.RevokeRole(r.Context(), userID, chi.URLParam(r, "role")))
}

func (h *handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	permissions, err := h.svc.ListPermissions(r.Context())
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, nonNil(permissions))
}

func (h *handler) createPermission(w http.ResponseWriter, r *http.Request) {
	var req nameRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	if err := h.svc.CreatePermission(r.Context(), req.Name); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusCreated, nameRequest{Name: req.Name})
}

func (h *handler) deletePermission(w http.ResponseWriter, r *http.Request) {
	noContent(w, h.svc.DeletePermission(r.Context(), chi.URLParam(r, "permission")))
}

func noContent(w http.ResponseWriter, err error) {
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func userIDParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "userID"), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.Invalid("user id must be a positive integer")
	}
	return id, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
