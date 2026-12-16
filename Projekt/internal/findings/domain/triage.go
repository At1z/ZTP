package domain

import (
	"time"

	"iacscanner/internal/platform/apperr"
)

// Triage is an analyst's decision to move a finding to another status.
type Triage struct {
	Target          Status
	Reason          string    // required for StatusAcceptedRisk
	Until           time.Time // required for StatusAcceptedRisk
	ExpectedVersion int64     // the version the analyst saw
	By              Actor
}

// Triage applies the analyst's decision. Errors come in this order:
// invalid input, then an outdated version, then a forbidden transition.
//
//	open                   -> acknowledged
//	open, acknowledged     -> accepted_risk (CRITICAL only with PermissionAcceptCritical)
//	accepted_risk          -> open (acceptance revoked)
//	anything               -> resolved: never by hand, only by a scan
func (f *Finding) Triage(t Triage, now time.Time) error {
	if err := t.validate(); err != nil {
		return err
	}
	if err := f.CheckVersion(t.ExpectedVersion); err != nil {
		return err
	}
	if t.Target == StatusResolved {
		return ErrResolvedBySystemOnly
	}

	switch t.Target {
	case StatusAcknowledged:
		return f.Acknowledge(now)
	case StatusAcceptedRisk:
		return f.AcceptRisk(t.Reason, t.Until, t.By, now)
	default: // StatusOpen, checked by validate
		return f.RevokeAcceptance(now)
	}
}

func (t Triage) validate() error {
	if _, err := ParseStatus(string(t.Target)); err != nil {
		return err
	}
	if t.ExpectedVersion <= 0 {
		return apperr.Invalid("expected version must be a positive integer")
	}
	if t.Target == StatusAcceptedRisk {
		return validateAcceptance(t.Reason, t.Until)
	}
	return nil
}
