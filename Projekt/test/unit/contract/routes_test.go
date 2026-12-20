// Package contract_test checks that the OpenAPI contracts in api/ list exactly the routes
// the modules serve. Response bodies are checked against them by the integration tests
// (apitest.UseContract).
package contract_test

import (
	"context"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	authapi "iacscanner/internal/auth/httpapi"
	findingsapi "iacscanner/internal/findings/httpapi"
	policyapi "iacscanner/internal/policy/httpapi"
	scanningapi "iacscanner/internal/scanning/httpapi"
)

var param = regexp.MustCompile(`\{[^}]+\}`)

// normalize makes chi and OpenAPI paths comparable: /findings/{findingID}/ → /findings/{}.
func normalize(method, path string) string {
	path = param.ReplaceAllString(path, "{}")
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return method + " " + path
}

func served(t *testing.T, router http.Handler) []string {
	t.Helper()
	var routes []string
	err := chi.Walk(router.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, normalize(method, route))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(routes)
	return slices.Compact(routes)
}

func documented(t *testing.T, module string) []string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "api", module+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("api/%s.yaml is not valid OpenAPI: %v", module, err)
	}
	var routes []string
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			routes = append(routes, normalize(method, path))
		}
	}
	slices.Sort(routes)
	return routes
}

func TestContractsListExactlyTheServedRoutes(t *testing.T) {
	// Handlers are never called, so the routers need no use cases.
	for module, router := range map[string]http.Handler{
		"auth":     authapi.NewRouter(nil),
		"findings": findingsapi.NewRouter(nil, http.NotFoundHandler()),
		"scanning": scanningapi.NewRouter(nil),
		"policy":   policyapi.NewRouter(nil),
	} {
		t.Run(module, func(t *testing.T) {
			got, want := served(t, router), documented(t, module)
			for _, r := range got {
				if !slices.Contains(want, r) {
					t.Errorf("%s is served but not in api/%s.yaml", r, module)
				}
			}
			for _, r := range want {
				if !slices.Contains(got, r) {
					t.Errorf("%s is in api/%s.yaml but not served", r, module)
				}
			}
		})
	}
}
