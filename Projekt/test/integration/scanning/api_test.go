// Contract tests of the scanning module: every use case through its REST API on a real PostgreSQL.
package scanning_test

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"iacscanner/internal/scanning/domain"

	"iacscanner/test/integration/apitest"
	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) {
	apitest.UseContract("scanning", "findings")
	os.Exit(testdb.Main(m))
}

// --- start a scan ---

func TestScanReportsViolationsOfTerraformFiles(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	resp := a.startScan(t, &ciBot, newKey(), request(
		file{Path: "main.tf", Content: insecureTerraform},
		file{Path: "modules/disk/main.tf", Content: secureTerraform},
	)).Expect(t, http.StatusCreated)

	s := scanOf(t, resp)
	if s.ID == "" || s.Repository != repo || s.Files != 2 || s.Resources != 5 {
		t.Errorf("scan = %+v, want 2 files and 5 resources of %s", s, repo)
	}
	if loc := resp.Header.Get("Location"); loc != "/scans/"+s.ID {
		t.Errorf("Location = %q, want /scans/%s", loc, s.ID)
	}
	want := []violation{
		{RuleID: "S3_PUBLIC_ACL", Severity: "CRITICAL", File: "main.tf", Line: 2, Resource: "aws_s3_bucket.logs"},
		{RuleID: "SG_OPEN_TO_WORLD", Severity: "HIGH", File: "main.tf", Line: 7, Resource: "aws_security_group.web"},
		{RuleID: "RDS_PUBLICLY_ACCESSIBLE", Severity: "HIGH", File: "main.tf", Line: 12, Resource: "aws_db_instance.main"},
	}
	if len(s.Violations) != len(want) {
		t.Fatalf("violations = %+v, want %d", s.Violations, len(want))
	}
	for i, w := range want {
		got := s.Violations[i]
		w.Message = got.Message
		if got != w || got.Message == "" {
			t.Errorf("violation %d = %+v, want %+v", i, got, w)
		}
	}
}

func TestScanOfSecureRepositoryHasNoViolations(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	s := scanOf(t, a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: secureTerraform})).
		Expect(t, http.StatusCreated))

	if len(s.Violations) != 0 {
		t.Errorf("violations = %+v, want none", s.Violations)
	}
	if a.count(t, "outbox") != 1 {
		t.Error("a clean scan must also send ScanCompleted, so findings resolves fixed problems")
	}
}

// examples/catalog breaks every rule of the catalog once, with the real parser in between.
func TestScanOfCatalogExampleReportsEveryRuleOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	content, err := os.ReadFile("../../../examples/catalog/main.tf")
	if err != nil {
		t.Fatal(err)
	}

	s := scanOf(t, a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: string(content)})).
		Expect(t, http.StatusCreated))

	var got, want []string
	for _, v := range s.Violations {
		got = append(got, v.RuleID)
	}
	for _, rule := range domain.DefaultRules() {
		want = append(want, rule.ID())
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rules reported = %s\nwant each once  = %s", strings.Join(got, " "), strings.Join(want, " "))
	}
}

// One violation repeats the file path, so a 1 MiB request can make an event too large for findings.
// Such a scan is refused before anything is saved: the relay could never deliver it.
func TestScanWhoseEventFindingsCannotTakeIsRefusedAndNotSaved(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	var tf strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&tf, "resource \"aws_ebs_volume\" \"v%d\" {}\n", i)
	}
	path := strings.Repeat("deep/", 400) + "main.tf"

	resp := a.startScan(t, &ciBot, newKey(), request(file{Path: path, Content: tf.String()}))

	resp.Expect(t, http.StatusBadRequest)
	if !strings.Contains(string(resp.Body), "too many to deliver") {
		t.Errorf("body = %s, want the reason", resp.Body)
	}
	if scans, events := a.count(t, "scans"), a.count(t, "outbox"); scans != 0 || events != 0 {
		t.Errorf("saved %d scans and %d events, want none", scans, events)
	}
}

func TestScanSavesScanAndEventTogether(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		Expect(t, http.StatusCreated)

	if scans, violations, events := a.count(t, "scans"), a.count(t, "violations"), a.count(t, "outbox"); scans != 1 || violations != 3 || events != 1 {
		t.Errorf("saved %d scans, %d violations, %d events; want 1, 3, 1", scans, violations, events)
	}
}

func TestInvalidScanRequestIsBadRequestAndSavesNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	for name, body := range map[string]any{
		"malformed JSON":   rawBody(`{"repository":`),
		"unknown field":    rawBody(`{"repository":"acme/infra","files":[],"branch":"main"}`),
		"no repository":    scanRequest{Files: []file{{Path: "main.tf"}}},
		"no files":         request(),
		"same path twice":  request(file{Path: "main.tf"}, file{Path: "main.tf"}),
		"syntax error":     request(file{Path: "main.tf", Content: `resource "aws_s3_bucket" "logs" {`}),
		"unsupported file": request(file{Path: "deployment.yaml", Content: "kind: Pod"}),
	} {
		t.Run(name, func(t *testing.T) {
			a.startScan(t, &ciBot, newKey(), body).Expect(t, http.StatusBadRequest)
		})
	}
	if a.count(t, "scans") != 0 || a.count(t, "outbox") != 0 || a.count(t, "idempotency_keys") != 0 {
		t.Error("a rejected request saved something")
	}
}

