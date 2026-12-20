package apitest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// contracts holds the OpenAPI documents responses are checked against; empty means no check.
var contracts []routers.Router

// UseContract makes Call check every response against the OpenAPI contracts of the modules,
// read from api/<module>.yaml. Call it from TestMain before the tests run.
//
// A response fails the test when its endpoint is not in a contract, its status is not
// documented for the endpoint, or its body does not match the schema (e.g. a renamed field,
// as every response schema forbids unknown properties). This way every contract test of a
// use case is also a test that the published contract tells the truth.
func UseContract(modules ...string) {
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "api")
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	for _, m := range modules {
		doc, err := loader.LoadFromFile(filepath.Join(dir, m+".yaml"))
		if err != nil {
			panic(fmt.Sprintf("load contract %s: %v", m, err))
		}
		if err := doc.Validate(context.Background()); err != nil {
			panic(fmt.Sprintf("contract %s is not valid OpenAPI: %v", m, err))
		}
		router, err := gorillamux.NewRouter(doc)
		if err != nil {
			panic(fmt.Sprintf("contract %s: %v", m, err))
		}
		contracts = append(contracts, router)
	}
}

// checkContract fails the test when the response breaks the contracts set by UseContract.
func checkContract(t *testing.T, req *http.Request, resp Response) {
	t.Helper()
	if len(contracts) == 0 {
		return
	}
	var (
		route  *routers.Route
		params map[string]string
	)
	for _, c := range contracts {
		if r, p, err := c.FindRoute(req); err == nil {
			route, params = r, p
			break
		}
	}
	if route == nil {
		t.Errorf("contract: %s %s is not in any contract", req.Method, req.URL.Path)
		return
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    req,
			PathParams: params,
			Route:      route,
		},
		Status: resp.Status,
		Header: resp.Header,
		Body:   io.NopCloser(bytes.NewReader(resp.Body)),
		Options: &openapi3filter.Options{
			IncludeResponseStatus: true, // an undocumented status is an error
			MultiError:            true,
		},
	}
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("contract: %s %s → %d breaks %s %s: %s\nbody: %s",
			req.Method, req.URL.Path, resp.Status, route.Method, route.Path, oneLine(err), resp.Body)
	}
}

func oneLine(err error) string {
	return strings.Join(strings.Fields(err.Error()), " ")
}
