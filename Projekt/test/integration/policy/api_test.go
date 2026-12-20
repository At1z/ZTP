// Contract tests of the quality gate against the real findings module on PostgreSQL.
package policy_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"iacscanner/internal/platform/identity"
	"iacscanner/internal/policy/domain"
	"iacscanner/test/integration/apitest"
	"iacscanner/test/integration/findingsserver"
	"iacscanner/test/integration/policyserver"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) {
	apitest.UseContract("policy", "findings")
	os.Exit(testdb.Main(m))
}

var (
	ciBot   = identity.Identity{UserID: 30, Permissions: []string{"scans:create", "scans:read", "gates:read"}}
	analyst = identity.Identity{UserID: 10, Permissions: []string{"findings:read", "findings:triage"}}
)

type gate struct {
	ScanID       string   `json:"scan_id"`
	Verdict      string   `json:"verdict"`
	Repository   string   `json:"repository"`
	Reasons      []string `json:"reasons"`
	SupersededBy string   `json:"superseded_by"`
	Unresolved   *struct {
		Critical int `json:"CRITICAL"`
		High     int `json:"HIGH"`
	} `json:"unresolved"`
	Thresholds struct {
		MaxCritical int `json:"max_critical"`
		MaxHigh     int `json:"max_high"`
	} `json:"thresholds"`
}

type env struct {
	policyURL   string
	findingsURL string
	clock       *findingsserver.Clock
}

func newEnv(t *testing.T, thresholds domain.Thresholds) *env {
	t.Helper()
	findings := findingsserver.Start(t)
	return &env{
		policyURL:   policyserver.Start(t, findings.URL, thresholds),
		findingsURL: findings.URL,
		clock:       findings.Clock,
	}
}

func (e *env) gate(t *testing.T, scanID string) gate {
	t.Helper()
	var g gate
	apitest.Call(t, e.policyURL, http.MethodGet, "/gates/"+scanID, nil, &ciBot, nil).
		Expect(t, http.StatusOK).Decode(t, &g)
	return g
}

var seq atomic.Int64

// deliver sends a ScanCompleted event of acme/infra straight to findings and returns the scan id.
// Each violation is "SEVERITY:resource".
func (e *env) deliver(t *testing.T, violations ...string) string {
	t.Helper()
	n := seq.Add(1)
	scanID := fmt.Sprintf("scan-%d", n)
	vs := make([]map[string]string, 0, len(violations))
	for _, v := range violations {
		severity, resource, _ := strings.Cut(v, ":")
		vs = append(vs, map[string]string{
			"rule_id": "RULE_" + severity, "severity": severity, "file": "main.tf", "resource": resource, "message": "m",
		})
	}
	ev := map[string]any{
		"event_id": fmt.Sprintf("event-%d", n), "type": "ScanCompleted", "scan_id": scanID,
		"repository": "acme/infra", "scanned_at": e.clock.Now(), "violations": vs,
	}
	apitest.Call(t, e.findingsURL, http.MethodPost, "/internal/events", ev, nil, nil).Expect(t, http.StatusOK)
	return scanID
}

// triage changes the status of the only finding with the resource.
func (e *env) triage(t *testing.T, resource string, body map[string]any) {
	t.Helper()
	var list []struct {
		ID       int64  `json:"id"`
		Resource string `json:"resource"`
		Version  int64  `json:"version"`
	}
	apitest.Call(t, e.findingsURL, http.MethodGet, "/findings", nil, &analyst, nil).Expect(t, http.StatusOK).Decode(t, &list)
	for _, f := range list {
		if f.Resource == resource {
			apitest.Call(t, e.findingsURL, http.MethodPatch, fmt.Sprintf("/findings/%d/status", f.ID), body, &analyst,
				http.Header{"If-Match": {fmt.Sprint(f.Version)}}).Expect(t, http.StatusOK)
			return
		}
	}
	t.Fatalf("no finding of %s", resource)
}

func expectVerdict(t *testing.T, g gate, want string) {
	t.Helper()
	if g.Verdict != want {
		t.Fatalf("verdict = %s (reasons %v), want %s", g.Verdict, g.Reasons, want)
	}
}

