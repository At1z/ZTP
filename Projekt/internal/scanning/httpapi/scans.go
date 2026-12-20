package httpapi

import (
	"net/http"
	"time"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/httpjson"
	"iacscanner/internal/platform/identity"
	"iacscanner/internal/scanning/domain"
)

// headerReplayed tells the caller that the response is the scan its key started before.
const headerReplayed = "Idempotent-Replayed"

type fileRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type scanRequest struct {
	Repository string        `json:"repository"`
	Files      []fileRequest `json:"files"`
}

type violationResponse struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Resource string `json:"resource"`
	Message  string `json:"message"`
}

type scanResponse struct {
	ID         string              `json:"id"`
	Repository string              `json:"repository"`
	ScannedAt  time.Time           `json:"scanned_at"`
	Files      int                 `json:"files"`
	Resources  int                 `json:"resources"`
	Violations []violationResponse `json:"violations"`
}

func toScanResponse(s domain.Scan) scanResponse {
	resp := scanResponse{
		ID:         s.ID,
		Repository: s.Repository,
		ScannedAt:  s.ScannedAt,
		Files:      s.Files,
		Resources:  s.Resources,
		Violations: make([]violationResponse, 0, len(s.Violations)),
	}
	for _, v := range s.Violations {
		resp.Violations = append(resp.Violations, violationResponse{
			RuleID:   v.RuleID,
			Severity: string(v.Severity),
			File:     v.File,
			Line:     v.Line,
			Resource: v.Resource,
			Message:  v.Message,
		})
	}
	return resp
}

// startScan answers 201 with the scan, also when the same request is retried with the same key
// (then with Idempotent-Replayed: true).
func (h *handler) startScan(w http.ResponseWriter, r *http.Request) {
	caller, ok := identity.FromHeaders(r.Header)
	if !ok {
		httpjson.WriteError(w, apperr.Unauthenticated("authentication required"))
		return
	}
	key, err := domain.NewIdempotencyKey(caller.UserID, r.Header.Get("Idempotency-Key"))
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	var body scanRequest
	if err := httpjson.Decode(w, r, &body); err != nil {
		httpjson.WriteError(w, err)
		return
	}

	req := domain.ScanRequest{Repository: body.Repository, Files: make([]domain.SourceFile, 0, len(body.Files))}
	for _, f := range body.Files {
		req.Files = append(req.Files, domain.SourceFile{Path: f.Path, Content: f.Content})
	}

	started, err := h.svc.StartScan(r.Context(), key, req)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	if started.Replayed {
		w.Header().Set(headerReplayed, "true")
	}
	w.Header().Set("Location", "/scans/"+started.Scan.ID)
	httpjson.Write(w, http.StatusCreated, toScanResponse(started.Scan))
}

func (h *handler) getScan(w http.ResponseWriter, r *http.Request) {
	id, err := scanIDParam(r)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	scan, err := h.svc.Scan(r.Context(), id)
	if err != nil {
		httpjson.WriteError(w, err)
		return
	}
	httpjson.Write(w, http.StatusOK, toScanResponse(scan))
}
