package httpapi

import (
	"net/http"
	"time"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/httpjson"
	"iacscanner/internal/platform/identity"
)

type riskAcceptanceResponse struct {
	Reason     string    `json:"reason"`
	Until      time.Time `json:"until"`
	AcceptedBy int64     `json:"accepted_by"`
	AcceptedAt time.Time `json:"accepted_at"`
}

type findingResponse struct {
	ID             int64                   `json:"id"`
	Repository     string                  `json:"repository"`
	Fingerprint    string                  `json:"fingerprint"`
	RuleID         string                  `json:"rule_id"`
	Severity       string                  `json:"severity"`
	File           string                  `json:"file"`
	Resource       string                  `json:"resource"`
	Message        string                  `json:"message"`
	Status         string                  `json:"status"`
	RiskAcceptance *riskAcceptanceResponse `json:"risk_acceptance,omitempty"`
	FirstSeen      time.Time               `json:"first_seen"`
	LastSeen       time.Time               `json:"last_seen"`
	Version        int64                   `json:"version"`
}

// toFindingResponse shows the status that counts at now: an expired risk acceptance is open.
func toFindingResponse(f *domain.Finding, now time.Time) findingResponse {
	resp := findingResponse{
		ID:          f.ID,
		Repository:  f.Repository,
		Fingerprint: f.Fingerprint,
		RuleID:      f.Detection.RuleID,
		Severity:    string(f.Detection.Severity),
		File:        f.Detection.File,
		Resource:    f.Detection.Resource,
		Message:     f.Detection.Message,
		Status:      string(f.EffectiveStatus(now)),
		FirstSeen:   f.FirstSeen,
		LastSeen:    f.State().LastSeen,
		Version:     f.Version(),
	}
	if a, ok := f.Acceptance(now); ok {
		resp.RiskAcceptance = &riskAcceptanceResponse{
			Reason: a.Reason, Until: a.Until, AcceptedBy: a.AcceptedBy, AcceptedAt: a.AcceptedAt,
		}
	}
	return resp
}

func (h *handler) listFindings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := app.Filter{Repository: q.Get("repository")}
	if s := q.Get("severity"); s != "" {
		sev, err := domain.ParseSeverity(s)
		if err != nil {
			httpjson.WriteError(w, err)
			return
		}
		filter.Severity = sev
	}
	var status domain.Status
	if s := q.Get("status"); s != "" {
		st, err := domain.ParseStatus(s)
		if err != nil {
			httpjson.WriteError(w, err)
			return
		}
		status = st
	}

	findings, err := h.svc.ListFindings(r.Context(), filter, status)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	now := h.svc.Now()
	resp := make([]findingResponse, 0, len(findings))
	for _, f := range findings {
		resp = append(resp, toFindingResponse(f, now))
	}
	httpjson.Write(w, http.StatusOK, resp)
}

func (h *handler) getFinding(w http.ResponseWriter, r *http.Request) {
	id, err := findingIDParam(r)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	f, err := h.svc.Finding(r.Context(), id)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	w.Header().Set("ETag", etag(f.Version()))
	httpjson.Write(w, http.StatusOK, toFindingResponse(f, h.svc.Now()))
}

type triageRequest struct {
	Status string    `json:"status"`
	Reason string    `json:"reason"`
	Until  time.Time `json:"until"`
}

// triageFinding changes the status of a finding. The client sends the version it saw
// in If-Match; a finding changed in the meantime gives 409.
func (h *handler) triageFinding(w http.ResponseWriter, r *http.Request) {
	id, err := findingIDParam(r)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	version, err := expectedVersion(r)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	var req triageRequest
	if err := httpjson.Decode(w, r, &req); err != nil {
		httpjson.WriteError(w, err)
		return
	}
	target, err := domain.ParseStatus(req.Status)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	caller, _ := identity.FromHeaders(r.Header) // RequirePermission let only a known caller in

	f, err := h.svc.Triage(r.Context(), id, domain.Triage{
		Target:          target,
		Reason:          req.Reason,
		Until:           req.Until,
		ExpectedVersion: version,
		By: domain.Actor{
			UserID:            caller.UserID,
			CanAcceptCritical: caller.Has(domain.PermissionAcceptCritical),
		},
	})
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	w.Header().Set("ETag", etag(f.Version()))
	httpjson.Write(w, http.StatusOK, toFindingResponse(f, h.svc.Now()))
}
