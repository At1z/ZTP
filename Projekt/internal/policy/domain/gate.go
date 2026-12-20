// Package domain holds the policy model: a quality gate that decides from the findings
// of a scanned repository whether CI may go on.
package domain

import (
	"fmt"

	"iacscanner/internal/platform/apperr"
)

// Verdict is the decision of the quality gate.
type Verdict string

// Verdicts of the quality gate.
const (
	// VerdictPass: no more unresolved findings than the thresholds allow.
	VerdictPass Verdict = "PASS"
	// VerdictFail: too many unresolved findings; Reasons say which.
	VerdictFail Verdict = "FAIL"
	// VerdictPending: the scan has not reached findings yet; ask again later.
	VerdictPending Verdict = "PENDING"
)

// SeverityCounts holds numbers of findings by severity.
type SeverityCounts struct {
	Critical int
	High     int
	Medium   int
	Low      int
}

// Plus adds counts severity by severity.
func (c SeverityCounts) Plus(o SeverityCounts) SeverityCounts {
	return SeverityCounts{
		Critical: c.Critical + o.Critical,
		High:     c.High + o.High,
		Medium:   c.Medium + o.Medium,
		Low:      c.Low + o.Low,
	}
}

// ScanState is what findings knows about a scan and the findings of its repository.
// Counts use the effective status: an expired risk acceptance is open.
type ScanState struct {
	ScanID    string
	Processed bool
	// Repository and the fields below are set only for a processed scan.
	Repository string
	// LatestScanID is the scan the counts come from; it differs from ScanID when superseded.
	LatestScanID string
	Superseded   bool
	Open         SeverityCounts
	Acknowledged SeverityCounts
	AcceptedRisk SeverityCounts
	Resolved     SeverityCounts
}

// Unresolved counts findings that block the gate: open and acknowledged ones.
// Acknowledging only says that someone saw a problem; letting it through takes an explicit
// risk acceptance with a reason and an end date (for CRITICAL, by an approver).
func (s ScanState) Unresolved() SeverityCounts {
	return s.Open.Plus(s.Acknowledged)
}

// Thresholds say how many unresolved findings of a severity the gate lets through.
// MEDIUM and LOW findings never block it.
type Thresholds struct {
	MaxCritical int
	MaxHigh     int
}

// NewThresholds checks the configured thresholds.
func NewThresholds(maxCritical, maxHigh int) (Thresholds, error) {
	if maxCritical < 0 || maxHigh < 0 {
		return Thresholds{}, apperr.Invalid("gate thresholds must not be negative")
	}
	return Thresholds{MaxCritical: maxCritical, MaxHigh: maxHigh}, nil
}

// Gate is the decision for one scan.
type Gate struct {
	ScanID     string
	Repository string
	Verdict    Verdict
	// Reasons explain FAIL and PENDING.
	Reasons []string
	// SupersededBy names the newer scan of the repository that replaced this one, if any.
	SupersededBy string
	// Unresolved counts the blocking findings; set only when the verdict comes from the thresholds.
	Unresolved SeverityCounts
	Thresholds Thresholds
}

// Evaluate decides the gate for a scan.
//
// A superseded scan fails: findings keep only the current state of a repository, which comes
// from the newer scan named in SupersededBy (maybe of another commit or branch), so they say
// nothing about the code of this scan. Passing it would let CI through on someone else's scan.
func (t Thresholds) Evaluate(s ScanState) Gate {
	g := Gate{ScanID: s.ScanID, Thresholds: t}
	if !s.Processed {
		g.Verdict = VerdictPending
		g.Reasons = []string{"the scan has not reached findings yet: ask again in a moment"}
		return g
	}

	g.Repository = s.Repository
	if s.Superseded {
		g.Verdict = VerdictFail
		g.SupersededBy = s.LatestScanID
		g.Reasons = []string{fmt.Sprintf("the scan was superseded by a newer scan %s of the repository, "+
			"so the findings no longer show this scan: scan again", s.LatestScanID)}
		return g
	}
	g.Unresolved = s.Unresolved()
	if n := g.Unresolved.Critical; n > t.MaxCritical {
		g.Reasons = append(g.Reasons, tooMany(n, "CRITICAL", t.MaxCritical))
	}
	if n := g.Unresolved.High; n > t.MaxHigh {
		g.Reasons = append(g.Reasons, tooMany(n, "HIGH", t.MaxHigh))
	}
	g.Verdict = VerdictPass
	if len(g.Reasons) > 0 {
		g.Verdict = VerdictFail
	}
	return g
}

func tooMany(n int, severity string, limit int) string {
	return fmt.Sprintf("%d unresolved %s finding(s) (open or acknowledged), at most %d allowed: "+
		"fix them and scan again, or accept the risk", n, severity, limit)
}
