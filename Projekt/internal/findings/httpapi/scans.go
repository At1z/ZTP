package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/httpjson"
)

// severityCounts lists every severity, so a client never has to tell a missing key from zero.
type severityCounts struct {
	Critical int `json:"CRITICAL"`
	High     int `json:"HIGH"`
	Medium   int `json:"MEDIUM"`
	Low      int `json:"LOW"`
}

type statusCounts struct {
	Open         severityCounts `json:"open"`
	Acknowledged severityCounts `json:"acknowledged"`
	AcceptedRisk severityCounts `json:"accepted_risk"`
	Resolved     severityCounts `json:"resolved"`
}

type scanSummaryResponse struct {
	ScanID       string        `json:"scan_id"`
	Processed    bool          `json:"processed"`
	Repository   string        `json:"repository,omitempty"`
	LatestScanID string        `json:"latest_scan_id,omitempty"`
	Superseded   bool          `json:"superseded"`
	Counts       *statusCounts `json:"counts,omitempty"`
}

func toSeverityCounts(c map[domain.Severity]int) severityCounts {
	return severityCounts{
		Critical: c[domain.SeverityCritical],
		High:     c[domain.SeverityHigh],
		Medium:   c[domain.SeverityMedium],
		Low:      c[domain.SeverityLow],
	}
}

// getScanSummary tells the quality gate whether a scan was processed and what the findings
// of its repository look like now. An unknown scan is 200 with processed=false.
func (h *handler) getScanSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := h.svc.ScanSummary(r.Context(), chi.URLParam(r, "scanID"))
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	resp := scanSummaryResponse{
		ScanID:       sum.ScanID,
		Processed:    sum.Processed,
		Repository:   sum.Repository,
		LatestScanID: sum.LatestScanID,
		Superseded:   sum.Superseded(),
	}
	if sum.Processed {
		resp.Counts = &statusCounts{
			Open:         toSeverityCounts(sum.Counts[domain.StatusOpen]),
			Acknowledged: toSeverityCounts(sum.Counts[domain.StatusAcknowledged]),
			AcceptedRisk: toSeverityCounts(sum.Counts[domain.StatusAcceptedRisk]),
			Resolved:     toSeverityCounts(sum.Counts[domain.StatusResolved]),
		}
	}
	httpjson.Write(w, http.StatusOK, resp)
}
