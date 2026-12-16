package domain_test

import (
	"errors"
	"testing"
	"time"

	"iacscanner/internal/findings/domain"
)

var (
	now      = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	tomorrow = now.Add(24 * time.Hour)
	analyst  = domain.Actor{UserID: 10}
	approver = domain.Actor{UserID: 20, CanAcceptCritical: true}
)

// stored returns a finding as loaded from storage: version 3, in the given status.
func stored(severity domain.Severity, status domain.Status) *domain.Finding {
	st := domain.State{Status: status, LastSeen: now.Add(-time.Hour), Version: 3}
	if status == domain.StatusAcceptedRisk {
		st.Acceptance = &domain.RiskAcceptance{Reason: "legacy", Until: tomorrow, AcceptedBy: 10, AcceptedAt: now.Add(-time.Hour)}
	}
	return domain.Restore(domain.Finding{
		ID:          1,
		Repository:  "acme/infra",
		Fingerprint: domain.Fingerprint("S3_PUBLIC_READ", "main.tf", "aws_s3_bucket.logs"),
		Detection: domain.Detection{
			RuleID: "S3_PUBLIC_READ", Severity: severity, File: "main.tf", Resource: "aws_s3_bucket.logs",
		},
		FirstSeen: now.Add(-48 * time.Hour),
	}, st)
}

// withExpiredRisk returns an accepted_risk finding whose acceptance ended an hour ago.
func withExpiredRisk() *domain.Finding {
	f := stored(domain.SeverityHigh, domain.StatusOpen)
	return domain.Restore(*f, domain.State{
		Status:     domain.StatusAcceptedRisk,
		Acceptance: &domain.RiskAcceptance{Reason: "old", Until: now.Add(-time.Hour), AcceptedBy: 10},
		LastSeen:   now.Add(-2 * time.Hour),
		Version:    3,
	})
}

func expectKind(t *testing.T, err, kind error) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("error = %v, want kind %v", err, kind)
	}
}

func expectUnchanged(t *testing.T, f *domain.Finding, status domain.Status) {
	t.Helper()
	if f.Status() != status || f.Version() != 3 {
		t.Errorf("status = %s, version = %d; want unchanged %s, 3", f.Status(), f.Version(), status)
	}
}

func expectChanged(t *testing.T, f *domain.Finding, status domain.Status) {
	t.Helper()
	if f.Status() != status || f.Version() != 4 {
		t.Errorf("status = %s, version = %d; want %s, 4", f.Status(), f.Version(), status)
	}
}
