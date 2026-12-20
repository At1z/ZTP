package app_test

import (
	"context"
	"errors"
	"testing"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/policy/app"
	"iacscanner/internal/policy/domain"
)

type fakeFindings struct {
	state domain.ScanState
	err   error
	asked []string
}

func (f *fakeFindings) ScanState(_ context.Context, scanID string) (domain.ScanState, error) {
	f.asked = append(f.asked, scanID)
	f.state.ScanID = scanID
	return f.state, f.err
}

func TestGateEvaluatesWhatFindingsKnows(t *testing.T) {
	findings := &fakeFindings{state: domain.ScanState{Processed: true, Repository: "acme/infra", Open: domain.SeverityCounts{High: 1}}}
	svc := app.NewService(findings, domain.Thresholds{})

	g, err := svc.Gate(context.Background(), "s1")

	if err != nil || g.Verdict != domain.VerdictFail || g.ScanID != "s1" {
		t.Errorf("Gate() = %+v, %v; want FAIL for s1", g, err)
	}
}

func TestGateWithoutScanIDIsInvalid(t *testing.T) {
	findings := &fakeFindings{}
	svc := app.NewService(findings, domain.Thresholds{})

	_, err := svc.Gate(context.Background(), " ")

	if !errors.Is(err, apperr.ErrInvalid) || len(findings.asked) != 0 {
		t.Errorf("error = %v, findings asked %v; want invalid without asking", err, findings.asked)
	}
}

func TestGateIsUnavailableWhenFindingsIs(t *testing.T) {
	svc := app.NewService(&fakeFindings{err: apperr.Unavailable("findings is down")}, domain.Thresholds{})

	_, err := svc.Gate(context.Background(), "s1")

	if !errors.Is(err, apperr.ErrUnavailable) {
		t.Errorf("error = %v, want unavailable", err)
	}
}
