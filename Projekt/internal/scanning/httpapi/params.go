package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"iacscanner/internal/platform/apperr"
)

func scanIDParam(r *http.Request) (string, error) {
	id, err := uuid.Parse(chi.URLParam(r, "scanID"))
	if err != nil {
		return "", apperr.Invalid("scan id must be a UUID")
	}
	return id.String(), nil
}
