package domain_test

import (
	"testing"
	"time"

	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
)

// --- parsing ---

func TestParseStatus(t *testing.T) {
	for _, s := range []string{"open", "acknowledged", "accepted_risk", "resolved"} {
		if _, err := domain.ParseStatus(s); err != nil {
			t.Errorf("ParseStatus(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range []string{"", "OPEN", "closed", "accepted"} {
		_, err := domain.ParseStatus(s)
		expectKind(t, err, apperr.ErrInvalid)
	}
}

func TestParseSeverity(t *testing.T) {
	for _, s := range []string{"LOW", "MEDIUM", "HIGH", "CRITICAL"} {
		if _, err := domain.ParseSeverity(s); err != nil {
			t.Errorf("ParseSeverity(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range []string{"", "high", "BLOCKER"} {
		_, err := domain.ParseSeverity(s)
		expectKind(t, err, apperr.ErrInvalid)
	}
}

// --- new finding ---

func TestNewFindingIsOpenWithVersionOne(t *testing.T) {
	d := domain.Detection{RuleID: "R1", Severity: domain.SeverityLow, File: "a.tf", Resource: "x.y"}

	f := domain.NewFinding("acme/infra", d, now)

	if f.Status() != domain.StatusOpen || f.Version() != 1 || f.StoredVersion() != 0 {
		t.Errorf("status = %s, version = %d, stored = %d; want open, 1, 0", f.Status(), f.Version(), f.StoredVersion())
	}
	if f.Fingerprint != domain.Fingerprint("R1", "a.tf", "x.y") || !f.FirstSeen.Equal(now) || !f.State().LastSeen.Equal(now) {
		t.Errorf("finding = %+v, want fingerprint and first/last seen set", f)
	}
}

// --- acknowledge ---

func TestOpenFindingCanBeAcknowledged(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusOpen)

	if err := f.Acknowledge(now); err != nil {
		t.Fatal(err)
	}

	expectChanged(t, f, domain.StatusAcknowledged)
}

func TestOnlyOpenFindingCanBeAcknowledged(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusAcknowledged, domain.StatusAcceptedRisk, domain.StatusResolved} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			expectKind(t, f.Acknowledge(now), apperr.ErrRuleViolation)
			expectUnchanged(t, f, status)
		})
	}
}

// --- accept risk ---

func TestOpenOrAcknowledgedFindingRiskCanBeAccepted(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusOpen, domain.StatusAcknowledged} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			if err := f.AcceptRisk("  compensating control  ", tomorrow, analyst, now); err != nil {
				t.Fatal(err)
			}

			expectChanged(t, f, domain.StatusAcceptedRisk)
			a, ok := f.Acceptance(now)
			if !ok || a.Reason != "compensating control" || !a.Until.Equal(tomorrow) || a.AcceptedBy != analyst.UserID || !a.AcceptedAt.Equal(now) {
				t.Errorf("acceptance = %+v, %v", a, ok)
			}
		})
	}
}

func TestRiskCannotBeAcceptedFromAcceptedOrResolved(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusAcceptedRisk, domain.StatusResolved} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			expectKind(t, f.AcceptRisk("reason", tomorrow, analyst, now), apperr.ErrRuleViolation)
			expectUnchanged(t, f, status)
		})
	}
}

func TestRiskAcceptanceRequiresReasonAndExpiry(t *testing.T) {
	for name, tc := range map[string]struct {
		reason string
		until  time.Time
	}{
		"no reason":    {"", tomorrow},
		"blank reason": {"   ", tomorrow},
		"no expiry":    {"reason", time.Time{}},
	} {
		t.Run(name, func(t *testing.T) {
			f := stored(domain.SeverityHigh, domain.StatusOpen)

			expectKind(t, f.AcceptRisk(tc.reason, tc.until, analyst, now), apperr.ErrInvalid)
			expectUnchanged(t, f, domain.StatusOpen)
		})
	}
}

func TestRiskAcceptanceMustExpireInFuture(t *testing.T) {
	for name, until := range map[string]time.Time{"now": now, "past": now.Add(-time.Minute)} {
		t.Run(name, func(t *testing.T) {
			f := stored(domain.SeverityHigh, domain.StatusOpen)

			expectKind(t, f.AcceptRisk("reason", until, analyst, now), domain.ErrAcceptanceNotInFuture)
			expectUnchanged(t, f, domain.StatusOpen)
		})
	}
}

func TestCriticalRiskCanBeAcceptedOnlyByApprover(t *testing.T) {
	t.Run("analyst is refused", func(t *testing.T) {
		f := stored(domain.SeverityCritical, domain.StatusOpen)

		expectKind(t, f.AcceptRisk("reason", tomorrow, analyst, now), domain.ErrCriticalNeedsApprover)
		expectUnchanged(t, f, domain.StatusOpen)
	})

	t.Run("approver is allowed", func(t *testing.T) {
		f := stored(domain.SeverityCritical, domain.StatusOpen)

		if err := f.AcceptRisk("reason", tomorrow, approver, now); err != nil {
			t.Fatal(err)
		}
		expectChanged(t, f, domain.StatusAcceptedRisk)
	})
}

