package domain

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"iacscanner/internal/platform/apperr"
)

// SourceFile is one IaC file of the scanned repository.
type SourceFile struct {
	Path    string
	Content string
}

// ScanRequest asks to scan a whole repository: it carries all of its IaC files,
// because findings resolves whatever a full scan does not report.
type ScanRequest struct {
	Repository string
	Files      []SourceFile
}

// Validate checks that the request names the repository and has at least one file, each with a unique path.
func (r ScanRequest) Validate() error {
	if strings.TrimSpace(r.Repository) == "" {
		return apperr.Invalid("repository is required")
	}
	if len(r.Files) == 0 {
		return apperr.Invalid("at least one file is required")
	}
	seen := make(map[string]bool, len(r.Files))
	for _, f := range r.Files {
		if strings.TrimSpace(f.Path) == "" {
			return apperr.Invalid("every file needs a path")
		}
		if seen[f.Path] {
			return apperr.Invalid("file " + f.Path + " is sent more than once")
		}
		seen[f.Path] = true
	}
	return nil
}

// Hash identifies the request content; the order of files does not matter.
func (r ScanRequest) Hash() string {
	files := slices.Clone(r.Files)
	slices.SortFunc(files, func(a, b SourceFile) int { return cmp.Compare(a.Path, b.Path) })

	h := sha256.New()
	write := func(s string) { h.Write([]byte(strconv.Itoa(len(s)) + ":" + s)) } // length prefix: no ambiguity
	write(r.Repository)
	for _, f := range files {
		write(f.Path)
		write(f.Content)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Scan is a completed full scan of one repository.
type Scan struct {
	ID         string
	Repository string
	ScannedAt  time.Time
	Files      int
	Resources  int
	Violations []Violation // ordered by file, line, rule
}

// NewScan runs every rule on every resource of the repository.
// The same resources always give the same violations in the same order.
func NewScan(id, repository string, files int, resources []Resource, rules []Rule, at time.Time) Scan {
	var violations []Violation
	for _, r := range resources {
		for _, rule := range rules {
			violations = append(violations, rule.Check(r)...)
		}
	}
	slices.SortStableFunc(violations, func(a, b Violation) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.RuleID, b.RuleID))
	})
	return Scan{
		ID:         id,
		Repository: repository,
		ScannedAt:  at,
		Files:      files,
		Resources:  len(resources),
		Violations: violations,
	}
}
