// Contract tests of the findings module: every use case through its REST API on a real PostgreSQL.
package findings_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"iacscanner/internal/platform/identity"
	"iacscanner/test/integration/apitest"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) {
	apitest.UseContract("findings")
	os.Exit(testdb.Main(m))
}

// --- receiving scan results ---

func TestScanCreatesOpenFindings(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	outcome := api.deliver(t, api.scanEvent(v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs"), v("SG_OPEN", "CRITICAL", "aws_security_group.web")))

	list := api.list(t, "")
	if outcome != "applied" || len(list) != 2 {
		t.Fatalf("outcome = %s, findings = %d; want applied, 2", outcome, len(list))
	}
	for _, f := range list {
		if f.Status != "open" || f.Version != 1 || f.Repository != repo || f.Fingerprint == "" {
			t.Errorf("finding = %+v, want open, version 1", f)
		}
	}
}

func TestRedeliveredEventChangesNothing(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	ev := api.scanEvent(v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs"))
	api.deliver(t, ev)
	before := api.only(t)

	api.clock.Advance(time.Hour)
	outcome := api.deliver(t, ev)

	if after := api.only(t); outcome != "duplicate" || after != before {
		t.Errorf("outcome = %s, finding %+v -> %+v; want duplicate and no change", outcome, before, after)
	}
}

func TestConcurrentRedeliveriesApplyEventOnce(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	ev := api.scanEvent(v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs"))

	outcomes := make(chan string, 5)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { outcomes <- api.deliver(t, ev) })
	}
	wg.Wait()
	close(outcomes)

	applied := 0
	for o := range outcomes {
		if o == "applied" {
			applied++
		}
	}
	if applied != 1 || len(api.list(t, "")) != 1 {
		t.Errorf("applied = %d, findings = %d; want 1, 1", applied, len(api.list(t, "")))
	}
}

func TestSameProblemInNextScanIsDeduplicated(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	problem := v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs")
	api.deliver(t, api.scanEvent(problem))
	first := api.only(t)

	api.clock.Advance(time.Hour)
	api.deliver(t, api.scanEvent(problem))

	second := api.only(t)
	if second.ID != first.ID || !second.LastSeen.After(first.LastSeen) || !second.FirstSeen.Equal(first.FirstSeen) {
		t.Errorf("finding %+v -> %+v; want the same one with later last_seen", first, second)
	}
	if second.Version != first.Version {
		t.Errorf("version %d -> %d; seeing a finding again must not invalidate the analyst's version", first.Version, second.Version)
	}
}

func TestFixedProblemIsResolvedAndReopenedWhenItReturns(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	problem := v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs")
	api.deliver(t, api.scanEvent(problem))
	id := api.only(t).ID

	api.clock.Advance(time.Hour)
	api.deliver(t, api.scanEvent())
	if f := api.get(t, id); f.Status != "resolved" || f.Version != 2 {
		t.Fatalf("after fix: %+v, want resolved, version 2", f)
	}

	api.clock.Advance(time.Hour)
	api.deliver(t, api.scanEvent(problem))
	if f := api.only(t); f.ID != id || f.Status != "open" || f.Version != 3 {
		t.Errorf("after return: %+v, want the same finding open, version 3", f)
	}
}

func TestScanResolvesFindingsOfItsRepositoryOnly(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	other := api.scanEvent(v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs"))
	other.Repository = "acme/other"
	api.deliver(t, other)

	api.deliver(t, api.scanEvent())

	if f := api.list(t, "?repository=acme/other"); len(f) != 1 || f[0].Status != "open" {
		t.Errorf("finding of another repository = %+v, want it still open", f)
	}
}

func TestOlderScanArrivingLateIsNotApplied(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	problem := v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs")
	older := api.scanEvent()
	api.clock.Advance(time.Hour)
	api.deliver(t, api.scanEvent(problem))

	outcome := api.deliver(t, older)

	if f := api.only(t); outcome != "superseded" || f.Status != "open" {
		t.Errorf("outcome = %s, finding = %+v; want superseded and finding still open", outcome, f)
	}
}

// An event repeats the file path and message of every violation, so it can be larger than the
// 1 MiB scan request it came from; findings must still take it.
func TestEventLargerThanOneMiBIsApplied(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	violations := make([]violation, 0, 2000)
	for i := range 2000 {
		violations = append(violations, v("EBS_UNENCRYPTED", "MEDIUM", fmt.Sprintf("aws_ebs_volume.v%d_%s", i, strings.Repeat("x", 600))))
	}

	if outcome := api.deliver(t, api.scanEvent(violations...)); outcome != "applied" {
		t.Fatalf("outcome = %s, want applied", outcome)
	}
	if n := len(api.list(t, "")); n != 2000 {
		t.Errorf("findings = %d, want 2000", n)
	}
}

func TestInvalidEventIsRejected(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	for name, mutate := range map[string]func(*event){
		"wrong type":       func(e *event) { e.Type = "ScanStarted" },
		"no event id":      func(e *event) { e.EventID = "" },
		"no repository":    func(e *event) { e.Repository = "" },
		"no scan time":     func(e *event) { e.ScannedAt = time.Time{} },
		"unknown severity": func(e *event) { e.Violations[0].Severity = "URGENT" },
	} {
		t.Run(name, func(t *testing.T) {
			ev := api.scanEvent(v("S3_PUBLIC_READ", "HIGH", "aws_s3_bucket.logs"))
			mutate(&ev)
			api.call(t, http.MethodPost, "/internal/events", ev, nil, nil).Expect(t, http.StatusBadRequest)
		})
	}
	api.call(t, http.MethodPost, "/internal/events", rawBody(`{"event_id":`), nil, nil).Expect(t, http.StatusBadRequest)

	if list := api.list(t, ""); len(list) != 0 {
		t.Errorf("findings = %d, want 0", len(list))
	}
}

// --- searching ---

func TestListFiltersByRepositoryStatusAndSeverity(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(
		v("R1", "HIGH", "a.one"), v("R2", "CRITICAL", "a.two"), v("R3", "LOW", "a.three")))
	other := api.scanEvent(v("R1", "HIGH", "b.one"))
	other.Repository = "acme/other"
	api.deliver(t, other)
	high := api.list(t, "?repository="+repo+"&severity=HIGH")[0]
	api.triage(t, high.ID, high.Version, status("acknowledged"), analyst).Expect(t, http.StatusOK)

	for query, want := range map[string]int{
		"":                                   4,
		"?repository=" + repo:                3,
		"?severity=HIGH":                     2,
		"?status=open":                       3,
		"?status=acknowledged":               1,
		"?repository=acme/other&status=open": 1,
		"?status=resolved":                   0,
	} {
		if got := api.list(t, query); len(got) != want {
			t.Errorf("GET /findings%s = %d findings, want %d", query, len(got), want)
		}
	}
	for _, query := range []string{"?status=closed", "?severity=high"} {
		api.call(t, http.MethodGet, "/findings"+query, nil, &analyst, nil).Expect(t, http.StatusBadRequest)
	}
}

func TestGetFindingReturnsVersionAsETag(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "HIGH", "a.one")))
	id := api.only(t).ID

	resp := api.call(t, http.MethodGet, findingPath(id), nil, &analyst, nil).Expect(t, http.StatusOK)

	if resp.Header.Get("ETag") != `"1"` {
		t.Errorf("ETag = %q, want \"1\"", resp.Header.Get("ETag"))
	}
	api.call(t, http.MethodGet, "/findings/999", nil, &analyst, nil).Expect(t, http.StatusNotFound)
	api.call(t, http.MethodGet, "/findings/abc", nil, &analyst, nil).Expect(t, http.StatusBadRequest)
}

