package app

import (
	"context"

	"iacscanner/internal/findings/domain"
)

// Filter narrows a list of findings; empty fields match everything.
type Filter struct {
	Repository string
	Severity   domain.Severity
}

// Store persists findings and the scans applied to them.
// A missing finding is reported as apperr.NotFound.
type Store interface {
	// InTx runs fn in one transaction.
	InTx(ctx context.Context, fn func(Store) error) error

	Finding(ctx context.Context, id int64) (*domain.Finding, error)
	ListFindings(ctx context.Context, filter Filter) ([]*domain.Finding, error)
	// CreateFinding saves a new finding and sets its ID.
	CreateFinding(ctx context.Context, f *domain.Finding) error
	// UpdateFinding saves the finding only if the stored row still has f.StoredVersion();
	// otherwise it returns domain.ErrStaleVersion.
	UpdateFinding(ctx context.Context, f *domain.Finding) error

	// MarkEventProcessed records an event; it returns false when the event was already recorded.
	MarkEventProcessed(ctx context.Context, eventID, scanID, repository string) (bool, error)
	// ScanRepository returns the repository of a processed scan; false when the scan was not received.
	ScanRepository(ctx context.Context, scanID string) (string, bool, error)
	// LockRepository serializes scans of one repository until the transaction ends.
	LockRepository(ctx context.Context, repository string) error
	// FindingsOfRepository returns all findings of the repository, locked until the transaction ends.
	FindingsOfRepository(ctx context.Context, repository string) ([]*domain.Finding, error)
	// RepositoryState returns the state of a repository; the zero value when it was never scanned.
	RepositoryState(ctx context.Context, repository string) (domain.RepositoryState, error)
	SaveRepositoryState(ctx context.Context, repository string, state domain.RepositoryState) error
}
