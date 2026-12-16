package domain_test

import (
	"testing"
	"time"

	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
)

func detection(rule, resource string) domain.Detection {
	return domain.Detection{RuleID: rule, Severity: domain.SeverityHigh, File: "main.tf", Resource: resource, Message: "m"}
}

func scanOf(at time.Time, violations ...domain.Detection) domain.ScanResult {
	return domain.ScanResult{EventID: "e1", ScanID: "s1", Repository: "acme/infra", ScannedAt: at, Violations: violations}
}

// --- fingerprint ---

func TestFingerprintIsStableAndDistinguishesProblems(t *testing.T) {
	a := domain.Fingerprint("R1", "main.tf", "aws_s3_bucket.a")
	if a != domain.Fingerprint("R1", "main.tf", "aws_s3_bucket.a") {
		t.Error("same problem gives different fingerprints")
	}
	for name, other := range map[string]string{
		"other rule":     domain.Fingerprint("R2", "main.tf", "aws_s3_bucket.a"),
		"other file":     domain.Fingerprint("R1", "other.tf", "aws_s3_bucket.a"),
		"other resource": domain.Fingerprint("R1", "main.tf", "aws_s3_bucket.b"),
		"shifted parts":  domain.Fingerprint("R1main.tf", "", "aws_s3_bucket.a"),
	} {
		if other == a {
			t.Errorf("%s gives the same fingerprint", name)
		}
	}
}

// --- validation ---

func TestScanResultValidate(t *testing.T) {
	if err := scanOf(now, detection("R1", "a.b")).Validate(); err != nil {
		t.Errorf("valid scan: %v", err)
	}
	if err := scanOf(now).Validate(); err != nil {
		t.Errorf("scan without violations: %v", err)
	}

	for name, change := range map[string]func(*domain.ScanResult){
		"no event id":      func(s *domain.ScanResult) { s.EventID = "" },
		"no scan id":       func(s *domain.ScanResult) { s.ScanID = " " },
		"no repository":    func(s *domain.ScanResult) { s.Repository = "" },
		"no scan time":     func(s *domain.ScanResult) { s.ScannedAt = time.Time{} },
		"no rule id":       func(s *domain.ScanResult) { s.Violations[0].RuleID = "" },
		"no file":          func(s *domain.ScanResult) { s.Violations[0].File = "" },
		"no resource":      func(s *domain.ScanResult) { s.Violations[0].Resource = "" },
		"unknown severity": func(s *domain.ScanResult) { s.Violations[0].Severity = "URGENT" },
	} {
		t.Run(name, func(t *testing.T) {
			s := scanOf(now, detection("R1", "a.b"))
			change(&s)
			expectKind(t, s.Validate(), apperr.ErrInvalid)
		})
	}
}

// --- superseded scans ---

func TestNewerScanSupersedesOlder(t *testing.T) {
	state := domain.RepositoryState{LastScanID: "s2", LastScannedAt: now}

	if !state.Supersedes(scanOf(now.Add(-time.Minute))) {
		t.Error("older scan not superseded")
	}
	if state.Supersedes(scanOf(now.Add(time.Minute))) || state.Supersedes(scanOf(now)) {
		t.Error("newer or same-time scan superseded")
	}
	if (domain.RepositoryState{}).Supersedes(scanOf(now)) {
		t.Error("first scan of a repository superseded")
	}
}

// --- reconcile ---

func TestReconcileCreatesOpenFindingForNewProblem(t *testing.T) {
	rec := domain.Reconcile(nil, scanOf(now, detection("R1", "a.b")), now)

	if len(rec.New) != 1 || len(rec.Changed) != 0 {
		t.Fatalf("new = %d, changed = %d; want 1, 0", len(rec.New), len(rec.Changed))
	}
	f := rec.New[0]
	if f.Status() != domain.StatusOpen || f.Repository != "acme/infra" || !f.FirstSeen.Equal(now) {
		t.Errorf("new finding = %+v", f)
	}
}

func TestReconcileDeduplicatesKnownProblem(t *testing.T) {
	existing := stored(domain.SeverityHigh, domain.StatusAcknowledged)

	rec := domain.Reconcile([]*domain.Finding{existing}, scanOf(now, existing.Detection), now)

	if len(rec.New) != 0 || len(rec.Changed) != 1 || rec.Changed[0] != existing {
		t.Fatalf("new = %d, changed = %v; want the existing finding updated", len(rec.New), rec.Changed)
	}
	expectUnchanged(t, existing, domain.StatusAcknowledged)
	if !existing.State().LastSeen.Equal(now) {
		t.Errorf("last seen = %v, want %v", existing.State().LastSeen, now)
	}
}

func TestReconcileCountsRepeatedViolationOnce(t *testing.T) {
	rec := domain.Reconcile(nil, scanOf(now, detection("R1", "a.b"), detection("R1", "a.b")), now)

	if len(rec.New) != 1 {
		t.Errorf("new = %d, want 1", len(rec.New))
	}
}

func TestReconcileResolvesFindingMissingFromScan(t *testing.T) {
	gone := stored(domain.SeverityHigh, domain.StatusAcceptedRisk)

	rec := domain.Reconcile([]*domain.Finding{gone}, scanOf(now), now)

	if len(rec.Changed) != 1 {
		t.Fatalf("changed = %d, want 1", len(rec.Changed))
	}
	expectChanged(t, gone, domain.StatusResolved)
}

func TestReconcileLeavesResolvedFindingMissingFromScan(t *testing.T) {
	resolved := stored(domain.SeverityHigh, domain.StatusResolved)

	rec := domain.Reconcile([]*domain.Finding{resolved}, scanOf(now), now)

	if len(rec.Changed) != 0 {
		t.Errorf("changed = %d, want 0", len(rec.Changed))
	}
	expectUnchanged(t, resolved, domain.StatusResolved)
}

func TestReconcileReopensResolvedFindingFoundAgain(t *testing.T) {
	back := stored(domain.SeverityHigh, domain.StatusResolved)

	rec := domain.Reconcile([]*domain.Finding{back}, scanOf(now, back.Detection), now)

	if len(rec.New) != 0 || len(rec.Changed) != 1 {
		t.Fatalf("new = %d, changed = %d; want 0, 1", len(rec.New), len(rec.Changed))
	}
	expectChanged(t, back, domain.StatusOpen)
}

func TestReconcileEndsExpiredRiskAcceptance(t *testing.T) {
	expired := withExpiredRisk()

	domain.Reconcile([]*domain.Finding{expired}, scanOf(now, expired.Detection), now)

	expectChanged(t, expired, domain.StatusOpen)
}
