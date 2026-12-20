package findings_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"iacscanner/internal/platform/identity"
	"iacscanner/test/integration/mcptest"
)

// mcp connects to the findings MCP endpoint as the caller, with identity headers as the gateway sends them.
func (a *api) mcp(t *testing.T, caller identity.Identity) *mcptest.Session {
	t.Helper()
	h := http.Header{}
	caller.WriteHeaders(h)
	return mcptest.Connect(t, a.url+"/findings/mcp", h)
}

type mcpFindings struct {
	Findings []finding `json:"findings"`
}

func expectErrorKind(t *testing.T, msg, kind string) {
	t.Helper()
	if !strings.HasPrefix(msg, kind+": ") {
		t.Errorf("tool error = %q, want kind %q", msg, kind)
	}
}

func TestMCPOffersFindingTools(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	names := api.mcp(t, analyst).ToolNames(t)

	slices.Sort(names)
	if want := []string{"get_finding", "list_findings", "triage_finding"}; !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

func TestMCPListsAndGetsSameFindingsAsREST(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(
		v("S3_PUBLIC_ACL", "CRITICAL", "aws_s3_bucket.logs"),
		v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.web"),
	))
	session := api.mcp(t, reader)

	var all, critical mcpFindings
	session.Call(t, "list_findings", map[string]any{"repository": repo}, &all)
	session.Call(t, "list_findings", map[string]any{"severity": "CRITICAL", "status": "open"}, &critical)
	var one finding
	session.Call(t, "get_finding", map[string]any{"id": critical.Findings[0].ID}, &one)

	rest := api.list(t, "")
	if len(all.Findings) != len(rest) {
		t.Fatalf("MCP findings = %d, REST = %d", len(all.Findings), len(rest))
	}
	for i := range rest {
		if m := all.Findings[i]; m.ID != rest[i].ID || m.Status != rest[i].Status || m.Version != rest[i].Version {
			t.Errorf("MCP finding %+v differs from REST %+v", m, rest[i])
		}
	}
	if len(critical.Findings) != 1 || one.Severity != "CRITICAL" || one.Version != 1 || one.Status != "open" {
		t.Errorf("critical = %+v, get = %+v; want the one open CRITICAL, version 1", critical.Findings, one)
	}
}

func TestMCPListRejectsUnknownFilter(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	msg := api.mcp(t, reader).CallError(t, "list_findings", map[string]any{"severity": "URGENT"})

	expectErrorKind(t, msg, "invalid")
}

func TestMCPGetUnknownFindingIsNotFound(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	expectErrorKind(t, api.mcp(t, reader).CallError(t, "get_finding", map[string]any{"id": 999}), "not found")
}

func TestMCPTriageChangesFindingSeenOverREST(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.web")))
	f := api.only(t)

	var got finding
	api.mcp(t, analyst).Call(t, "triage_finding",
		map[string]any{"id": f.ID, "version": f.Version, "status": "acknowledged"}, &got)

	if rest := api.get(t, f.ID); got.Status != "acknowledged" || got.Version != 2 || rest.Status != "acknowledged" || rest.Version != 2 {
		t.Errorf("MCP result = %+v, REST = %+v; want acknowledged, version 2", got, rest)
	}
}

func TestMCPTriageWithStaleVersionIsConflict(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.web")))
	f := api.only(t)
	api.triage(t, f.ID, f.Version, status("acknowledged"), analyst).Expect(t, http.StatusOK) // REST wins first

	msg := api.mcp(t, analyst).CallError(t, "triage_finding",
		map[string]any{"id": f.ID, "version": f.Version, "status": "accepted_risk", "reason": "vpn", "until": api.clock.Now().Add(time.Hour)})

	expectErrorKind(t, msg, "conflict")
	if rest := api.get(t, f.ID); rest.Status != "acknowledged" || rest.Version != 2 {
		t.Errorf("finding = %+v, want unchanged acknowledged, version 2", rest)
	}
}

func TestMCPTriageKeepsDomainRules(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("S3_PUBLIC_ACL", "CRITICAL", "aws_s3_bucket.logs")))
	f := api.only(t)
	accept := map[string]any{"id": f.ID, "version": f.Version, "status": "accepted_risk", "reason": "legacy", "until": api.clock.Now().Add(time.Hour)}

	expectErrorKind(t, api.mcp(t, analyst).CallError(t, "triage_finding", accept), "rule violation")
	expectErrorKind(t, api.mcp(t, analyst).CallError(t, "triage_finding",
		map[string]any{"id": f.ID, "version": f.Version, "status": "resolved"}), "rule violation")
	expectErrorKind(t, api.mcp(t, analyst).CallError(t, "triage_finding",
		map[string]any{"id": f.ID, "version": f.Version, "status": "accepted_risk", "until": api.clock.Now().Add(time.Hour)}), "invalid")
	expectErrorKind(t, api.mcp(t, analyst).CallError(t, "triage_finding",
		map[string]any{"id": f.ID, "version": 0, "status": "acknowledged"}), "invalid")

	var accepted finding
	api.mcp(t, approver).Call(t, "triage_finding", accept, &accepted)
	if accepted.Status != "accepted_risk" || accepted.RiskAcceptance == nil || accepted.RiskAcceptance.AcceptedBy != approver.UserID {
		t.Errorf("finding = %+v, want risk accepted by the approver", accepted)
	}
}

func TestMCPTriageNeedsTriagePermission(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	api.deliver(t, api.scanEvent(v("SG_OPEN_TO_WORLD", "HIGH", "aws_security_group.web")))
	f := api.only(t)

	msg := api.mcp(t, reader).CallError(t, "triage_finding", map[string]any{"id": f.ID, "version": f.Version, "status": "acknowledged"})

	expectErrorKind(t, msg, "forbidden")
	if api.get(t, f.ID).Version != 1 {
		t.Error("finding changed by a caller without findings:triage")
	}
}

func TestMCPEndpointNeedsIdentityAndReadPermission(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	if _, err := mcptest.TryConnect(api.url+"/findings/mcp", nil); err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Errorf("connect without identity: error = %v, want 401", err)
	}
	h := http.Header{}
	ciBot.WriteHeaders(h) // no findings:read
	if _, err := mcptest.TryConnect(api.url+"/findings/mcp", h); err == nil || !strings.Contains(err.Error(), "Forbidden") {
		t.Errorf("connect without findings:read: error = %v, want 403", err)
	}
}

func TestMCPEndpointAnswersOtherMethodsWith405(t *testing.T) {
	t.Parallel()
	api := newAPI(t)

	// A standard client opens the standalone stream with GET and ends with DELETE; a stateless
	// server answers 405, which clients accept, not 400 from the /findings/{id} route.
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		api.call(t, method, "/findings/mcp", nil, &reader, http.Header{"Accept": {"text/event-stream"}}).
			Expect(t, http.StatusMethodNotAllowed)
	}
}
