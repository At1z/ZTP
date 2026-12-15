package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/httpjson"
)

// Roles, the permissions they grant and the users they are given to.

type nameRequest struct {
	Name string `json:"name"`
}

type roleResponse struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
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