func TestScanRequiresIdempotencyKey(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	a.startScan(t, &ciBot, "", request(file{Path: "main.tf"})).Expect(t, http.StatusBadRequest)
}

func TestStartingScanNeedsPermission(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	body := request(file{Path: "main.tf"})

	a.startScan(t, nil, newKey(), body).Expect(t, http.StatusUnauthorized)
	a.startScan(t, &reader, newKey(), body).Expect(t, http.StatusForbidden)
}

// --- idempotency ---

func TestRetriedScanWithSameKeyReturnsFirstScan(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	key := newKey()
	body := request(file{Path: "main.tf", Content: insecureTerraform})

	first := a.startScan(t, &ciBot, key, body).Expect(t, http.StatusCreated)
	retry := a.startScan(t, &ciBot, key, body).Expect(t, http.StatusCreated)

	if scanOf(t, first).ID != scanOf(t, retry).ID {
		t.Errorf("retry returned scan %s, want %s", scanOf(t, retry).ID, scanOf(t, first).ID)
	}
	if first.Header.Get("Idempotent-Replayed") != "" || retry.Header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("Idempotent-Replayed: first %q, retry %q; want only the retry marked",
			first.Header.Get("Idempotent-Replayed"), retry.Header.Get("Idempotent-Replayed"))
	}
	if a.count(t, "scans") != 1 || a.count(t, "outbox") != 1 {
		t.Error("the retry started a second scan")
	}
}

func TestSameKeyWithOtherFilesIsConflict(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	key := newKey()

	a.startScan(t, &ciBot, key, request(file{Path: "main.tf", Content: insecureTerraform})).Expect(t, http.StatusCreated)
	a.startScan(t, &ciBot, key, request(file{Path: "main.tf", Content: secureTerraform})).Expect(t, http.StatusConflict)

	if a.count(t, "scans") != 1 {
		t.Error("the conflicting request started a scan")
	}
}

func TestKeysOfDifferentCallersDoNotClash(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	body := request(file{Path: "main.tf", Content: secureTerraform})

	first := scanOf(t, a.startScan(t, &ciBot, "build-42", body).Expect(t, http.StatusCreated))
	second := scanOf(t, a.startScan(t, &analyst, "build-42", body).Expect(t, http.StatusCreated))

	if first.ID == second.ID {
		t.Error("another caller with the same key got the first caller's scan")
	}
}

func TestConcurrentRetriesStartOneScan(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	key := newKey()
	body := request(file{Path: "main.tf", Content: insecureTerraform})

	const retries = 20
	responses := make([]response, retries)
	var wg sync.WaitGroup
	for i := range retries {
		wg.Go(func() { responses[i] = a.startScan(t, &ciBot, key, body) })
	}
	wg.Wait()

	first := scanOf(t, responses[0].Expect(t, http.StatusCreated)).ID
	for i, resp := range responses {
		if id := scanOf(t, resp.Expect(t, http.StatusCreated)).ID; id != first {
			t.Errorf("request %d got scan %s, want %s", i, id, first)
		}
	}
	if a.count(t, "scans") != 1 || a.count(t, "outbox") != 1 {
		t.Errorf("saved %d scans and %d events, want 1 and 1", a.count(t, "scans"), a.count(t, "outbox"))
	}
}

// --- get a scan ---

func TestGetScanReturnsSavedScan(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	started := scanOf(t, a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		Expect(t, http.StatusCreated))

	got := scanOf(t, a.call(t, http.MethodGet, "/scans/"+started.ID, nil, &ciBot, nil).Expect(t, http.StatusOK))

	if got.ID != started.ID || got.Files != 1 || got.Resources != 4 || len(got.Violations) != 3 {
		t.Fatalf("got %+v, want the started scan", got)
	}
	for i := range got.Violations {
		if got.Violations[i] != started.Violations[i] {
			t.Errorf("violation %d = %+v, want %+v", i, got.Violations[i], started.Violations[i])
		}
	}
}

func TestGetScanErrors(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	a.call(t, http.MethodGet, "/scans/not-a-uuid", nil, &ciBot, nil).Expect(t, http.StatusBadRequest)
	a.call(t, http.MethodGet, "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11", nil, &ciBot, nil).Expect(t, http.StatusNotFound)
	a.call(t, http.MethodGet, "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11", nil, nil, nil).Expect(t, http.StatusUnauthorized)
	a.call(t, http.MethodGet, "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11", nil, &reader, nil).Expect(t, http.StatusForbidden)
}
