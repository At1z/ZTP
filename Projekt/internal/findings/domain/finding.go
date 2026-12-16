// Package domain holds the findings model: a finding's lifecycle from detection,
// through the analyst's decision, to its fix, with the rules that guard every change.
package domain

import (
	"strings"
	"time"

	"iacscanner/internal/platform/apperr"
)

// PermissionAcceptCritical allows accepting the risk of a CRITICAL finding.
const PermissionAcceptCritical = "findings:accept-critical"

// Status is the stage of a finding's lifecycle.
type Status string

// Statuses of a finding.
const (
	StatusOpen         Status = "open"
	StatusAcknowledged Status = "acknowledged"
	StatusAcceptedRisk Status = "accepted_risk"
	StatusResolved     Status = "resolved"
)

// ParseStatus checks a status name sent by a client.
func ParseStatus(s string) (Status, error) {
	switch st := Status(s); st {
	case StatusOpen, StatusAcknowledged, StatusAcceptedRisk, StatusResolved:
		return st, nil
	}
	return "", apperr.Invalid("status must be one of: open, acknowledged, accepted_risk, resolved")
}

// Severity says how dangerous a finding is.
type Severity string

// Severities, from the least to the most dangerous.
const (
	SeverityLow      Severity = "LOW"
	SeverityMedium   Severity = "MEDIUM"
	SeverityHigh     Severity = "HIGH"
	SeverityCritical Severity = "CRITICAL"
)

// ParseSeverity checks a severity name.
func ParseSeverity(s string) (Severity, error) {
	switch sev := Severity(s); sev {
	case SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
		return sev, nil
	}
	return "", apperr.Invalid("severity must be one of: LOW, MEDIUM, HIGH, CRITICAL")
}

// Rule violations of the lifecycle.
var (
	ErrResolvedBySystemOnly  = apperr.RuleViolation("only a scan can resolve a finding: fix the code and scan again")
	ErrCriticalNeedsApprover = apperr.RuleViolation(
		"accepting the risk of a CRITICAL finding requires the " + PermissionAcceptCritical + " permission")
	ErrAcceptanceNotInFuture = apperr.RuleViolation("risk acceptance must expire in the future")
	ErrStaleVersion          = apperr.Conflict("finding was changed by someone else: reload it and try again")
)

// Actor is the user who changes a finding and what they are allowed to decide.
type Actor struct {
	UserID            int64
	CanAcceptCritical bool
}

// RiskAcceptance is a decision to live with a finding until a given time.
type RiskAcceptance struct {
	Reason     string
	Until      time.Time
	AcceptedBy int64
	AcceptedAt time.Time
}

// ExpiredAt reports whether the acceptance no longer holds at now.
func (a RiskAcceptance) ExpiredAt(now time.Time) bool {
	return !now.Before(a.Until)
}

// Detection describes what a rule found and where. It does not change between scans.
type Detection struct {
	RuleID   string
	Severity Severity
	File     string
	Resource string
	Message  string
}

// State is the part of a finding that changes over its lifecycle.
type State struct {
	Status     Status
	Acceptance *RiskAcceptance // set only in StatusAcceptedRisk
	LastSeen   time.Time
	Version    int64
}

// Finding is one problem in one repository, kept across scans.
// Its state changes only through methods, which enforce the lifecycle rules.
// Every saved change of status raises the version by one (optimistic locking).
type Finding struct {
	ID          int64
	Repository  string
	Fingerprint string
	Detection   Detection
	FirstSeen   time.Time

	state         State
	storedVersion int64
}

// NewFinding creates an open finding detected for the first time.
func NewFinding(repository string, d Detection, seenAt time.Time) *Finding {
	return &Finding{
		Repository:  repository,
		Fingerprint: Fingerprint(d.RuleID, d.File, d.Resource),
		Detection:   d,
		FirstSeen:   seenAt,
		state:       State{Status: StatusOpen, LastSeen: seenAt, Version: 1},
	}
}

// Restore rebuilds a finding loaded from storage.
func Restore(f Finding, s State) *Finding {
	f.state = s
	f.storedVersion = s.Version
	return &f
}

// State returns the current state, e.g. to save it.
func (f *Finding) State() State { return f.state }

// Status returns the stored status. See EffectiveStatus for the status that counts now.
func (f *Finding) Status() Status { return f.state.Status }

// Version returns the current version.
func (f *Finding) Version() int64 { return f.state.Version }

