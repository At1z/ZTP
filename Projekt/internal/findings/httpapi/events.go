package httpapi

import (
	"net/http"
	"time"

	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
)

// eventScanCompleted is the only event type findings receives.
const eventScanCompleted = "ScanCompleted"

type violationEvent struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Resource string `json:"resource"`
	Message  string `json:"message"`
}

type scanCompletedEvent struct {
	EventID    string           `json:"event_id"`
	Type       string           `json:"type"`
	ScanID     string           `json:"scan_id"`
	Repository string           `json:"repository"`
	ScannedAt  time.Time        `json:"scanned_at"`
	Violations []violationEvent `json:"violations"`
}

type eventResponse struct {
	Outcome string `json:"outcome"`
}

// receiveEvent applies a ScanCompleted event. It answers 200 also for a redelivered event,
// so the sender can stop retrying it.
func (h *handler) receiveEvent(w http.ResponseWriter, r *http.Request) {
	var ev scanCompletedEvent
	if err := httpjson.Decode(w, r, &ev); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	if ev.Type != eventScanCompleted {
		httpjson.WriteError(w, apperr.Invalid("event type must be "+eventScanCompleted))
		return
	}

	scan := domain.ScanResult{
		EventID:    ev.EventID,
		ScanID:     ev.ScanID,
		Repository: ev.Repository,
		ScannedAt:  ev.ScannedAt,
		Violations: make([]domain.Detection, 0, len(ev.Violations)),
	}
	for _, v := range ev.Violations {
		scan.Violations = append(scan.Violations, domain.Detection{
			RuleID:   v.RuleID,
			Severity: domain.Severity(v.Severity),
			File:     v.File,
			Resource: v.Resource,
			Message:  v.Message,
		})
	}

	outcome, err := h.svc.IngestScan(r.Context(), scan)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, eventResponse{Outcome: string(outcome)})
}
