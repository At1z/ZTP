package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/httpjson"
)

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
