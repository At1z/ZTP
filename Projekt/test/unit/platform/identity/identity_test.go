package identity_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"iacscanner/internal/platform/identity"
)

func TestHeadersRoundTrip(t *testing.T) {
	want := identity.Identity{UserID: 7, Permissions: []string{"findings:read", "findings:triage"}}
	h := http.Header{}

	want.WriteHeaders(h)
	got, ok := identity.FromHeaders(h)

	if !ok || got.UserID != want.UserID || !slices.Equal(got.Permissions, want.Permissions) {
		t.Errorf("FromHeaders() = %+v, %v; want %+v, true", got, ok, want)
	}
}

func TestFromHeadersRejectsMissingOrInvalidUserID(t *testing.T) {
	for _, id := range []string{"", "abc", "0", "-3"} {
		h := http.Header{}
		h.Set(identity.HeaderUserID, id)
		if _, ok := identity.FromHeaders(h); ok {
			t.Errorf("FromHeaders(user id %q) ok = true, want false", id)
		}
	}
}

func TestClearHeadersRemovesIdentity(t *testing.T) {
	h := http.Header{}
	identity.Identity{UserID: 1, Permissions: []string{"iam:manage"}}.WriteHeaders(h)

	identity.ClearHeaders(h)

	if _, ok := identity.FromHeaders(h); ok || h.Get(identity.HeaderPermissions) != "" {
		t.Errorf("headers after ClearHeaders = %v, want none", h)
	}
}

func TestRequirePermission(t *testing.T) {
	tests := []struct {
		name   string
		caller *identity.Identity
		want   int
	}{
		{"rejects anonymous caller", nil, http.StatusUnauthorized},
		{"rejects caller without permission", &identity.Identity{UserID: 1, Permissions: []string{"findings:read"}}, http.StatusForbidden},
		{"lets in caller with permission", &identity.Identity{UserID: 1, Permissions: []string{"findings:read", "iam:manage"}}, http.StatusOK},
	}
	protected := identity.RequirePermission("iam:manage")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.caller != nil {
				tc.caller.WriteHeaders(req.Header)
			}
			rec := httptest.NewRecorder()

			protected.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
