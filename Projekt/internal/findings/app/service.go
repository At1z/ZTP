// Package app implements the findings use cases.
package app

import (
	"context"
	"strings"
	"time"

	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
)

// Service runs the findings use cases.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService creates the findings use cases; now tells the current time.
func NewService(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// Now is the time the service treats as current, e.g. to tell an expired risk acceptance.
func (s *Service) Now() time.Time { return s.now() }

// IngestOutcome says what receiving a scan event did.
type IngestOutcome string

// Outcomes of receiving a scan event.
const (
	// IngestApplied: the scan changed the findings of its repository.
	IngestApplied IngestOutcome = "applied"
	// IngestDuplicate: the event was received before; nothing changed.
	IngestDuplicate IngestOutcome = "duplicate"
	// IngestSuperseded: a newer scan of the repository was already applied; nothing changed.
	IngestSuperseded IngestOutcome = "superseded"
)

// IngestScan applies a completed scan to the findings of its repository, in one transaction.
// Delivering the same event again changes nothing.
func (s *Service) IngestScan(ctx context.Context, scan domain.ScanResult) (IngestOutcome, error) {
	if err := scan.Validate(); err != nil {
		return "", err
	}

	var outcome IngestOutcome
	err := s.store.InTx(ctx, func(st Store) error {
		fresh, err := st.MarkEventProcessed(ctx, scan.EventID, scan.ScanID, scan.Repository)
		if err != nil {
			return err
		}
		if !fresh {
			outcome = IngestDuplicate
			return nil
		}

		if err := st.LockRepository(ctx, scan.Repository); err != nil {
			return err
		}
		state, err := st.RepositoryState(ctx, scan.Repository)
		if err != nil {
			return err
		}
		if state.Supersedes(scan) {
			outcome = IngestSuperseded
			return nil
		}

		existing, err := st.FindingsOfRepository(ctx, scan.Repository)
		if err != nil {
			return err
		}
		rec := domain.Reconcile(existing, scan, s.now())
		for _, f := range rec.New {
			if err := st.CreateFinding(ctx, f); err != nil {
				return err
			}
		}
		for _, f := range rec.Changed {
			if err := st.UpdateFinding(ctx, f); err != nil {
				return err
			}
		}

		outcome = IngestApplied
		return st.SaveRepositoryState(ctx, scan.Repository,
			domain.RepositoryState{LastScanID: scan.ScanID, LastScannedAt: scan.ScannedAt})
	})
	return outcome, err
}

// ScanSummary tells whether a scan was processed and counts the findings of its repository,
// for the quality gate. A scan not received yet is reported as not processed, not as missing:
// its event may still be on its way.
func (s *Service) ScanSummary(ctx context.Context, scanID string) (domain.ScanSummary, error) {
	if strings.TrimSpace(scanID) == "" {
		return domain.ScanSummary{}, apperr.Invalid("scan id is required")
	}
	repository, processed, err := s.store.ScanRepository(ctx, scanID)
	if err != nil || !processed {
		return domain.ScanSummary{ScanID: scanID}, err
	}
	// Findings are read before the repository state: a scan is applied in one transaction
	// that also saves the state, so if the state still names this scan, no newer scan
	// was applied before the findings were read either. Otherwise the summary is superseded.
	findings, err := s.store.ListFindings(ctx, Filter{Repository: repository})
	if err != nil {
		return domain.ScanSummary{}, err
	}
	state, err := s.store.RepositoryState(ctx, repository)
	if err != nil {
		return domain.ScanSummary{}, err
	}
	return domain.Summarize(scanID, repository, state, findings, s.now()), nil
}

// Finding returns one finding.
func (s *Service) Finding(ctx context.Context, id int64) (*domain.Finding, error) {
	return s.store.Finding(ctx, id)
}

// ListFindings returns findings matching the filter and, when status is set,
// having that effective status (an expired risk acceptance counts as open).
func (s *Service) ListFindings(ctx context.Context, filter Filter, status domain.Status) ([]*domain.Finding, error) {
	all, err := s.store.ListFindings(ctx, filter)
	if err != nil || status == "" {
		return all, err
	}
	now := s.now()
	matching := make([]*domain.Finding, 0, len(all))
	for _, f := range all {
		if f.EffectiveStatus(now) == status {
			matching = append(matching, f)
		}
	}
	return matching, nil
}

// Triage changes the status of a finding by an analyst's decision.
func (s *Service) Triage(ctx context.Context, id int64, t domain.Triage) (*domain.Finding, error) {
	f, err := s.store.Finding(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := f.Triage(t, s.now()); err != nil {
		return nil, err
	}
	if err := s.store.UpdateFinding(ctx, f); err != nil {
		return nil, err
	}
	return f, nil
}