// --- permissions ---

func TestFindingsRequirePermissions(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "HIGH", "a.one")))
	id := api.only(t).ID

	api.call(t, http.MethodGet, "/findings", nil, nil, nil).Expect(t, http.StatusUnauthorized)
	api.call(t, http.MethodGet, "/findings", nil, &ciBot, nil).Expect(t, http.StatusForbidden)
	api.call(t, http.MethodGet, findingPath(id), nil, &ciBot, nil).Expect(t, http.StatusForbidden)
	api.triage(t, id, 1, status("acknowledged"), reader).Expect(t, http.StatusForbidden)
}

// --- triage ---

func TestAnalystAcknowledgesFinding(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "HIGH", "a.one")))
	id := api.only(t).ID

	resp := api.triage(t, id, 1, status("acknowledged"), analyst).Expect(t, http.StatusOK)

	var f finding
	resp.Decode(t, &f)
	if f.Status != "acknowledged" || f.Version != 2 || resp.Header.Get("ETag") != `"2"` {
		t.Errorf("finding = %+v, ETag %q; want acknowledged, version 2", f, resp.Header.Get("ETag"))
	}
	if stored := api.get(t, id); stored.Status != "acknowledged" || stored.Version != 2 {
		t.Errorf("stored finding = %+v", stored)
	}
}

