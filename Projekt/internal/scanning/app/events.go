package app

import (
	"encoding/json"
	"time"

	"iacscanner/internal/scanning/domain"
)

// EventScanCompleted is the type of the event sent to findings after every scan.
const EventScanCompleted = "ScanCompleted"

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
	return OutboxEvent{ID: id, Type: EventScanCompleted, Payload: payload, CreatedAt: scan.ScannedAt}, nil
}
