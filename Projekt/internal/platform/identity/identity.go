// Package identity carries the authenticated caller from the gateway to the modules.
//
// The gateway verifies the JWT and passes the caller in trusted headers.
// Modules are reachable only through the gateway, so they read those headers
// instead of verifying the token again.
package identity

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
)

// Headers set by the gateway for an authenticated request.
const (
	HeaderUserID      = "X-User-Id"
	HeaderPermissions = "X-User-Permissions"
)

// Identity is an authenticated caller and the permissions granted by their roles.
type Identity struct {
	UserID      int64
	Permissions []string
}

// Has reports whether the caller holds the permission.
func (id Identity) Has(permission string) bool {
	return slices.Contains(id.Permissions, permission)
}

// WriteHeaders stores the identity in request headers.
func (id Identity) WriteHeaders(h http.Header) {
	h.Set(HeaderUserID, strconv.FormatInt(id.UserID, 10))
	h.Set(HeaderPermissions, strings.Join(id.Permissions, ","))
}

// ClearHeaders removes identity headers, so a client cannot forge them.
func ClearHeaders(h http.Header) {
	h.Del(HeaderUserID)
	h.Del(HeaderPermissions)
}

// FromHeaders reads the identity set by the gateway.
func FromHeaders(h http.Header) (Identity, bool) {
	userID, err := strconv.ParseInt(h.Get(HeaderUserID), 10, 64)
	if err != nil || userID <= 0 {
		return Identity{}, false
	}
	var permissions []string
	for p := range strings.SplitSeq(h.Get(HeaderPermissions), ",") {
		if p = strings.TrimSpace(p); p != "" {
			permissions = append(permissions, p)
		}
	}
	return Identity{UserID: userID, Permissions: permissions}, true
}

// RequirePermission lets the request through only for a caller holding the permission:
// 401 without an identity, 403 without the permission.
func RequirePermission(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := FromHeaders(r.Header)
			if !ok {
				httpjson.WriteError(w, apperr.Unauthenticated("authentication required"))
				return
			}
			if !id.Has(permission) {
				httpjson.WriteError(w, apperr.Forbidden("missing permission "+permission))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
