// Package policyserver starts the real policy module in front of a findings module.
package policyserver

import (
	"net/http/httptest"
	"testing"

	"iacscanner/internal/policy/app"
	"iacscanner/internal/policy/domain"
	"iacscanner/internal/policy/findingsclient"
	"iacscanner/internal/policy/httpapi"
)

// Start serves the policy API with the given thresholds; it asks findings at findingsURL.
func Start(t *testing.T, findingsURL string, thresholds domain.Thresholds) string {
	t.Helper()
	svc := app.NewService(findingsclient.New(findingsURL), thresholds)
	srv := httptest.NewServer(httpapi.NewRouter(svc))
	t.Cleanup(srv.Close)
	return srv.URL
}
