// Package app implements the policy use cases.
package app

import (
	"context"
	"strings"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/policy/domain"
)

// Findings tells what the findings module knows about a scan.
// When findings cannot answer, it returns apperr.Unavailable.
type Findings interface {
	ScanState(ctx context.Context, scanID string) (domain.ScanState, error)
}

// Service runs the quality gate.
type Service struct {
	findings   Findings
	thresholds domain.Thresholds
}

// NewService creates the quality gate with the configured thresholds.
func NewService(findings Findings, thresholds domain.Thresholds) *Service {
	return &Service{findings: findings, thresholds: thresholds}
}

// Gate decides whether CI may go on after the scan scanID.
func (s *Service) Gate(ctx context.Context, scanID string) (domain.Gate, error) {
	if strings.TrimSpace(scanID) == "" {
		return domain.Gate{}, apperr.Invalid("scan id is required")
	}
	state, err := s.findings.ScanState(ctx, scanID)
	if err != nil {
		return domain.Gate{}, err
	}
	return s.thresholds.Evaluate(state), nil
}
