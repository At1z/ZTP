// Contract tests of the scanning module: every use case through its REST API on a real PostgreSQL.
package scanning_test

import (
	"net/http"
	"os"
	"sync"
	"testing"

	"iacscanner/test/integration/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// --- start a scan ---

func TestScanReportsViolationsOfTerraformFiles(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	resp := a.startScan(t, &ciBot, newKey(), request(
		file{Path: "main.tf", Content: insecureTerraform},
		file{Path: "modules/disk/main.tf", Content: secureTerraform},
	)).expect(t, http.StatusCreated)

	s := resp.scan(t)
	if s.ID == "" || s.Repository != repo || s.Files != 2 || s.Resources != 5 {
		t.Errorf("scan = %+v, want 2 files and 5 resources of %s", s, repo)
	}
	if loc := resp.header.Get("Location"); loc != "/scans/"+s.ID {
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

	s := a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: secureTerraform})).
		expect(t, http.StatusCreated).scan(t)

	if len(s.Violations) != 0 {
		t.Errorf("violations = %+v, want none", s.Violations)
	}
	if a.count(t, "outbox") != 1 {
		t.Error("a clean scan must also send ScanCompleted, so findings resolves fixed problems")
	}
}

func TestScanSavesScanAndEventTogether(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		expect(t, http.StatusCreated)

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
			a.startScan(t, &ciBot, newKey(), body).expect(t, http.StatusBadRequest)
		})
	}
	if a.count(t, "scans") != 0 || a.count(t, "outbox") != 0 || a.count(t, "idempotency_keys") != 0 {
		t.Error("a rejected request saved something")
	}
}

func TestScanRequiresIdempotencyKey(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))

	a.startScan(t, &ciBot, "", request(file{Path: "main.tf"})).expect(t, http.StatusBadRequest)
}

func TestStartingScanNeedsPermission(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	body := request(file{Path: "main.tf"})

	a.startScan(t, nil, newKey(), body).expect(t, http.StatusUnauthorized)
	a.startScan(t, &reader, newKey(), body).expect(t, http.StatusForbidden)
}

// --- idempotency ---

func TestRetriedScanWithSameKeyReturnsFirstScan(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	key := newKey()
	body := request(file{Path: "main.tf", Content: insecureTerraform})

	first := a.startScan(t, &ciBot, key, body).expect(t, http.StatusCreated)
	retry := a.startScan(t, &ciBot, key, body).expect(t, http.StatusCreated)

	if first.scan(t).ID != retry.scan(t).ID {
		t.Errorf("retry returned scan %s, want %s", retry.scan(t).ID, first.scan(t).ID)
	}
	if first.header.Get("Idempotent-Replayed") != "" || retry.header.Get("Idempotent-Replayed") != "true" {
		t.Errorf("Idempotent-Replayed: first %q, retry %q; want only the retry marked",
			first.header.Get("Idempotent-Replayed"), retry.header.Get("Idempotent-Replayed"))
	}
	if a.count(t, "scans") != 1 || a.count(t, "outbox") != 1 {
		t.Error("the retry started a second scan")
	}
}

func TestSameKeyWithOtherFilesIsConflict(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	key := newKey()

	a.startScan(t, &ciBot, key, request(file{Path: "main.tf", Content: insecureTerraform})).expect(t, http.StatusCreated)
	a.startScan(t, &ciBot, key, request(file{Path: "main.tf", Content: secureTerraform})).expect(t, http.StatusConflict)

	if a.count(t, "scans") != 1 {
		t.Error("the conflicting request started a scan")
	}
}

func TestKeysOfDifferentCallersDoNotClash(t *testing.T) {
	t.Parallel()
	a := newAPI(t, unreachable(t))
	body := request(file{Path: "main.tf", Content: secureTerraform})

	first := a.startScan(t, &ciBot, "build-42", body).expect(t, http.StatusCreated).scan(t)
	second := a.startScan(t, &analyst, "build-42", body).expect(t, http.StatusCreated).scan(t)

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

	first := responses[0].expect(t, http.StatusCreated).scan(t).ID
	for i, resp := range responses {
		if id := resp.expect(t, http.StatusCreated).scan(t).ID; id != first {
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
	started := a.startScan(t, &ciBot, newKey(), request(file{Path: "main.tf", Content: insecureTerraform})).
		expect(t, http.StatusCreated).scan(t)

	got := a.call(t, http.MethodGet, "/scans/"+started.ID, nil, &ciBot, nil).expect(t, http.StatusOK).scan(t)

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

	a.call(t, http.MethodGet, "/scans/not-a-uuid", nil, &ciBot, nil).expect(t, http.StatusBadRequest)
	a.call(t, http.MethodGet, "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11", nil, &ciBot, nil).expect(t, http.StatusNotFound)
	a.call(t, http.MethodGet, "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11", nil, nil, nil).expect(t, http.StatusUnauthorized)
	a.call(t, http.MethodGet, "/scans/0b6b2c4e-7d6a-4a8e-9a39-3f2f1e0c9d11", nil, &reader, nil).expect(t, http.StatusForbidden)
}
