package domain_test

import (
	"testing"
	"time"

	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
)

func triage(target domain.Status) domain.Triage {
	return domain.Triage{Target: target, ExpectedVersion: 3, By: analyst}
}

func TestTriageAppliesAllowedTransitions(t *testing.T) {
	accept := triage(domain.StatusAcceptedRisk)
	accept.Reason, accept.Until = "reason", tomorrow

	for name, tc := range map[string]struct {
		from domain.Status
		t    domain.Triage
		to   domain.Status
	}{
		"acknowledge":         {domain.StatusOpen, triage(domain.StatusAcknowledged), domain.StatusAcknowledged},
		"accept open":         {domain.StatusOpen, accept, domain.StatusAcceptedRisk},
		"accept acknowledged": {domain.StatusAcknowledged, accept, domain.StatusAcceptedRisk},
		"revoke acceptance":   {domain.StatusAcceptedRisk, triage(domain.StatusOpen), domain.StatusOpen},
	} {
		t.Run(name, func(t *testing.T) {
			f := stored(domain.SeverityHigh, tc.from)

			if err := f.Triage(tc.t, now); err != nil {
				t.Fatal(err)
			}
			expectChanged(t, f, tc.to)
		})
	}
}

func TestTriageCannotResolveFinding(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusOpen, domain.StatusAcknowledged, domain.StatusAcceptedRisk} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			expectKind(t, f.Triage(triage(domain.StatusResolved), now), domain.ErrResolvedBySystemOnly)
			expectUnchanged(t, f, status)
		})
	}
}

func TestTriageRejectsForbiddenTransitions(t *testing.T) {
	for name, tc := range map[string]struct{ from, to domain.Status }{
		"open to open":                 {domain.StatusOpen, domain.StatusOpen},
		"acknowledged to acknowledged": {domain.StatusAcknowledged, domain.StatusAcknowledged},
		"acknowledged to open":         {domain.StatusAcknowledged, domain.StatusOpen},
		"resolved to open":             {domain.StatusResolved, domain.StatusOpen},
		"resolved to acknowledged":     {domain.StatusResolved, domain.StatusAcknowledged},
	} {
		t.Run(name, func(t *testing.T) {
			f := stored(domain.SeverityHigh, tc.from)

			expectKind(t, f.Triage(triage(tc.to), now), apperr.ErrRuleViolation)
			expectUnchanged(t, f, tc.from)
		})
	}
}

func TestTriageRejectsOutdatedVersion(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusOpen)
	tr := triage(domain.StatusAcknowledged)
	tr.ExpectedVersion = 2

	expectKind(t, f.Triage(tr, now), domain.ErrStaleVersion)
	expectUnchanged(t, f, domain.StatusOpen)
}

// Invalid input wins over an outdated version, which wins over a broken rule.
func TestTriageReportsErrorsInOrderInputVersionRule(t *testing.T) {
	t.Run("invalid input before outdated version", func(t *testing.T) {
		f := stored(domain.SeverityHigh, domain.StatusOpen)
		tr := triage(domain.StatusAcceptedRisk) // no reason
		tr.ExpectedVersion = 2

		expectKind(t, f.Triage(tr, now), apperr.ErrInvalid)
	})

	t.Run("outdated version before forbidden transition", func(t *testing.T) {
		f := stored(domain.SeverityHigh, domain.StatusResolved)
		tr := triage(domain.StatusResolved)
		tr.ExpectedVersion = 2

		expectKind(t, f.Triage(tr, now), apperr.ErrConflict)
	})
}

func TestTriageRejectsInvalidInput(t *testing.T) {
	for name, tr := range map[string]domain.Triage{
		"unknown status":    {Target: "closed", ExpectedVersion: 3},
		"no version":        {Target: domain.StatusAcknowledged},
		"accept, no reason": {Target: domain.StatusAcceptedRisk, Until: tomorrow, ExpectedVersion: 3},
		"accept, no expiry": {Target: domain.StatusAcceptedRisk, Reason: "r", ExpectedVersion: 3},
	} {
		t.Run(name, func(t *testing.T) {
			f := stored(domain.SeverityHigh, domain.StatusOpen)

			expectKind(t, f.Triage(tr, now), apperr.ErrInvalid)
		})
	}
}

func TestTriageOfCriticalNeedsApprover(t *testing.T) {
	tr := domain.Triage{Target: domain.StatusAcceptedRisk, Reason: "r", Until: now.Add(time.Hour), ExpectedVersion: 3}

	f := stored(domain.SeverityCritical, domain.StatusOpen)
	tr.By = analyst
	expectKind(t, f.Triage(tr, now), domain.ErrCriticalNeedsApprover)

	tr.By = approver
	if err := f.Triage(tr, now); err != nil {
		t.Fatalf("approver: %v", err)
	}
}