func TestGateIsPendingUntilScanReachesFindings(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})

	g := e.gate(t, "scan-on-its-way")

	expectVerdict(t, g, "PENDING")
	if g.ScanID != "scan-on-its-way" || g.Unresolved != nil || len(g.Reasons) != 1 {
		t.Errorf("gate = %+v, want scan id, one reason, no counts", g)
	}
}

func TestCleanScanPasses(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})

	g := e.gate(t, e.deliver(t, "MEDIUM:aws_ebs_volume.data"))

	expectVerdict(t, g, "PASS")
	if g.Repository != "acme/infra" || len(g.Reasons) != 0 || g.Unresolved == nil {
		t.Errorf("gate = %+v, want acme/infra, no reasons, zero unresolved", g)
	}
}

func TestOpenCriticalOrHighFails(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})

	g := e.gate(t, e.deliver(t, "CRITICAL:aws_s3_bucket.logs", "HIGH:aws_security_group.web"))

	expectVerdict(t, g, "FAIL")
	if len(g.Reasons) != 2 || g.Unresolved.Critical != 1 || g.Unresolved.High != 1 {
		t.Errorf("gate = %+v, want 2 reasons, 1 CRITICAL and 1 HIGH unresolved", g)
	}
}

func TestAcknowledgedFindingStillFails(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})
	scanID := e.deliver(t, "HIGH:aws_security_group.web")

	e.triage(t, "aws_security_group.web", map[string]any{"status": "acknowledged"})

	expectVerdict(t, e.gate(t, scanID), "FAIL")
}

func TestAcceptedRiskPassesUntilItExpires(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})
	scanID := e.deliver(t, "HIGH:aws_security_group.web")

	e.triage(t, "aws_security_group.web", map[string]any{
		"status": "accepted_risk", "reason": "legacy VPN", "until": e.clock.Now().Add(time.Hour),
	})
	expectVerdict(t, e.gate(t, scanID), "PASS")

	e.clock.Advance(2 * time.Hour)
	expectVerdict(t, e.gate(t, scanID), "FAIL")
}

func TestThresholdsComeFromConfiguration(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{MaxCritical: 0, MaxHigh: 1})

	g := e.gate(t, e.deliver(t, "HIGH:aws_security_group.web"))

	expectVerdict(t, g, "PASS")
	if g.Thresholds.MaxHigh != 1 || g.Thresholds.MaxCritical != 0 {
		t.Errorf("thresholds = %+v, want max HIGH 1, max CRITICAL 0", g.Thresholds)
	}
}

func TestSupersededScanFailsAndAsksToScanAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})
	first := e.deliver(t, "CRITICAL:aws_s3_bucket.logs")
	e.clock.Advance(time.Minute)
	second := e.deliver(t) // a clean scan, maybe of another commit or branch

	g := e.gate(t, first)

	expectVerdict(t, g, "FAIL")
	if g.SupersededBy != second || g.Unresolved != nil || len(g.Reasons) != 1 {
		t.Errorf("gate = %+v, want superseded by %s, one reason, no counts of the newer scan", g, second)
	}
	expectVerdict(t, e.gate(t, second), "PASS")
}

func TestGateIsUnavailableWhenFindingsIsDown(t *testing.T) {
	t.Parallel()
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	policyURL := policyserver.Start(t, down.URL, domain.Thresholds{})

	resp := apitest.Call(t, policyURL, http.MethodGet, "/gates/s1", nil, &ciBot, nil).Expect(t, http.StatusServiceUnavailable)

	if strings.Contains(string(resp.Body), down.URL) {
		t.Errorf("body %s reveals the internal findings address", resp.Body)
	}
}

func TestGateNeedsPermission(t *testing.T) {
	t.Parallel()
	e := newEnv(t, domain.Thresholds{})

	apitest.Call(t, e.policyURL, http.MethodGet, "/gates/s1", nil, nil, nil).Expect(t, http.StatusUnauthorized)
	apitest.Call(t, e.policyURL, http.MethodGet, "/gates/s1", nil, &analyst, nil).Expect(t, http.StatusForbidden)
}
