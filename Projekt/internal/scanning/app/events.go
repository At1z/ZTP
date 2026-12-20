package app

import (
	"encoding/json"
	"fmt"
	"time"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/scanning/domain"
)

// EventScanCompleted is the type of the event sent to findings after every scan.
const EventScanCompleted = "ScanCompleted"

// MaxEventBytes is the largest event findings accepts on POST /internal/events (its contract, 32 MiB).
// A scan whose event is larger is refused before it is saved: the relay could never deliver it.
const MaxEventBytes = 32 << 20

// The ScanCompleted contract, as findings receives it on POST /internal/events.
type scanCompletedPayload struct {
	EventID    string             `json:"event_id"`
	Type       string             `json:"type"`
	ScanID     string             `json:"scan_id"`
	Repository string             `json:"repository"`
	ScannedAt  time.Time          `json:"scanned_at"`
	Violations []violationPayload `json:"violations"`
}

type violationPayload struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Resource string `json:"resource"`
	Message  string `json:"message"`
}

func scanCompletedEvent(id string, scan domain.Scan) (OutboxEvent, error) {
	p := scanCompletedPayload{
		EventID:    id,
		Type:       EventScanCompleted,
		ScanID:     scan.ID,
		Repository: scan.Repository,
		ScannedAt:  scan.ScannedAt,
		Violations: make([]violationPayload, 0, len(scan.Violations)),
	}
	for _, v := range scan.Violations {
		p.Violations = append(p.Violations, violationPayload{
			RuleID:   v.RuleID,
			Severity: string(v.Severity),
			File:     v.File,
			Resource: v.Resource,
			Message:  v.Message,
		})
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return OutboxEvent{}, err
	}
	if len(payload) > MaxEventBytes {
		return OutboxEvent{}, apperr.Invalid(fmt.Sprintf(
			"the scan found %d violations, too many to deliver to findings; scan smaller parts of the repository",
			len(scan.Violations)))
	}
	return OutboxEvent{ID: id, Type: EventScanCompleted, Payload: payload, CreatedAt: scan.ScannedAt}, nil
}
