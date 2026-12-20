package app

import (
	"context"
	"time"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/scanning/domain"
)

// Service runs the scanning use cases.
type Service struct {
	store   Store
	parsers []Parser
	rules   []domain.Rule
	now     func() time.Time
	newID   func() string
}

// NewService creates the scanning use cases. newID returns a new unique id for scans and events.
func NewService(store Store, parsers []Parser, rules []domain.Rule, now func() time.Time, newID func() string) *Service {
	return &Service{store: store, parsers: parsers, rules: rules, now: now, newID: newID}
}

// StartedScan is the result of a scan request.
type StartedScan struct {
	Scan domain.Scan
	// Replayed: the key was used before for the same request; this is the scan it started then.
	Replayed bool
}

// StartScan scans a whole repository. In one transaction it saves the scan, the idempotency key
// and a ScanCompleted event in the outbox, so the event is never lost and a retried request
// returns the first scan instead of starting a new one.
func (s *Service) StartScan(ctx context.Context, key domain.IdempotencyKey, req domain.ScanRequest) (StartedScan, error) {
	if err := req.Validate(); err != nil {
		return StartedScan{}, err
	}
	resources, err := s.parse(req.Files)
	if err != nil {
		return StartedScan{}, err
	}
	scan := domain.NewScan(s.newID(), req.Repository, len(req.Files), resources, s.rules, s.now())
	event, err := scanCompletedEvent(s.newID(), scan)
	if err != nil {
		return StartedScan{}, err
	}

	var started StartedScan
	err = s.store.InTx(ctx, func(st Store) error {
		rec, fresh, err := st.ClaimIdempotencyKey(ctx, key,
			domain.IdempotencyRecord{RequestHash: req.Hash(), ScanID: scan.ID})
		if err != nil {
			return err
		}
		if !fresh {
			scanID, err := rec.Replay(req)
			if err != nil {
				return err
			}
			first, err := st.Scan(ctx, scanID)
			started = StartedScan{Scan: first, Replayed: true}
			return err
		}

		if err := st.SaveScan(ctx, scan); err != nil {
			return err
		}
		started = StartedScan{Scan: scan}
		return st.AddToOutbox(ctx, event)
	})
	return started, err
}

// Scan returns one scan with its violations.
func (s *Service) Scan(ctx context.Context, id string) (domain.Scan, error) {
	return s.store.Scan(ctx, id)
}

// parse reads the resources of every file. A file no parser supports is rejected:
// silently skipping it would hide its problems.
func (s *Service) parse(files []domain.SourceFile) ([]domain.Resource, error) {
	var resources []domain.Resource
	for _, f := range files {
		p, ok := s.parserFor(f.Path)
		if !ok {
			return nil, apperr.Invalid("unsupported file type: " + f.Path)
		}
		found, err := p.Parse(f.Path, []byte(f.Content))
		if err != nil {
			return nil, err
		}
		resources = append(resources, found...)
	}
	return resources, nil
}

func (s *Service) parserFor(path string) (Parser, bool) {
	for _, p := range s.parsers {
		if p.Supports(path) {
			return p, true
		}
	}
	return nil, false
}