func TestAnalystAcceptsAndRevokesRisk(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "HIGH", "a.one")))
	id := api.only(t).ID
	until := api.clock.Now().Add(30 * 24 * time.Hour)

	api.triage(t, id, 1, acceptRisk("behind VPN", until), analyst).Expect(t, http.StatusOK)
	f := api.get(t, id)
	if f.Status != "accepted_risk" || f.RiskAcceptance == nil || f.RiskAcceptance.Reason != "behind VPN" ||
		!f.RiskAcceptance.Until.Equal(until) || f.RiskAcceptance.AcceptedBy != analyst.UserID {
		t.Fatalf("after acceptance: %+v", f)
	}

	api.triage(t, id, 2, status("open"), analyst).Expect(t, http.StatusOK)
	if f := api.get(t, id); f.Status != "open" || f.RiskAcceptance != nil || f.Version != 3 {
		t.Errorf("after revoking: %+v", f)
	}
}

func TestCriticalRiskIsAcceptedOnlyByApprover(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "CRITICAL", "a.one")))
	id := api.only(t).ID
	accept := acceptRisk("temporary exception", api.clock.Now().Add(time.Hour))

	api.triage(t, id, 1, accept, analyst).Expect(t, http.StatusUnprocessableEntity)
	api.triage(t, id, 1, accept, approver).Expect(t, http.StatusOK)
}

func TestTriageErrorKinds(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "HIGH", "a.one")))
	id := api.only(t).ID
	past := api.clock.Now().Add(-time.Hour)
	future := api.clock.Now().Add(time.Hour)

	for name, tc := range map[string]struct {
		version int64
		body    any
		want    int
	}{
		"unknown status":         {1, status("closed"), http.StatusBadRequest},
		"malformed body":         {1, rawBody(`{"status":`), http.StatusBadRequest},
		"unknown field":          {1, map[string]any{"status": "acknowledged", "by": 1}, http.StatusBadRequest},
		"acceptance, no reason":  {1, acceptRisk("", future), http.StatusBadRequest},
		"acceptance, no expiry":  {1, map[string]any{"status": "accepted_risk", "reason": "r"}, http.StatusBadRequest},
		"outdated version":       {7, status("acknowledged"), http.StatusConflict},
		"resolved by hand":       {1, status("resolved"), http.StatusUnprocessableEntity},
		"open to open":           {1, status("open"), http.StatusUnprocessableEntity},
		"acceptance in the past": {1, acceptRisk("r", past), http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			api.triage(t, id, tc.version, tc.body, analyst).Expect(t, tc.want)
		})
	}

	path := findingPath(id) + "/status"
	api.call(t, http.MethodPatch, path, status("acknowledged"), &analyst, nil).Expect(t, http.StatusBadRequest)
	api.call(t, http.MethodPatch, path, status("acknowledged"), &analyst, http.Header{"If-Match": {"abc"}}).
		Expect(t, http.StatusBadRequest)
	api.triage(t, 999, 1, status("acknowledged"), analyst).Expect(t, http.StatusNotFound)

	if f := api.get(t, id); f.Status != "open" || f.Version != 1 {
		t.Errorf("finding changed by rejected requests: %+v", f)
	}
}

