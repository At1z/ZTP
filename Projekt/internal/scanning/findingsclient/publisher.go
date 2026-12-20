// Package findingsclient delivers scanning events to the findings module over REST.
package findingsclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"iacscanner/internal/scanning/app"
)

// Publisher posts events to findings at POST /internal/events.
type Publisher struct {
	url    string
	client *http.Client
}

var _ app.Publisher = (*Publisher)(nil)

// NewPublisher creates a publisher for the findings module at baseURL, e.g. http://findings:8080.
func NewPublisher(baseURL string) *Publisher {
	return &Publisher{
		url:    baseURL + "/internal/events",
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Publish delivers one event. findings answers 200 also for an event it already has,
// so any 200 ends the delivery; 400 means the event can never be accepted.
func (p *Publisher) Publish(ctx context.Context, ev app.OutboxEvent) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(ev.Payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusBadRequest:
		return fmt.Errorf("%w: %s", app.ErrEventRejected, bytes.TrimSpace(body))
	default:
		return fmt.Errorf("findings answered %d: %s", resp.StatusCode, bytes.TrimSpace(body))
	}
}
