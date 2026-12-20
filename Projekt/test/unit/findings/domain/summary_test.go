package domain_test

import (
	"testing"

	"iacscanner/internal/findings/domain"
)

func TestSummarizeCountsFindingsByEffectiveStatusAndSeverity(t *testing.T) {
	findings := []*domain.Finding{
		stored(domain.SeverityCritical, domain.StatusOpen),
		stored(domain.SeverityHigh, domain.StatusOpen),
		stored(domain.SeverityHigh, domain.StatusAcknowledged),
		stored(domain.SeverityHigh, domain.StatusAcceptedRisk),
		stored(domain.SeverityMedium, domain.StatusResolved),
		withExpiredRisk(), // HIGH, counts as open
	}

	sum := domain.Summarize("s1", "acme/infra", domain.RepositoryState{LastScanID: "s1"}, findings, now)

	want := map[domain.Status]map[domain.Severity]int{
		domain.StatusOpen:         {domain.SeverityCritical: 1, domain.SeverityHigh: 2},
		domain.StatusAcknowledged: {domain.SeverityHigh: 1},
		domain.StatusAcceptedRisk: {domain.SeverityHigh: 1},
		domain.StatusResolved:     {domain.SeverityMedium: 1},
	}
	for st, bySeverity := range want {
		for sev, n := range bySeverity {
			if got := sum.Counts[st][sev]; got != n {
				t.Errorf("%s %s = %d, want %d", st, sev, got, n)
			}
		}
	}
	if !sum.Processed || sum.Repository != "acme/infra" || sum.Superseded() {
		t.Errorf("summary = %+v, want processed, repository acme/infra, not superseded", sum)
	}
}

func TestSummaryIsSupersededWhenFindingsReflectNewerScan(t *testing.T) {
	sum := domain.Summarize("s1", "acme/infra", domain.RepositoryState{LastScanID: "s2"}, nil, now)

	if !sum.Superseded() || sum.LatestScanID != "s2" {
		t.Errorf("summary = %+v, want superseded by s2", sum)
	}
}

func TestUnprocessedScanIsNotSuperseded(t *testing.T) {
	if (domain.ScanSummary{ScanID: "s1"}).Superseded() {
		t.Error("a scan not received yet must not count as superseded")
	}
}