// Research question: how many of 50 concurrent changes of the same finding version are saved?
// Expected: exactly one; the other 49 get 409 and the stored finding holds one consistent change.
func TestFiftyConcurrentTriagesSaveExactlyOne(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("R1", "HIGH", "a.one")))
	id := api.only(t).ID
	const requests = 50

	statuses := make(chan int, requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range requests {
		caller := identity.Identity{UserID: int64(100 + i), Permissions: analyst.Permissions}
		body := status("acknowledged")
		if i%2 == 1 {
			body = acceptRisk("decided by user "+string(rune('A'+i%26)), api.clock.Now().Add(time.Hour))
		}
		wg.Go(func() {
			<-start
			statuses <- api.triage(t, id, 1, body, caller).Status
		})
	}
	close(start)
	wg.Wait()
	close(statuses)

	counts := map[int]int{}
	for s := range statuses {
		counts[s]++
	}
	t.Logf("50 concurrent PATCH with If-Match \"1\": %v", counts)
	if counts[http.StatusOK] != 1 || counts[http.StatusConflict] != requests-1 {
		t.Errorf("responses = %v, want 1 x 200 and %d x 409", counts, requests-1)
	}
	if f := api.get(t, id); f.Version != 2 || (f.Status == "accepted_risk") != (f.RiskAcceptance != nil) {
		t.Errorf("stored finding = %+v, want one consistent change, version 2", f)
	}
}

// --- risk expiry ---

func TestExpiredRiskAcceptanceCountsAsOpenUntilNextScanSavesIt(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	problem := v("R1", "HIGH", "a.one")
	api.deliver(t, api.scanEvent(problem))
	id := api.only(t).ID
	api.triage(t, id, 1, acceptRisk("short exception", api.clock.Now().Add(time.Hour)), analyst).
		Expect(t, http.StatusOK)

	api.clock.Advance(2 * time.Hour)

	if f := api.get(t, id); f.Status != "open" || f.RiskAcceptance != nil || f.Version != 2 {
		t.Errorf("after expiry: %+v, want shown as open, still version 2", f)
	}
	if open := api.list(t, "?status=open"); len(open) != 1 {
		t.Errorf("open findings = %d, want the expired one", len(open))
	}

	api.deliver(t, api.scanEvent(problem))
	if f := api.get(t, id); f.Status != "open" || f.Version != 3 {
		t.Errorf("after next scan: %+v, want open saved, version 3", f)
	}
}

// --- scan summary for the quality gate ---

type severityCounts struct {
	Critical int `json:"CRITICAL"`
	High     int `json:"HIGH"`
	Medium   int `json:"MEDIUM"`
	Low      int `json:"LOW"`
}

type scanSummary struct {
	ScanID       string `json:"scan_id"`
	Processed    bool   `json:"processed"`
	Repository   string `json:"repository"`
	LatestScanID string `json:"latest_scan_id"`
	Superseded   bool   `json:"superseded"`
	Counts       *struct {
		Open         severityCounts `json:"open"`
		Acknowledged severityCounts `json:"acknowledged"`
		AcceptedRisk severityCounts `json:"accepted_risk"`
		Resolved     severityCounts `json:"resolved"`
	} `json:"counts"`
}

func (a *api) summary(t *testing.T, scanID string) scanSummary {
	t.Helper()
	var s scanSummary
	a.call(t, http.MethodGet, "/internal/scans/"+scanID+"/summary", nil, nil, nil).Expect(t, http.StatusOK).Decode(t, &s)
	return s
}

