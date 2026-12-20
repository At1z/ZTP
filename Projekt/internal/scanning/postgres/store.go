// Package postgres stores scans and the outbox in the "scanning" PostgreSQL schema.
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"iacscanner/internal/platform/apperr"
	platformdb "iacscanner/internal/platform/postgres"
	"iacscanner/internal/scanning/app"
	"iacscanner/internal/scanning/domain"
)

// Schema is the PostgreSQL schema owned by the scanning module.
const Schema = "scanning"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the scanning schema migrations.
func Migrations() fs.FS { return platformdb.EmbeddedMigrations(migrationFiles) }

// Store implements app.Store on PostgreSQL.
type Store struct {
	db platformdb.DB
}

var _ app.Store = (*Store)(nil)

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

// ClaimIdempotencyKey records the key, or returns the record of a key used before.
func (s *Store) ClaimIdempotencyKey(ctx context.Context, key domain.IdempotencyKey, rec domain.IdempotencyRecord) (domain.IdempotencyRecord, bool, error) {
	tag, err := s.db.Exec(ctx, `
		INSERT INTO scanning.idempotency_keys (user_id, key, request_hash, scan_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, key) DO NOTHING`,
		key.UserID, key.Key, rec.RequestHash, rec.ScanID)
	if err != nil {
		return domain.IdempotencyRecord{}, false, err
	}
	if tag.RowsAffected() == 1 {
		return rec, true, nil
	}

	var stored domain.IdempotencyRecord
	err = s.db.QueryRow(ctx, `
		SELECT request_hash, scan_id::text FROM scanning.idempotency_keys WHERE user_id = $1 AND key = $2`,
		key.UserID, key.Key).Scan(&stored.RequestHash, &stored.ScanID)
	return stored, false, err
}

// SaveScan saves a scan with its violations.
func (s *Store) SaveScan(ctx context.Context, scan domain.Scan) error {
	b := &pgx.Batch{}
	b.Queue(`INSERT INTO scanning.scans (id, repository, scanned_at, file_count, resource_count)
		VALUES ($1, $2, $3, $4, $5)`,
		scan.ID, scan.Repository, scan.ScannedAt, scan.Files, scan.Resources)
	for i, v := range scan.Violations {
		b.Queue(`INSERT INTO scanning.violations (scan_id, position, rule_id, severity, file, line, resource, message)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			scan.ID, i, v.RuleID, string(v.Severity), v.File, v.Line, v.Resource, v.Message)
	}
	return s.db.SendBatch(ctx, b).Close()
}

// Scan loads a scan with its violations.
func (s *Store) Scan(ctx context.Context, id string) (domain.Scan, error) {
	scan := domain.Scan{ID: id}
	err := s.db.QueryRow(ctx, `
		SELECT repository, scanned_at, file_count, resource_count FROM scanning.scans WHERE id = $1`, id).
		Scan(&scan.Repository, &scan.ScannedAt, &scan.Files, &scan.Resources)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Scan{}, apperr.NotFound("scan not found")
	}
	if err != nil {
		return domain.Scan{}, err
	}

	rows, err := s.db.Query(ctx, `
		SELECT rule_id, severity, file, line, resource, message
		FROM scanning.violations WHERE scan_id = $1 ORDER BY position`, id)
	if err != nil {
		return domain.Scan{}, err
	}
	scan.Violations, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Violation, error) {
		var v domain.Violation
		var severity string
		err := row.Scan(&v.RuleID, &severity, &v.File, &v.Line, &v.Resource, &v.Message)
		v.Severity = domain.Severity(severity)
		return v, err
	})
	return scan, err
}

// AddToOutbox saves an event for the relay, due at once. Times come from the service clock,
// the same one the relay compares them with, not from the database clock.
func (s *Store) AddToOutbox(ctx context.Context, ev app.OutboxEvent) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO scanning.outbox (id, type, payload, created_at, next_attempt_at) VALUES ($1, $2, $3, $4, $4)`,
		ev.ID, ev.Type, ev.Payload, ev.CreatedAt)
	return err
}

// ClaimPendingEvents takes due events, oldest first, in one statement. Rows another relay
// is claiming at the same moment are skipped.
func (s *Store) ClaimPendingEvents(ctx context.Context, now, until time.Time, limit int) ([]app.OutboxEvent, error) {
	rows, err := s.db.Query(ctx, `
		WITH due AS (
			SELECT id FROM scanning.outbox
			WHERE delivered_at IS NULL AND rejected_at IS NULL AND next_attempt_at <= $1
			ORDER BY next_attempt_at, created_at
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE scanning.outbox o SET next_attempt_at = $2
			FROM due WHERE o.id = due.id
			RETURNING o.id, o.type, o.payload, o.attempts, o.created_at
		)
		SELECT id::text, type, payload, attempts FROM claimed ORDER BY created_at`, now, until, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.OutboxEvent, error) {
		var ev app.OutboxEvent
		err := row.Scan(&ev.ID, &ev.Type, &ev.Payload, &ev.Attempts)
		return ev, err
	})
}

// MarkDelivered ends delivery of an accepted event.
func (s *Store) MarkDelivered(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE scanning.outbox SET delivered_at = $2 WHERE id = $1`, id, at)
	return err
}

// MarkRejected ends delivery of an event the receiver refused for good.
func (s *Store) MarkRejected(ctx context.Context, id, reason string, at time.Time) error {
	_, err := s.db.Exec(ctx, `
		UPDATE scanning.outbox SET rejected_at = $2, last_error = $3, attempts = attempts + 1 WHERE id = $1`,
		id, at, reason)
	return err
}

// ScheduleRetry records a failed delivery.
func (s *Store) ScheduleRetry(ctx context.Context, id, reason string, next time.Time) error {
	_, err := s.db.Exec(ctx, `
		UPDATE scanning.outbox SET attempts = attempts + 1, last_error = $2, next_attempt_at = $3 WHERE id = $1`,
		id, reason, next)
	return err
}
