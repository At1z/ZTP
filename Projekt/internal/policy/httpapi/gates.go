package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"iacscanner/internal/platform/httpjson"
	"iacscanner/internal/policy/domain"
)

type severityCountsResponse struct {
	Critical int `json:"CRITICAL"`
	High     int `json:"HIGH"`
}

type thresholdsResponse struct {
	MaxCritical int `json:"max_critical"`
	MaxHigh     int `json:"max_high"`
}

type gateResponse struct {
	ScanID       string                  `json:"scan_id"`
	Verdict      string                  `json:"verdict"`
	Repository   string                  `json:"repository,omitempty"`
	Reasons      []string                `json:"reasons"`
	SupersededBy string                  `json:"superseded_by,omitempty"`
	Unresolved   *severityCountsResponse `json:"unresolved,omitempty"`
	Thresholds   thresholdsResponse      `json:"thresholds"`
}

func toGateResponse(g domain.Gate) gateResponse {
	resp := gateResponse{
		ScanID:       g.ScanID,
		Verdict:      string(g.Verdict),
		Repository:   g.Repository,
		Reasons:      g.Reasons,
		SupersededBy: g.SupersededBy,
		Thresholds:   thresholdsResponse{MaxCritical: g.Thresholds.MaxCritical, MaxHigh: g.Thresholds.MaxHigh},
	}
	if resp.Reasons == nil {
		resp.Reasons = []string{}
	}
	if g.Verdict != domain.VerdictPending && g.SupersededBy == "" {
		resp.Unresolved = &severityCountsResponse{Critical: g.Unresolved.Critical, High: g.Unresolved.High}
	}
	return resp
}

// getGate answers 200 with PASS, FAIL or PENDING; CI polls until the verdict is not PENDING.
func (h *handler) getGate(w http.ResponseWriter, r *http.Request) {
	g, err := h.svc.Gate(r.Context(), chi.URLParam(r, "scanID"))
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, toGateResponse(g))
}
