// Package mcpapi exposes the findings use cases as MCP tools, so an AI assistant can list
// and triage findings. It is a second adapter next to httpapi: the tools call the same
// app.Service methods, so every domain rule (transitions, CRITICAL needs an approver,
// optimistic locking) holds exactly as over REST.
package mcpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"iacscanner/internal/findings/app"
	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/identity"
)

// Permissions checked by the MCP tools.
const (
	permissionRead   = "findings:read"
	permissionTriage = "findings:triage"
)

// NewHandler returns the MCP endpoint (Streamable HTTP). It is stateless: every request is
// a complete call, so it works behind the gateway like any REST route and needs no sessions.
// The whole endpoint needs findings:read; triage_finding also needs findings:triage.
func NewHandler(svc *app.Service) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "iac-findings", Title: "IaC scanner findings", Version: "1.0.0"}, nil)
	t := &tools{svc: svc}
	mcp.AddTool(server, listFindingsTool, t.listFindings)
	mcp.AddTool(server, getFindingTool, t.getFinding)
	mcp.AddTool(server, triageFindingTool, t.triageFinding)

	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	return identity.RequirePermission(permissionRead)(handler)
}

type tools struct {
	svc *app.Service
}

// toolError turns an error of a use case into the message of a tool error. The kind prefix
// tells the assistant what to do, e.g. "conflict" means: get the finding again and retry.
func toolError(err error) error {
	for _, k := range []struct {
		kind  error
		label string
	}{
		{apperr.ErrInvalid, "invalid"},
		{apperr.ErrNotFound, "not found"},
		{apperr.ErrConflict, "conflict"},
		{apperr.ErrRuleViolation, "rule violation"},
		{apperr.ErrForbidden, "forbidden"},
		{apperr.ErrUnauthenticated, "unauthenticated"},
	} {
		if errors.Is(err, k.kind) {
			return errors.New(k.label + ": " + err.Error())
		}
	}
	slog.Error("mcp tool failed", "err", err)
	return errors.New("internal error")
}
