package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
)

// noContent answers 204, or the error when the use case failed.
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

// nonNil makes an empty list encode as [] instead of null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
