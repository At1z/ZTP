package findings_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"iacscanner/internal/platform/identity"
	"iacscanner/test/integration/findingsserver"
)

// Callers with the permissions of the built-in roles.
var (
	analyst  = identity.Identity{UserID: 10, Permissions: []string{"findings:read", "findings:triage"}}
	approver = identity.Identity{UserID: 20, Permissions: []string{"findings:read", "findings:triage", "findings:accept-critical"}}
	ciBot    = identity.Identity{UserID: 30, Permissions: []string{"scans:create", "gates:read"}}
	reader   = identity.Identity{UserID: 40, Permissions: []string{"findings:read"}}
)

const repo = "acme/infra"

type api struct {
	url   string
	clock *findingsserver.Clock
}

func newAPI(t *testing.T) *api {
	t.Helper()
	srv := findingsserver.Start(t)
	return &api{url: srv.URL, clock: srv.Clock}
}

// rawBody is sent as is, e.g. to test malformed JSON.
type rawBody string

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) expect(t *testing.T, status int) response {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d; body: %s", r.status, status, r.body)
	}
	return r
}

func (r response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

// call sends a request; a non-nil caller is passed in identity headers, as the gateway does.
func (a *api) call(t *testing.T, method, path string, body any, caller *identity.Identity, header http.Header) response {
	t.Helper()
	var reader io.Reader
	if raw, ok := body.(rawBody); ok {
		reader = bytes.NewReader([]byte(raw))
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.url+path, reader)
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
	return response{status: resp.StatusCode, header: resp.Header, body: b}
}

// --- events ---

type violation struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Resource string `json:"resource"`
	Message  string `json:"message"`
}

type event struct {
	EventID    string      `json:"event_id"`
	Type       string      `json:"type"`
	ScanID     string      `json:"scan_id"`
	Repository string      `json:"repository"`
	ScannedAt  time.Time   `json:"scanned_at"`
	Violations []violation `json:"violations"`
}

var eventSeq atomic.Int64

// scanEvent is a ScanCompleted event of repo, scanned at the current test time.
func (a *api) scanEvent(violations ...violation) event {
	n := eventSeq.Add(1)
	if violations == nil {
		violations = []violation{}
	}
	return event{
		EventID:    fmt.Sprintf("event-%d", n),
		Type:       "ScanCompleted",
		ScanID:     fmt.Sprintf("scan-%d", n),
		Repository: repo,
		ScannedAt:  a.clock.Now(),
		Violations: violations,
	}
}

func v(rule, severity, resource string) violation {
	return violation{RuleID: rule, Severity: severity, File: "main.tf", Resource: resource, Message: rule + " on " + resource}
}

// deliver sends an event to the internal endpoint and returns the outcome.
func (a *api) deliver(t *testing.T, ev event) string {
	t.Helper()
	var body struct {
		Outcome string `json:"outcome"`
	}
	a.call(t, http.MethodPost, "/internal/events", ev, nil, nil).expect(t, http.StatusOK).decode(t, &body)
	return body.Outcome
}

// --- findings ---

type riskAcceptance struct {
	Reason     string    `json:"reason"`
	Until      time.Time `json:"until"`
	AcceptedBy int64     `json:"accepted_by"`
}

type finding struct {
	ID             int64           `json:"id"`
	Repository     string          `json:"repository"`
	Fingerprint    string          `json:"fingerprint"`
	RuleID         string          `json:"rule_id"`
	Severity       string          `json:"severity"`
	Resource       string          `json:"resource"`
	Status         string          `json:"status"`
	RiskAcceptance *riskAcceptance `json:"risk_acceptance"`
	FirstSeen      time.Time       `json:"first_seen"`
	LastSeen       time.Time       `json:"last_seen"`
	Version        int64           `json:"version"`
}

func (a *api) list(t *testing.T, query string) []finding {
	t.Helper()
	var list []finding
	a.call(t, http.MethodGet, "/findings"+query, nil, &analyst, nil).expect(t, http.StatusOK).decode(t, &list)
	return list
}

func (a *api) get(t *testing.T, id int64) finding {
	t.Helper()
	var f finding
	a.call(t, http.MethodGet, findingPath(id), nil, &analyst, nil).expect(t, http.StatusOK).decode(t, &f)
	return f
}

// only returns the single finding of repo, failing when there is not exactly one.
func (a *api) only(t *testing.T) finding {
	t.Helper()
	list := a.list(t, "")
	if len(list) != 1 {
		t.Fatalf("findings = %d, want 1: %+v", len(list), list)
	}
	return list[0]
}

func (a *api) triage(t *testing.T, id, version int64, body any, caller identity.Identity) response {
	t.Helper()
	return a.call(t, http.MethodPatch, findingPath(id)+"/status", body, &caller, ifMatch(version))
}

func findingPath(id int64) string { return "/findings/" + strconv.FormatInt(id, 10) }

func ifMatch(version int64) http.Header {
	return http.Header{"If-Match": {`"` + strconv.FormatInt(version, 10) + `"`}}
}

func status(s string) map[string]any { return map[string]any{"status": s} }

func acceptRisk(reason string, until time.Time) map[string]any {
	return map[string]any{"status": "accepted_risk", "reason": reason, "until": until}
}
