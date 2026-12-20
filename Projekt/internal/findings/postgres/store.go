// Package postgres stores the findings model in the "findings" PostgreSQL schema.
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
	platformdb "iacscanner/internal/platform/postgres"
)

// Schema is the PostgreSQL schema owned by the findings module.
const Schema = "findings"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the findings schema migrations.
func Migrations() fs.FS { return platformdb.EmbeddedMigrations(migrationFiles) }

// repositoryLockSpace separates repository locks from advisory locks of other modules.
const repositoryLockSpace = 7_201_002

const findingColumns = `id, repository, fingerprint, rule_id, severity, file, resource, message,
	status, risk_reason, risk_until, risk_accepted_by, risk_accepted_at, first_seen, last_seen, version`

// Store implements app.Store on PostgreSQL.
type Store struct {
	db platformdb.DB
}

// NewStore creates a store using pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{db: platformdb.NewDB(pool)}
}

// InTx runs fn in a transaction. Nested calls reuse the transaction.
func (s *Store) InTx(ctx context.Context, fn func(app.Store) error) error {
	return s.db.InTx(ctx, func(tx platformdb.DB) error {
		return fn(&Store{db: tx})
	})
}

// Finding loads one finding.
func (s *Store) Finding(ctx context.Context, id int64) (*domain.Finding, error) {
	rows, err := s.db.Query(ctx, `SELECT `+findingColumns+` FROM findings.findings WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	f, err := pgx.CollectExactlyOneRow(rows, scanFinding)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("finding not found")
	}
	return f, err
}

// ListFindings returns findings matching the filter, ordered by id.
func (s *Store) ListFindings(ctx context.Context, filter app.Filter) ([]*domain.Finding, error) {
	rows, err := s.db.Query(ctx, `SELECT `+findingColumns+` FROM findings.findings
		WHERE ($1 = '' OR repository = $1) AND ($2 = '' OR severity = $2)
		ORDER BY id`, filter.Repository, string(filter.Severity))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanFinding)
}

// FindingsOfRepository returns all findings of a repository, locked until the transaction ends.
func (s *Store) FindingsOfRepository(ctx context.Context, repository string) ([]*domain.Finding, error) {
	rows, err := s.db.Query(ctx, `SELECT `+findingColumns+` FROM findings.findings
		WHERE repository = $1 ORDER BY id FOR UPDATE`, repository)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanFinding)
}

// CreateFinding saves a new finding and sets its ID.
func (s *Store) CreateFinding(ctx context.Context, f *domain.Finding) error {
	st := f.State()
	risk := acceptanceColumns(st.Acceptance)
	return s.db.QueryRow(ctx, `
		INSERT INTO findings.findings (repository, fingerprint, rule_id, severity, file, resource, message,
			status, risk_reason, risk_until, risk_accepted_by, risk_accepted_at, first_seen, last_seen, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING id`,
		f.Repository, f.Fingerprint, f.Detection.RuleID, string(f.Detection.Severity), f.Detection.File,
		f.Detection.Resource, f.Detection.Message, string(st.Status), risk.reason, risk.until, risk.by, risk.at,
		f.FirstSeen, st.LastSeen, st.Version,
	).Scan(&f.ID)
}

// UpdateFinding saves the state of a finding if nobody changed it since it was loaded.
// last_seen never moves back: a scan changes it without raising the version, so a triage loaded
// before that scan still matches the version and would otherwise write the older time back.
func (s *Store) UpdateFinding(ctx context.Context, f *domain.Finding) error {
	st := f.State()
	risk := acceptanceColumns(st.Acceptance)
	tag, err := s.db.Exec(ctx, `
		UPDATE findings.findings
		SET status = $1, risk_reason = $2, risk_until = $3, risk_accepted_by = $4, risk_accepted_at = $5,
		    last_seen = GREATEST(last_seen, $6), version = $7
		WHERE id = $8 AND version = $9`,
		string(st.Status), risk.reason, risk.until, risk.by, risk.at, st.LastSeen, st.Version,
		f.ID, f.StoredVersion())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrStaleVersion
	}
	return nil
}

// MarkEventProcessed records an event; it returns false when it was already recorded.
// A concurrent delivery of the same event waits here until the first one commits.
func (s *Store) MarkEventProcessed(ctx context.Context, eventID, scanID, repository string) (bool, error) {
	tag, err := s.db.Exec(ctx, `
		INSERT INTO findings.processed_events (event_id, scan_id, repository) VALUES ($1, $2, $3)
		ON CONFLICT (event_id) DO NOTHING`, eventID, scanID, repository)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ScanRepository returns the repository of a processed scan.
func (s *Store) ScanRepository(ctx context.Context, scanID string) (string, bool, error) {
	var repository string
	err := s.db.QueryRow(ctx, `
		SELECT repository FROM findings.processed_events WHERE scan_id = $1 LIMIT 1`, scanID).Scan(&repository)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return repository, err == nil, err
}

// LockRepository takes a transaction-scoped advisory lock on the repository.
func (s *Store) LockRepository(ctx context.Context, repository string) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, repositoryLockSpace, repository)
	return err
}

// RepositoryState returns the latest applied scan of a repository, or the zero value.
func (s *Store) RepositoryState(ctx context.Context, repository string) (domain.RepositoryState, error) {
	var st domain.RepositoryState
	err := s.db.QueryRow(ctx, `
		SELECT last_scan_id, last_scanned_at FROM findings.repo_scan_state WHERE repository = $1`,
		repository).Scan(&st.LastScanID, &st.LastScannedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RepositoryState{}, nil
	}
	return st, err
}

// SaveRepositoryState remembers the latest applied scan of a repository.
func (s *Store) SaveRepositoryState(ctx context.Context, repository string, state domain.RepositoryState) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO findings.repo_scan_state (repository, last_scan_id, last_scanned_at) VALUES ($1, $2, $3)
		ON CONFLICT (repository) DO UPDATE
		SET last_scan_id = EXCLUDED.last_scan_id, last_scanned_at = EXCLUDED.last_scanned_at, updated_at = now()`,
		repository, state.LastScanID, state.LastScannedAt)
	return err
}

type riskColumns struct {
	reason *string
	until  *time.Time
	by     *int64
	at     *time.Time
}

func acceptanceColumns(a *domain.RiskAcceptance) riskColumns {
	if a == nil {
		return riskColumns{}
	}
	return riskColumns{reason: &a.Reason, until: &a.Until, by: &a.AcceptedBy, at: &a.AcceptedAt}
}

func scanFinding(row pgx.CollectableRow) (*domain.Finding, error) {
	var (
		f        domain.Finding
		st       domain.State
		severity string
		status   string
		risk     riskColumns
	)
	err := row.Scan(&f.ID, &f.Repository, &f.Fingerprint, &f.Detection.RuleID, &severity, &f.Detection.File,
		&f.Detection.Resource, &f.Detection.Message, &status, &risk.reason, &risk.until, &risk.by, &risk.at,
		&f.FirstSeen, &st.LastSeen, &st.Version)
	if err != nil {
		return nil, err
	}
	f.Detection.Severity = domain.Severity(severity)
	st.Status = domain.Status(status)
	if risk.reason != nil {
		st.Acceptance = &domain.RiskAcceptance{Reason: *risk.reason, Until: *risk.until, AcceptedBy: *risk.by, AcceptedAt: *risk.at}
	}
	return domain.Restore(f, st), nil
}
