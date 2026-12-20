package mcpapi

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/findings/domain"
	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/identity"
)

// finding is a finding as the tools show it: the same fields as the REST API.
type finding struct {
	ID             int64           `json:"id"`
	Repository     string          `json:"repository"`
	RuleID         string          `json:"rule_id"`
	Severity       string          `json:"severity"`
	File           string          `json:"file"`
	Resource       string          `json:"resource"`
	Message        string          `json:"message"`
	Status         string          `json:"status" jsonschema:"effective status: an expired risk acceptance is open"`
	RiskAcceptance *riskAcceptance `json:"risk_acceptance,omitempty"`
	FirstSeen      time.Time       `json:"first_seen"`
	LastSeen       time.Time       `json:"last_seen"`
	Version        int64           `json:"version" jsonschema:"pass it to triage_finding"`
}

type riskAcceptance struct {
	Reason     string    `json:"reason"`
	Until      time.Time `json:"until"`
	AcceptedBy int64     `json:"accepted_by"`
}

func toFinding(f *domain.Finding, now time.Time) finding {
	out := finding{
		ID:         f.ID,
		Repository: f.Repository,
		RuleID:     f.Detection.RuleID,
		Severity:   string(f.Detection.Severity),
		File:       f.Detection.File,
		Resource:   f.Detection.Resource,
		Message:    f.Detection.Message,
		Status:     string(f.EffectiveStatus(now)),
		FirstSeen:  f.FirstSeen,
		LastSeen:   f.State().LastSeen,
		Version:    f.Version(),
	}
	if a, ok := f.Acceptance(now); ok {
		out.RiskAcceptance = &riskAcceptance{Reason: a.Reason, Until: a.Until, AcceptedBy: a.AcceptedBy}
	}
	return out
}

// --- list_findings ---

var listFindingsTool = &mcp.Tool{
	Name:        "list_findings",
	Description: "List security findings of scanned Terraform repositories, optionally filtered.",
	Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
}

type listFindingsInput struct {
	Repository string `json:"repository,omitempty" jsonschema:"only findings of this repository, e.g. acme/infra"`
	Status     string `json:"status,omitempty" jsonschema:"open, acknowledged, accepted_risk or resolved"`
	Severity   string `json:"severity,omitempty" jsonschema:"LOW, MEDIUM, HIGH or CRITICAL"`
}

type listFindingsOutput struct {
	Findings []finding `json:"findings"`
}

func (t *tools) listFindings(ctx context.Context, _ *mcp.CallToolRequest, in listFindingsInput) (*mcp.CallToolResult, listFindingsOutput, error) {
	filter := app.Filter{Repository: in.Repository}
	if in.Severity != "" {
		sev, err := domain.ParseSeverity(in.Severity)
		if err != nil {
			return nil, listFindingsOutput{}, toolError(err)
		}
		filter.Severity = sev
	}
	var status domain.Status
	if in.Status != "" {
		st, err := domain.ParseStatus(in.Status)
		if err != nil {
			return nil, listFindingsOutput{}, toolError(err)
		}
		status = st
	}

	list, err := t.svc.ListFindings(ctx, filter, status)
	if err != nil {
		return nil, listFindingsOutput{}, toolError(err)
	}
	now := t.svc.Now()
	out := listFindingsOutput{Findings: make([]finding, 0, len(list))}
	for _, f := range list {
		out.Findings = append(out.Findings, toFinding(f, now))
	}
	return nil, out, nil
}

// --- get_finding ---

var getFindingTool = &mcp.Tool{
	Name:        "get_finding",
	Description: "Get one finding with its current version.",
	Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
}

type getFindingInput struct {
	ID int64 `json:"id" jsonschema:"finding id"`
}

func (t *tools) getFinding(ctx context.Context, _ *mcp.CallToolRequest, in getFindingInput) (*mcp.CallToolResult, finding, error) {
	f, err := t.svc.Finding(ctx, in.ID)
	if err != nil {
		return nil, finding{}, toolError(err)
	}
	return nil, toFinding(f, t.svc.Now()), nil
}

// --- triage_finding ---

var triageFindingTool = &mcp.Tool{
	Name: "triage_finding",
	Description: "Change the status of a finding: acknowledged, accepted_risk (needs reason and until; " +
		"CRITICAL only with the findings:accept-critical permission) or open (revokes a risk acceptance). " +
		"Only a scan resolves a finding. Pass the version you saw; a conflict means someone changed it since.",
	Annotations: &mcp.ToolAnnotations{IdempotentHint: false},
}

type triageFindingInput struct {
	ID      int64     `json:"id" jsonschema:"finding id"`
	Version int64     `json:"version" jsonschema:"the version you saw, as returned by get_finding or list_findings"`
	Status  string    `json:"status" jsonschema:"acknowledged, accepted_risk or open"`
	Reason  string    `json:"reason,omitempty" jsonschema:"why the risk is accepted (accepted_risk only)"`
	Until   time.Time `json:"until,omitzero" jsonschema:"when the risk acceptance ends, RFC 3339 (accepted_risk only)"`
}

func (t *tools) triageFinding(ctx context.Context, req *mcp.CallToolRequest, in triageFindingInput) (*mcp.CallToolResult, finding, error) {
	caller, ok := identity.FromHeaders(req.Extra.Header)
	if !ok {
		return nil, finding{}, toolError(apperr.Unauthenticated("missing identity"))
	}
	if !caller.Has(permissionTriage) {
		return nil, finding{}, toolError(apperr.Forbidden("missing permission " + permissionTriage))
	}
	if in.Version <= 0 {
		return nil, finding{}, toolError(apperr.Invalid("version must be the finding version you saw, e.g. 3"))
	}
	target, err := domain.ParseStatus(in.Status)
	if err != nil {
		return nil, finding{}, toolError(err)
	}

	f, err := t.svc.Triage(ctx, in.ID, domain.Triage{
		Target:          target,
		Reason:          in.Reason,
		Until:           in.Until,
		ExpectedVersion: in.Version,
		By: domain.Actor{
			UserID:            caller.UserID,
			CanAcceptCritical: caller.Has(domain.PermissionAcceptCritical),
		},
	})
	if err != nil {
		return nil, finding{}, toolError(err)
	}
	return nil, toFinding(f, t.svc.Now()), nil
}