func TestSummaryOfScanNotReceivedYetIsNotProcessed(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	s := api.summary(t, "scan-on-its-way")

	if s.Processed || s.Counts != nil || s.ScanID != "scan-on-its-way" {
		t.Errorf("summary = %+v, want not processed and no counts", s)
	}
}

func TestSummaryCountsFindingsOfScannedRepositoryByStatus(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	ev := api.scanEvent(
		v("S3_PUBLIC_ACL", "CRITICAL", "aws_s3_bucket.logs"),
		v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.web"),
		v("EBS_UNENCRYPTED", "MEDIUM", "aws_ebs_volume.data"),
	)
	api.deliver(t, ev)
	other := api.scanEvent(v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.db"))
	other.Repository = "acme/other"
	api.deliver(t, other)
	sg := api.list(t, "?repository="+repo+"&severity=HIGH")[0]
	api.triage(t, sg.ID, sg.Version, status("acknowledged"), analyst).Expect(t, http.StatusOK)

	s := api.summary(t, ev.ScanID)

	if !s.Processed || s.Superseded || s.Repository != repo || s.LatestScanID != ev.ScanID || s.Counts == nil {
		t.Fatalf("summary = %+v, want processed, current scan of %s", s, repo)
	}
	if c := s.Counts; c.Open != (severityCounts{Critical: 1, Medium: 1}) || c.Acknowledged != (severityCounts{High: 1}) {
		t.Errorf("counts = %+v, want open 1 CRITICAL + 1 MEDIUM, acknowledged 1 HIGH, other repository not counted", *c)
	}
}

func TestSummaryCountsExpiredRiskAcceptanceAsOpen(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	ev := api.scanEvent(v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.web"))
	api.deliver(t, ev)
	f := api.only(t)
	api.triage(t, f.ID, f.Version, acceptRisk("legacy", api.clock.Now().Add(time.Hour)), analyst).Expect(t, http.StatusOK)

	if c := api.summary(t, ev.ScanID).Counts; c.AcceptedRisk.High != 1 || c.Open.High != 0 {
		t.Fatalf("counts before expiry = %+v, want 1 accepted HIGH", *c)
	}
	api.clock.Advance(2 * time.Hour)
	if c := api.summary(t, ev.ScanID).Counts; c.AcceptedRisk.High != 0 || c.Open.High != 1 {
		t.Errorf("counts after expiry = %+v, want 1 open HIGH", *c)
	}
}

func TestSummaryOfOlderScanArrivingLateIsSuperseded(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	older := api.scanEvent(v("S3_PUBLIC_ACL", "CRITICAL", "aws_s3_bucket.logs"))
	api.clock.Advance(time.Hour)
	newer := api.scanEvent()
	api.deliver(t, newer)
	api.deliver(t, older)

	s := api.summary(t, older.ScanID)

	if !s.Processed || !s.Superseded || s.LatestScanID != newer.ScanID || s.Counts.Open.Critical != 0 {
		t.Errorf("summary = %+v, want superseded by %s with the newer scan's counts", s, newer.ScanID)
	}
}

func TestSummaryOfScanFollowedByNewerScanIsSuperseded(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	first := api.scanEvent(v("S3_PUBLIC_ACL", "CRITICAL", "aws_s3_bucket.logs"))
	api.deliver(t, first)
	api.clock.Advance(time.Minute)
	second := api.scanEvent()
	api.deliver(t, second)

	if s := api.summary(t, first.ScanID); !s.Superseded || s.LatestScanID != second.ScanID {
		t.Errorf("summary of first = %+v, want superseded by %s", s, second.ScanID)
	}
	if s := api.summary(t, second.ScanID); s.Superseded || s.Counts.Resolved.Critical != 1 {
		t.Errorf("summary of second = %+v, want current with 1 resolved CRITICAL", s)
	}
}
