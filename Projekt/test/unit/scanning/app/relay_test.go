package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"iacscanner/internal/scanning/app"
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// outbox is an in-memory app.Store holding only the outbox; the relay needs nothing else.
type outbox struct {
	app.Store // other methods are not used by the relay and panic if called
	pending   []app.OutboxEvent
	delivered []string
	rejected  []string
	retries   map[string]time.Time

	claimedUntil time.Time
}

func newOutbox(events ...app.OutboxEvent) *outbox {
	return &outbox{pending: events, retries: map[string]time.Time{}}
}

func (o *outbox) ClaimPendingEvents(_ context.Context, _, until time.Time, limit int) ([]app.OutboxEvent, error) {
	o.claimedUntil = until
	return o.pending[:min(limit, len(o.pending))], nil
}

func (o *outbox) MarkDelivered(_ context.Context, id string, _ time.Time) error {
	o.delivered = append(o.delivered, id)
	return nil
}

func (o *outbox) MarkRejected(_ context.Context, id, _ string, _ time.Time) error {
	o.rejected = append(o.rejected, id)
	return nil
}

func (o *outbox) ScheduleRetry(_ context.Context, id, _ string, next time.Time) error {
	o.retries[id] = next
	return nil
}

// publisher answers each event with the error stored for its id; nil means accepted.
type publisher map[string]error

func (p publisher) Publish(_ context.Context, ev app.OutboxEvent) error { return p[ev.ID] }

func deliver(t *testing.T, store *outbox, pub publisher) {
	t.Helper()
	n, err := app.NewRelay(store, pub, func() time.Time { return now }).DeliverPending(context.Background())
	if err != nil {
		t.Fatalf("DeliverPending() = %v", err)
	}
	if n != len(store.pending) {
		t.Errorf("tried %d events, want %d", n, len(store.pending))
	}
}

func TestAcceptedEventIsMarkedDelivered(t *testing.T) {
	store := newOutbox(app.OutboxEvent{ID: "e1"})

	deliver(t, store, publisher{})

	if len(store.delivered) != 1 || store.delivered[0] != "e1" || len(store.retries) != 0 {
		t.Errorf("delivered %v, retries %v; want e1 delivered", store.delivered, store.retries)
	}
}

func TestRejectedEventIsNotRetried(t *testing.T) {
	store := newOutbox(app.OutboxEvent{ID: "e1"})

	deliver(t, store, publisher{"e1": fmt.Errorf("%w: bad event", app.ErrEventRejected)})

	if len(store.rejected) != 1 || len(store.delivered) != 0 || len(store.retries) != 0 {
		t.Errorf("rejected %v, delivered %v, retries %v; want e1 rejected only",
			store.rejected, store.delivered, store.retries)
	}
}

func TestFailedDeliveryIsRetriedLater(t *testing.T) {
	store := newOutbox(app.OutboxEvent{ID: "e1", Attempts: 2})

	deliver(t, store, publisher{"e1": errors.New("connection refused")})

	// Third failure: wait 4 s.
	if next, ok := store.retries["e1"]; !ok || !next.Equal(now.Add(4*time.Second)) {
		t.Errorf("retry at %v, want %v", next, now.Add(4*time.Second))
	}
	if len(store.delivered) != 0 || len(store.rejected) != 0 {
		t.Errorf("delivered %v, rejected %v; want neither", store.delivered, store.rejected)
	}
}

func TestOneFailedEventDoesNotStopOthers(t *testing.T) {
	store := newOutbox(app.OutboxEvent{ID: "e1"}, app.OutboxEvent{ID: "e2"})

	deliver(t, store, publisher{"e1": errors.New("timeout")})

	if len(store.delivered) != 1 || store.delivered[0] != "e2" {
		t.Errorf("delivered %v, want [e2]", store.delivered)
	}
}

func TestRelayClaimsEventsForTheLease(t *testing.T) {
	store := newOutbox(app.OutboxEvent{ID: "e1"})

	deliver(t, store, publisher{})

	if !store.claimedUntil.Equal(now.Add(app.ClaimLease)) {
		t.Errorf("claimed until %v, want %v", store.claimedUntil, now.Add(app.ClaimLease))
	}
}

func TestRetryDelayDoublesUpToOneMinute(t *testing.T) {
	for failures, want := range map[int]time.Duration{
		1: time.Second, 2: 2 * time.Second, 3: 4 * time.Second, 6: 32 * time.Second,
		7: time.Minute, 50: time.Minute,
	} {
		if got := app.RetryDelay(failures); got != want {
			t.Errorf("RetryDelay(%d) = %v, want %v", failures, got, want)
		}
	}
}