// --- revoke acceptance ---

func TestAcceptedRiskCanBeRevoked(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusAcceptedRisk)

	if err := f.RevokeAcceptance(now); err != nil {
		t.Fatal(err)
	}

	expectChanged(t, f, domain.StatusOpen)
	if _, ok := f.Acceptance(now); ok || f.State().Acceptance != nil {
		t.Error("acceptance kept after revoking it")
	}
}

func TestOnlyAcceptedRiskCanBeRevoked(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusOpen, domain.StatusAcknowledged, domain.StatusResolved} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			expectKind(t, f.RevokeAcceptance(now), apperr.ErrRuleViolation)
			expectUnchanged(t, f, status)
		})
	}
}

// --- risk expiry ---

func TestExpiredRiskAcceptanceCountsAsOpen(t *testing.T) {
	f := withExpiredRisk()

	if f.EffectiveStatus(now) != domain.StatusOpen {
		t.Errorf("effective status = %s, want open", f.EffectiveStatus(now))
	}
	if _, ok := f.Acceptance(now); ok {
		t.Error("expired acceptance reported as in force")
	}
	if f.Status() != domain.StatusAcceptedRisk {
		t.Errorf("stored status = %s, want accepted_risk until the next change", f.Status())
	}
}

func TestRiskAcceptanceInForceKeepsAcceptedStatus(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusAcceptedRisk)

	if f.EffectiveStatus(now) != domain.StatusAcceptedRisk {
		t.Errorf("effective status = %s, want accepted_risk", f.EffectiveStatus(now))
	}
}

func TestExpiredRiskCanBeAcceptedAgainWithOneVersionStep(t *testing.T) {
	f := withExpiredRisk()

	if err := f.AcceptRisk("renewed", tomorrow, analyst, now); err != nil {
		t.Fatal(err)
	}

	expectChanged(t, f, domain.StatusAcceptedRisk)
}

func TestExpiredRiskCannotBeRevoked(t *testing.T) {
	f := withExpiredRisk()

	expectKind(t, f.RevokeAcceptance(now), apperr.ErrRuleViolation)
}

// --- system transitions ---

func TestScanResolvesUnresolvedFinding(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusOpen, domain.StatusAcknowledged, domain.StatusAcceptedRisk} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			if err := f.MarkResolved(); err != nil {
				t.Fatal(err)
			}

			expectChanged(t, f, domain.StatusResolved)
			if f.State().Acceptance != nil {
				t.Error("acceptance kept on a resolved finding")
			}
		})
	}
}

func TestResolvedFindingCannotBeResolvedAgain(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusResolved)

	expectKind(t, f.MarkResolved(), apperr.ErrRuleViolation)
	expectUnchanged(t, f, domain.StatusResolved)
}

func TestSeenAgainReopensResolvedFinding(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusResolved)

	f.MarkSeen(now, now)

	expectChanged(t, f, domain.StatusOpen)
	if !f.State().LastSeen.Equal(now) {
		t.Errorf("last seen = %v, want %v", f.State().LastSeen, now)
	}
}

func TestSeenAgainKeepsTriagedStatusAndVersion(t *testing.T) {
	for _, status := range []domain.Status{domain.StatusOpen, domain.StatusAcknowledged, domain.StatusAcceptedRisk} {
		t.Run(string(status), func(t *testing.T) {
			f := stored(domain.SeverityHigh, status)

			f.MarkSeen(now, now)

			expectUnchanged(t, f, status)
			if !f.State().LastSeen.Equal(now) {
				t.Errorf("last seen = %v, want %v", f.State().LastSeen, now)
			}
		})
	}
}

func TestSeenAgainEndsExpiredRiskAcceptance(t *testing.T) {
	f := withExpiredRisk()

	f.MarkSeen(now, now)

	expectChanged(t, f, domain.StatusOpen)
}

func TestSeenByOlderScanDoesNotMoveLastSeenBack(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusOpen)
	before := f.State().LastSeen

	f.MarkSeen(before.Add(-time.Hour), now)

	if !f.State().LastSeen.Equal(before) {
		t.Errorf("last seen = %v, want %v", f.State().LastSeen, before)
	}
}

// --- version ---

func TestCheckVersion(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusOpen)

	if err := f.CheckVersion(3); err != nil {
		t.Errorf("CheckVersion(current) = %v, want nil", err)
	}
	expectKind(t, f.CheckVersion(2), domain.ErrStaleVersion)
	expectKind(t, f.CheckVersion(2), apperr.ErrConflict)
}

func TestSeveralChangesBeforeOneSaveRaiseVersionOnce(t *testing.T) {
	f := stored(domain.SeverityHigh, domain.StatusAcceptedRisk)

	if err := f.RevokeAcceptance(now); err != nil {
		t.Fatal(err)
	}
	if err := f.Acknowledge(now); err != nil {
		t.Fatal(err)
	}

	expectChanged(t, f, domain.StatusAcknowledged)
	if f.StoredVersion() != 3 {
		t.Errorf("stored version = %d, want 3", f.StoredVersion())
	}
}
