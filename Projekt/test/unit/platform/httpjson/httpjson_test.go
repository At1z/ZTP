package httpjson_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
)

func TestStatusOf(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{apperr.Invalid("x"), http.StatusBadRequest},
		{apperr.Unauthenticated("x"), http.StatusUnauthorized},
		{apperr.Forbidden("x"), http.StatusForbidden},
		{apperr.NotFound("x"), http.StatusNotFound},
		{apperr.Conflict("x"), http.StatusConflict},
		{apperr.RuleViolation("x"), http.StatusUnprocessableEntity},
		{apperr.Unavailable("x"), http.StatusServiceUnavailable},
		{errors.New("database is down"), http.StatusInternalServerError},
	}
	for _, tc := range tests {
		if got := httpjson.StatusOf(tc.err); got != tc.want {
			t.Errorf("StatusOf(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

func TestWriteErrorHidesInternalDetails(t *testing.T) {
	rec := httptest.NewRecorder()

	httpjson.WriteError(rec, errors.New("password for db is hunter2"))

	if body := rec.Body.String(); strings.Contains(body, "hunter2") {
		t.Errorf("body = %s, leaks internal error", body)
	}
}

func TestWriteErrorShowsDomainMessage(t *testing.T) {
	rec := httptest.NewRecorder()

	httpjson.WriteError(rec, apperr.Conflict("role already exists"))

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict || body["error"] != "role already exists" {
		t.Errorf("response = %d %v, want 409 with the message", rec.Code, body)
	}
}

func TestDecode(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	t.Run("reads known fields", func(t *testing.T) {
		var p payload
		err := httpjson.Decode(httptest.NewRecorder(), request(`{"name":"admin"}`), &p)
		if err != nil || p.Name != "admin" {
			t.Errorf("Decode() = %+v, %v; want name admin, nil", p, err)
		}
	})

	for name, body := range map[string]string{
		"malformed JSON": `{"name":`,
		"unknown field":  `{"name":"admin","role":"x"}`,
		"empty body":     ``,
	} {
		t.Run("rejects "+name, func(t *testing.T) {
			var p payload
			if err := httpjson.Decode(httptest.NewRecorder(), request(body), &p); !errors.Is(err, apperr.ErrInvalid) {
				t.Errorf("Decode() error = %v, want invalid input", err)
			}
		})
	}
}

func TestDecodeRejectsBodyOverLimitWithClearMessage(t *testing.T) {
	body := `{"name":"` + strings.Repeat("a", httpjson.MaxBodyBytes) + `"}`
	var p struct {
		Name string `json:"name"`
	}

	err := httpjson.Decode(httptest.NewRecorder(), request(body), &p)

	if !errors.Is(err, apperr.ErrInvalid) || !strings.Contains(err.Error(), "larger than 1 MiB") {
		t.Errorf("Decode() error = %v, want invalid input about the 1 MiB limit", err)
	}
}

func request(body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
}

func TestDecodeLimitAcceptsBodyUpToItsOwnLimit(t *testing.T) {
	body := `{"name":"` + strings.Repeat("a", httpjson.MaxBodyBytes) + `"}` // over the default limit
	var p struct {
		Name string `json:"name"`
	}

	if err := httpjson.DecodeLimit(httptest.NewRecorder(), request(body), &p, 2<<20); err != nil {
		t.Fatalf("DecodeLimit(2 MiB) = %v, want the body read", err)
	}
	tooLarge := `{"name":"` + strings.Repeat("a", 2<<20) + `"}`
	err := httpjson.DecodeLimit(httptest.NewRecorder(), request(tooLarge), &p, 2<<20)
	if !errors.Is(err, apperr.ErrInvalid) || !strings.Contains(err.Error(), "larger than 2 MiB") {
		t.Errorf("DecodeLimit() error = %v, want invalid input about the 2 MiB limit", err)
	}
}
