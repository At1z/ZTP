package domain_test

import (
	"errors"
	"strings"
	"testing"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/policy/domain"
)

var strict = domain.Thresholds{MaxCritical: 0, MaxHigh: 0}

func processed(open, acknowledged, acceptedRisk domain.SeverityCounts) domain.ScanState {
	return domain.ScanState{
		ScanID: "s1", Processed: true, Repository: "acme/infra", LatestScanID: "s1",
		Open: open, Acknowledged: acknowledged, AcceptedRisk: acceptedRisk,
	}
}

func expectVerdict(t *testing.T, g domain.Gate, want domain.Verdict) {
	t.Helper()
	if g.Verdict != want {
		t.Fatalf("verdict = %s (reasons %v), want %s", g.Verdict, g.Reasons, want)
	}
}

func TestNewThresholds(t *testing.T) {
	if th, err := domain.NewThresholds(0, 3); err != nil || th != (domain.Thresholds{MaxCritical: 0, MaxHigh: 3}) {
		t.Errorf("NewThresholds(0, 3) = %+v, %v; want thresholds 0 and 3", th, err)
	}
	for _, c := range [][2]int{{-1, 0}, {0, -1}} {
		if _, err := domain.NewThresholds(c[0], c[1]); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("NewThresholds(%d, %d) error = %v, want invalid", c[0], c[1], err)
		}
	}
}

func TestScanNotReceivedYetIsPending(t *testing.T) {
	g := strict.Evaluate(domain.ScanState{ScanID: "s1"})

	expectVerdict(t, g, domain.VerdictPending)
	if len(g.Reasons) != 1 || g.Repository != "" {
		t.Errorf("gate = %+v, want one reason and no repository", g)
	}
}

func TestCleanRepositoryPasses(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{}, domain.SeverityCounts{}, domain.SeverityCounts{}))

	expectVerdict(t, g, domain.VerdictPass)
	if len(g.Reasons) != 0 || g.Repository != "acme/infra" || g.SupersededBy != "" {
		t.Errorf("gate = %+v, want no reasons, repository acme/infra, not superseded", g)
	}
}

func TestOpenCriticalFails(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{Critical: 1}, domain.SeverityCounts{}, domain.SeverityCounts{}))

	expectVerdict(t, g, domain.VerdictFail)
	if len(g.Reasons) != 1 || !strings.Contains(g.Reasons[0], "1 unresolved CRITICAL") {
		t.Errorf("reasons = %v, want one about CRITICAL", g.Reasons)
	}
}

func TestOpenHighFails(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{High: 2}, domain.SeverityCounts{}, domain.SeverityCounts{}))

	expectVerdict(t, g, domain.VerdictFail)
	if len(g.Reasons) != 1 || !strings.Contains(g.Reasons[0], "2 unresolved HIGH") {
		t.Errorf("reasons = %v, want one about HIGH", g.Reasons)
	}
}

func TestEveryExceededThresholdGivesReason(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{Critical: 1, High: 1}, domain.SeverityCounts{}, domain.SeverityCounts{}))

	expectVerdict(t, g, domain.VerdictFail)
	if len(g.Reasons) != 2 {
		t.Errorf("reasons = %v, want one for CRITICAL and one for HIGH", g.Reasons)
	}
}

func TestAcknowledgedFindingStillBlocks(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{}, domain.SeverityCounts{Critical: 1, High: 1}, domain.SeverityCounts{}))

	expectVerdict(t, g, domain.VerdictFail)
	if g.Unresolved != (domain.SeverityCounts{Critical: 1, High: 1}) {
		t.Errorf("unresolved = %+v, want acknowledged findings counted", g.Unresolved)
	}
}

func TestAcceptedRiskDoesNotBlock(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{}, domain.SeverityCounts{}, domain.SeverityCounts{Critical: 1, High: 3}))

	expectVerdict(t, g, domain.VerdictPass)
}

func TestMediumAndLowNeverBlock(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{Medium: 5, Low: 9}, domain.SeverityCounts{Medium: 1}, domain.SeverityCounts{}))

	expectVerdict(t, g, domain.VerdictPass)
}

func TestThresholdLetsThroughUpToItsLimit(t *testing.T) {
	lenient := domain.Thresholds{MaxCritical: 1, MaxHigh: 2}

	expectVerdict(t, lenient.Evaluate(processed(domain.SeverityCounts{Critical: 1, High: 1}, domain.SeverityCounts{High: 1}, domain.SeverityCounts{})), domain.VerdictPass)
	expectVerdict(t, lenient.Evaluate(processed(domain.SeverityCounts{High: 2}, domain.SeverityCounts{High: 1}, domain.SeverityCounts{})), domain.VerdictFail)
	expectVerdict(t, lenient.Evaluate(processed(domain.SeverityCounts{Critical: 2}, domain.SeverityCounts{}, domain.SeverityCounts{})), domain.VerdictFail)
}

func TestSupersededScanFailsEvenWhenRepositoryIsClean(t *testing.T) {
	state := processed(domain.SeverityCounts{}, domain.SeverityCounts{}, domain.SeverityCounts{})
	state.Superseded, state.LatestScanID = true, "s2"

	g := strict.Evaluate(state)

	expectVerdict(t, g, domain.VerdictFail)
	if g.SupersededBy != "s2" || len(g.Reasons) != 1 || !strings.Contains(g.Reasons[0], "scan again") {
		t.Errorf("gate = %+v, want superseded by s2 with one reason to scan again", g)
	}
	if g.Unresolved != (domain.SeverityCounts{}) {
		t.Errorf("unresolved = %+v, want none: the counts belong to the newer scan", g.Unresolved)
	}
}

func TestCurrentScanIsNotSuperseded(t *testing.T) {
	g := strict.Evaluate(processed(domain.SeverityCounts{}, domain.SeverityCounts{}, domain.SeverityCounts{}))

	if g.SupersededBy != "" {
		t.Errorf("superseded by = %q, want empty for the current scan", g.SupersededBy)
	}
}
