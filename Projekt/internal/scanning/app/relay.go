package app

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Relay delivers outbox events at least once: an event stays in the outbox until the
// receiver accepts it, so a crash or an unavailable receiver only delays it.
type Relay struct {
	store     Store
	publisher Publisher
	now       func() time.Time
	batchSize int
}

// NewRelay creates a relay delivering events from store through publisher.
func NewRelay(store Store, publisher Publisher, now func() time.Time) *Relay {
	return &Relay{store: store, publisher: publisher, now: now, batchSize: 20}
}

// Retry delays grow with every failed delivery, up to maxRetryDelay.
const (
	firstRetryDelay = time.Second
	maxRetryDelay   = time.Minute
)

// RetryDelay is how long to wait after the given number of failed deliveries (1, 2, 4... seconds).
func RetryDelay(failures int) time.Duration {
	delay := firstRetryDelay
	for i := 1; i < failures && delay < maxRetryDelay; i++ {
		delay *= 2
	}
	return min(delay, maxRetryDelay)
}

// Run delivers pending events every interval until ctx is canceled.
func (r *Relay) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		for {
			n, err := r.DeliverPending(ctx)
			if err != nil {
				slog.Error("outbox relay", "err", err)
			}
			if err != nil || n < r.batchSize {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// DeliverPending tries once to deliver a batch of due events and returns how many it tried.
// Several relays may run at once: each takes different events.
func (r *Relay) DeliverPending(ctx context.Context) (int, error) {
	var tried int
	err := r.store.InTx(ctx, func(st Store) error {
		events, err := st.PendingEvents(ctx, r.now(), r.batchSize)
		if err != nil {
			return err
		}
		tried = len(events)
		for _, ev := range events {
			if err := r.deliver(ctx, st, ev); err != nil {
				return err
			}
		}
		return nil
	})
	return tried, err
}

func (r *Relay) deliver(ctx context.Context, st Store, ev OutboxEvent) error {
	err := r.publisher.Publish(ctx, ev)
	now := r.now()
	switch {
	case err == nil:
		return st.MarkDelivered(ctx, ev.ID, now)
	case errors.Is(err, ErrEventRejected):
		slog.Error("outbox event rejected", "event_id", ev.ID, "err", err)
		return st.MarkRejected(ctx, ev.ID, err.Error(), now)
	default:
		slog.Warn("outbox delivery failed, will retry", "event_id", ev.ID, "attempt", ev.Attempts+1, "err", err)
		return st.ScheduleRetry(ctx, ev.ID, err.Error(), now.Add(RetryDelay(ev.Attempts+1)))
	}
}
