// Package httpjson reads and writes JSON over HTTP and maps errors to statuses.
package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"iacscanner/internal/platform/apperr"
)

// MaxBodyBytes is the largest request body Decode accepts (1 MiB).
const MaxBodyBytes = 1 << 20

// Decode reads a JSON body into dst and rejects unknown fields and bodies over MaxBodyBytes.
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	return DecodeLimit(w, r, dst, MaxBodyBytes)
}

// DecodeLimit is Decode with another limit of the body size, in bytes (a whole number of MiB).
func DecodeLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return apperr.Invalid(fmt.Sprintf("request body is larger than %d MiB", limit>>20))
		}
		return apperr.Invalid("malformed JSON body: " + err.Error())
	}
	return nil
}

// Write sends v as JSON with the given status.
func Write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError sends {"error": "..."} with the status matching the error kind.
// Errors of unknown kind are logged and hidden behind a generic message.
func WriteError(w http.ResponseWriter, err error) {
	status := StatusOf(err)
	msg := err.Error()
	if status == http.StatusInternalServerError {
		slog.Error("internal error", "err", err)
		msg = "internal error"
	}
	Write(w, status, map[string]string{"error": msg})
}

// StatusOf returns the HTTP status for the kind of err.
func StatusOf(err error) int {
	switch {
	case errors.Is(err, apperr.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, apperr.ErrUnauthenticated):
		return http.StatusUnauthorized
	case errors.Is(err, apperr.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, apperr.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, apperr.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, apperr.ErrRuleViolation):
		return http.StatusUnprocessableEntity
	case errors.Is(err, apperr.ErrUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
