package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"iacscanner/internal/platform/apperr"
)

// Fingerprint identifies the same problem across scans of a repository.
// Renaming the file gives a new fingerprint (a deliberate simplification).
func Fingerprint(ruleID, file, resource string) string {
	sum := sha256.Sum256([]byte(ruleID + "\x00" + file + "\x00" + resource))
	return hex.EncodeToString(sum[:])
}

// ScanResult is a completed full scan of one repository, delivered as an event.
// The same event may be delivered more than once.
type ScanResult struct {
	EventID    string
	ScanID     string
	Repository string
	ScannedAt  time.Time
	Violations []Detection
}

// Validate checks that the event carries everything needed to reconcile findings.
func (s ScanResult) Validate() error {
	switch {
	case strings.TrimSpace(s.EventID) == "":
		return apperr.Invalid("event id is required")
	case strings.TrimSpace(s.ScanID) == "":
		return apperr.Invalid("scan id is required")
	case strings.TrimSpace(s.Repository) == "":
		return apperr.Invalid("repository is required")
	case s.ScannedAt.IsZero():
		return apperr.Invalid("scan time is required")
	}
	for _, v := range s.Violations {
		if strings.TrimSpace(v.RuleID) == "" || strings.TrimSpace(v.File) == "" || strings.TrimSpace(v.Resource) == "" {
			return apperr.Invalid("every violation needs a rule id, file and resource")
		}
		if _, err := ParseSeverity(string(v.Severity)); err != nil {
			return err
		}
	}
	return nil
}

// RepositoryState remembers the latest scan of a repository that changed its findings.
type RepositoryState struct {
	LastScanID    string
	LastScannedAt time.Time
}

// Supersedes reports whether the remembered scan is newer than s. A late,
// older scan must not resolve or reopen findings a newer scan already decided on.
func (r RepositoryState) Supersedes(s ScanResult) bool {
	return r.LastScannedAt.After(s.ScannedAt)
}

// Reconciliation is what a scan changes in the findings of its repository.
type Reconciliation struct {
	New     []*Finding
	Changed []*Finding
}

// Reconcile applies a full scan of a repository to its existing findings:
//   - a new fingerprint creates an open finding,
//   - a known fingerprint updates last seen; a resolved finding is reopened,
//   - a finding missing from the scan is resolved,
//   - an expired risk acceptance ends.
//
// Violations with the same fingerprint count as one finding.
func Reconcile(existing []*Finding, scan ScanResult, now time.Time) Reconciliation {
	byFingerprint := make(map[string]*Finding, len(existing))
	for _, f := range existing {
		byFingerprint[f.Fingerprint] = f
	}

	var rec Reconciliation
	seen := make(map[string]bool, len(scan.Violations))
	for _, v := range scan.Violations {
		fp := Fingerprint(v.RuleID, v.File, v.Resource)
		if seen[fp] {
			continue
		}
		seen[fp] = true

		if f, ok := byFingerprint[fp]; ok {
			f.MarkSeen(scan.ScannedAt, now)
			rec.Changed = append(rec.Changed, f)
			continue
		}
		rec.New = append(rec.New, NewFinding(scan.Repository, v, scan.ScannedAt))
	}

	for _, f := range existing {
		if seen[f.Fingerprint] || f.Status() == StatusResolved {
			continue
		}
		_ = f.MarkResolved() // cannot fail: the finding is not resolved yet
		rec.Changed = append(rec.Changed, f)
	}
	return rec
}

// ScanSummary is the state of a repository's findings as a quality gate sees it after a scan.
type ScanSummary struct {
	ScanID string
	// Processed is false until the scan event has been received.
	Processed  bool
	Repository string
	// LatestScanID is the scan the findings reflect. It differs from ScanID when a newer
	// scan of the repository was applied, before or after this one arrived.
	LatestScanID string
	// Counts holds findings by effective status (an expired risk acceptance is open) and severity.
	Counts map[Status]map[Severity]int
}

// Superseded reports whether the findings reflect a newer scan than this one.
func (s ScanSummary) Superseded() bool {
	return s.Processed && s.LatestScanID != s.ScanID
}

// Summarize counts the findings of a repository after the scan scanID of it was processed.
func Summarize(scanID, repository string, state RepositoryState, findings []*Finding, now time.Time) ScanSummary {
	sum := ScanSummary{
		ScanID:       scanID,
		Processed:    true,
		Repository:   repository,
		LatestScanID: state.LastScanID,
		Counts:       make(map[Status]map[Severity]int),
	}
	for _, f := range findings {
		st := f.EffectiveStatus(now)
		if sum.Counts[st] == nil {
			sum.Counts[st] = make(map[Severity]int)
		}
		sum.Counts[st][f.Detection.Severity]++
	}
	return sum
}
