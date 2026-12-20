// Package findingsclient asks the findings module about scans over REST.
package findingsclient

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/policy/app"
	"iacscanner/internal/policy/domain"
)

// errUnavailable hides the details, which are logged, from the gate's caller.
var errUnavailable = apperr.Unavailable("findings is unavailable, so the gate cannot be decided now: try again later")

// Client calls GET /internal/scans/{scanId}/summary of findings.
type Client struct {
	baseURL string
	client  *http.Client
}

var _ app.Findings = (*Client)(nil)

// New creates a client for the findings module at baseURL, e.g. http://findings:8080.
func New(baseURL string) *Client {
	return &Client{baseURL: baseURL, client: &http.Client{Timeout: 5 * time.Second}}
}

type severityCounts struct {
	Critical int `json:"CRITICAL"`
	High     int `json:"HIGH"`
	Medium   int `json:"MEDIUM"`
	Low      int `json:"LOW"`
}

func (c severityCounts) toDomain() domain.SeverityCounts {
	return domain.SeverityCounts{Critical: c.Critical, High: c.High, Medium: c.Medium, Low: c.Low}
}

type scanSummary struct {
	ScanID       string `json:"scan_id"`
	Processed    bool   `json:"processed"`
	Repository   string `json:"repository"`
	LatestScanID string `json:"latest_scan_id"`
	Superseded   bool   `json:"superseded"`
	Counts       struct {
		Open         severityCounts `json:"open"`
		Acknowledged severityCounts `json:"acknowledged"`
		AcceptedRisk severityCounts `json:"accepted_risk"`
		Resolved     severityCounts `json:"resolved"`
	} `json:"counts"`
}

// ScanState asks findings about a scan.
func (c *Client) ScanState(ctx context.Context, scanID string) (domain.ScanState, error) {
	sum, err := c.summary(ctx, scanID)
	if err != nil {
		slog.ErrorContext(ctx, "findings scan summary failed", "scan_id", scanID, "err", err)
		return domain.ScanState{}, errUnavailable
	}
	return domain.ScanState{
		ScanID:       scanID,
		Processed:    sum.Processed,
		Repository:   sum.Repository,
		LatestScanID: sum.LatestScanID,
		Superseded:   sum.Superseded,
		Open:         sum.Counts.Open.toDomain(),
		Acknowledged: sum.Counts.Acknowledged.toDomain(),
		AcceptedRisk: sum.Counts.AcceptedRisk.toDomain(),
		Resolved:     sum.Counts.Resolved.toDomain(),
	}, nil
}

func (c *Client) summary(ctx context.Context, scanID string) (scanSummary, error) {
	var sum scanSummary
	u := c.baseURL + "/internal/scans/" + url.PathEscape(scanID) + "/summary"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return sum, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return sum, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return sum, fmt.Errorf("findings answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&sum); err != nil {
		return sum, fmt.Errorf("decode findings summary: %w", err)
	}
	return sum, nil
}
