package gateway

import (
	"net/http"
	"strings"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
	"iacscanner/internal/platform/identity"
)

// TokenVerifier checks an access token and returns the caller it was issued for.
type TokenVerifier interface {
	Verify(raw string) (identity.Identity, error)
}

// clearIdentity drops identity headers sent by the client. Only the gateway may set them.
func clearIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity.ClearHeaders(r.Header)
		next.ServeHTTP(w, r)
	})
}

// authenticate requires a valid "Authorization: Bearer <token>" header and passes
// the caller to the module in identity headers. The token itself is not forwarded.
func authenticate(verifier TokenVerifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearerToken(r.Header.Get("Authorization"))
			if !ok {
				unauthorized(w, apperr.Unauthenticated("missing bearer token"))
				return
			}
			caller, err := verifier.Verify(raw)
			if err != nil {
				unauthorized(w, err)
				return
			}

			r.Header.Del("Authorization")
			caller.WriteHeaders(r.Header)
			next.ServeHTTP(w, r)
		})
	}
}

func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

func unauthorized(w http.ResponseWriter, err error) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	httpjson.WriteError(w, err)
}
