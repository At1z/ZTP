package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/apperr"
)

func findingIDParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "findingID"), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.Invalid("finding id must be a positive integer")
	}
	return id, nil
}

// etag formats a finding version as an entity tag, e.g. "3".
func etag(version int64) string {
	return `"` + strconv.FormatInt(version, 10) + `"`
}

// expectedVersion reads the version from "If-Match", given as "3" or 3.
func expectedVersion(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, apperr.Invalid("If-Match header with the finding version is required")
	}
	v, err := strconv.ParseInt(strings.Trim(raw, `"`), 10, 64)
	if err != nil || v <= 0 {
		return 0, apperr.Invalid(`If-Match must hold the finding version, e.g. "3"`)
	}
	return v, nil
}