// StoredVersion is the version the finding had when it was loaded; 0 for a new finding.
// A store saves the finding only if the stored row still has this version.
func (f *Finding) StoredVersion() int64 { return f.storedVersion }

// EffectiveStatus is the status that counts at now: a risk acceptance that has
// expired counts as open, even before the expiry is saved.
func (f *Finding) EffectiveStatus(now time.Time) Status {
	if f.riskExpired(now) {
		return StatusOpen
	}
	return f.state.Status
}

// Acceptance returns the risk acceptance in force at now, if any.
func (f *Finding) Acceptance(now time.Time) (RiskAcceptance, bool) {
	if f.state.Acceptance == nil || f.riskExpired(now) {
		return RiskAcceptance{}, false
	}
	return *f.state.Acceptance, true
}

// CheckVersion fails when the client based its change on an outdated version.
func (f *Finding) CheckVersion(expected int64) error {
	if expected != f.state.Version {
		return ErrStaleVersion
	}
	return nil
}

// Acknowledge records that an analyst has seen an open finding.
func (f *Finding) Acknowledge(now time.Time) error {
	f.expireRisk(now)
	if f.state.Status != StatusOpen {
		return transitionError(f.state.Status, StatusAcknowledged)
	}
	f.setStatus(StatusAcknowledged)
	return nil
}

// AcceptRisk records a decision to live with an open or acknowledged finding
// until the given time. Accepting a CRITICAL finding needs an approver.
func (f *Finding) AcceptRisk(reason string, until time.Time, by Actor, now time.Time) error {
	if err := validateAcceptance(reason, until); err != nil {
		return err
	}

	f.expireRisk(now)
	if f.state.Status != StatusOpen && f.state.Status != StatusAcknowledged {
		return transitionError(f.state.Status, StatusAcceptedRisk)
	}
	if f.Detection.Severity == SeverityCritical && !by.CanAcceptCritical {
		return ErrCriticalNeedsApprover
	}
	if !until.After(now) {
		return ErrAcceptanceNotInFuture
	}

	f.setStatus(StatusAcceptedRisk)
	f.state.Acceptance = &RiskAcceptance{Reason: strings.TrimSpace(reason), Until: until, AcceptedBy: by.UserID, AcceptedAt: now}
	return nil
}

// RevokeAcceptance withdraws a risk acceptance; the finding is open again.
func (f *Finding) RevokeAcceptance(now time.Time) error {
	f.expireRisk(now)
	if f.state.Status != StatusAcceptedRisk {
		return transitionError(f.state.Status, StatusOpen)
	}
	f.reopen()
	return nil
}

// MarkSeen records that a scan found the finding again. A resolved finding
// is reopened and an expired risk acceptance ends. Only the system calls it.
func (f *Finding) MarkSeen(at, now time.Time) {
	if at.After(f.state.LastSeen) {
		f.state.LastSeen = at
	}
	f.expireRisk(now)
	if f.state.Status == StatusResolved {
		f.reopen()
	}
}

// MarkResolved records that a full scan of the repository no longer finds the problem.
// Only the system calls it.
func (f *Finding) MarkResolved() error {
	if f.state.Status == StatusResolved {
		return transitionError(StatusResolved, StatusResolved)
	}
	f.setStatus(StatusResolved)
	f.state.Acceptance = nil
	return nil
}

func validateAcceptance(reason string, until time.Time) error {
	if strings.TrimSpace(reason) == "" {
		return apperr.Invalid("risk acceptance requires a reason")
	}
	if until.IsZero() {
		return apperr.Invalid("risk acceptance requires an expiry time (until)")
	}
	return nil
}

func (f *Finding) riskExpired(now time.Time) bool {
	return f.state.Status == StatusAcceptedRisk && f.state.Acceptance != nil && f.state.Acceptance.ExpiredAt(now)
}

// expireRisk applies an expired risk acceptance lazily, when the finding is about to change.
func (f *Finding) expireRisk(now time.Time) {
	if f.riskExpired(now) {
		f.reopen()
	}
}

func (f *Finding) reopen() {
	f.setStatus(StatusOpen)
	f.state.Acceptance = nil
}

// setStatus changes the status; all changes made before one save raise the version once.
func (f *Finding) setStatus(s Status) {
	if s == f.state.Status {
		return
	}
	f.state.Status = s
	if f.storedVersion > 0 && f.state.Version == f.storedVersion {
		f.state.Version++
	}
}

func transitionError(from, to Status) error {
	return apperr.RuleViolation("cannot change status from " + string(from) + " to " + string(to))
}
