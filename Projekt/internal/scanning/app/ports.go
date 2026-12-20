// Package app holds the scanning use cases and the ports they depend on.
package app

import (
	"context"
	"errors"
	"time"

	"iacscanner/internal/scanning/domain"
)

// Parser reads the resources of one IaC format. A new format, e.g. Kubernetes YAML,
// is a new Parser; rules and use cases stay unchanged.
type Parser interface {
	// Supports reports whether the parser reads the file with this path.
	Supports(path string) bool
	// Parse reads the resources of one file. Malformed content is an apperr.Invalid error.
	Parse(path string, content []byte) ([]domain.Resource, error)
}

// OutboxEvent is an event waiting in the outbox to be delivered to another module.
type OutboxEvent struct {
	ID        string
	Type      string
	Payload   []byte    // JSON
	CreatedAt time.Time // by the service clock; the event is due for delivery from then
	Attempts  int       // failed deliveries so far
}

// Store persists scans and the outbox. A missing scan is reported as apperr.NotFound.
type Store interface {
	// InTx runs fn in one transaction.
	InTx(ctx context.Context, fn func(Store) error) error

	// ClaimIdempotencyKey records the key for a new scan and returns true. When the key is
	// already used it returns the stored record and false; a concurrent claim of the same key
	// waits until the first transaction ends.
	ClaimIdempotencyKey(ctx context.Context, key domain.IdempotencyKey, rec domain.IdempotencyRecord) (domain.IdempotencyRecord, bool, error)
	SaveScan(ctx context.Context, scan domain.Scan) error
	Scan(ctx context.Context, id string) (domain.Scan, error)

	AddToOutbox(ctx context.Context, ev OutboxEvent) error
	// ClaimPendingEvents returns up to limit events due for delivery at now, oldest first,
	// and moves their next attempt to until, so no other relay takes them meanwhile.
	// A relay that dies before marking a claimed event leaves it to be delivered again after until.
	ClaimPendingEvents(ctx context.Context, now, until time.Time, limit int) ([]OutboxEvent, error)
	MarkDelivered(ctx context.Context, id string, at time.Time) error
	// MarkRejected stops delivering an event the receiver will never accept.
	MarkRejected(ctx context.Context, id, reason string, at time.Time) error
	// ScheduleRetry records a failed delivery and when to try again.
	ScheduleRetry(ctx context.Context, id, reason string, next time.Time) error
}

// ErrEventRejected is returned by a Publisher when the receiver refuses the event for good,
// e.g. it is malformed: sending it again cannot help.
var ErrEventRejected = errors.New("event rejected by the receiver")

// Publisher delivers an event to the module that consumes it.
// Any error other than ErrEventRejected means "try again later".
type Publisher interface {
	Publish(ctx context.Context, ev OutboxEvent) error
}
