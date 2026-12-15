package httpapi

import (
	"net/http"

	"iacscanner/internal/platform/httpjson"
)

type userResponse struct {
	ID    int64    `json:"id"`
	Login string   `json:"login"`
	Roles []string `json:"roles"`
}

func (h *handler) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.svc.ListUsers(r.Context())
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	resp := make([]userResponse, 0, len(users))
	for _, u := range users {
		resp = append(resp, userResponse{ID: u.ID, Login: u.Login, Roles: nonNil(u.Roles)})
	}
	httpjson.Write(w, http.StatusOK, resp)
}
