// Package apitest sends HTTP requests to a module under test and checks the responses,
// so contract tests of every module share one client.
package apitest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"iacscanner/internal/platform/identity"
)

// RawBody is sent as is, e.g. to test malformed JSON. A plain string is sent as is too.
type RawBody string

// Response is a received response with its whole body.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Expect fails the test unless the response has the status.
func (r Response) Expect(t *testing.T, status int) Response {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status = %d, want %d; body: %s", r.Status, status, r.Body)
	}
	return r
}

// Decode reads the JSON body into v.
func (r Response) Decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		t.Fatalf("decode %s: %v", r.Body, err)
	}
}

// Call sends a request to baseURL+path. A body other than RawBody or string is sent as JSON.
// A non-nil caller is passed in identity headers, as the gateway does.
func Call(t *testing.T, baseURL, method, path string, body any, caller *identity.Identity, header http.Header) Response {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case RawBody:
		reader = bytes.NewReader([]byte(b))
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		encoded, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if caller != nil {
		caller.WriteHeaders(req.Header)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	r := Response{Status: resp.StatusCode, Header: resp.Header, Body: b}
	checkContract(t, req, r)
	return r
}
