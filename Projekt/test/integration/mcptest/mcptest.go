// Package mcptest connects a real MCP client (the official Go SDK) to a module under test,
// so MCP tools are tested through the protocol, as an AI assistant would call them.
package mcptest

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Session is a connected MCP client.
type Session struct {
	cs *mcp.ClientSession
}

// headerTransport adds fixed headers, e.g. identity headers or a bearer token, to every request.
type headerTransport struct {
	header http.Header
}

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.header {
		r.Header[k] = v
	}
	return http.DefaultTransport.RoundTrip(r)
}

// Connect opens a session with the MCP endpoint, sending header with every request.
func Connect(t *testing.T, endpoint string, header http.Header) *Session {
	t.Helper()
	cs, err := TryConnect(endpoint, header)
	if err != nil {
		t.Fatalf("connect to %s: %v", endpoint, err)
	}
	t.Cleanup(func() { _ = cs.cs.Close() })
	return cs
}

// TryConnect is Connect that returns the error, e.g. to check that a caller is refused.
func TryConnect(endpoint string, header http.Header) (*Session, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: &http.Client{Transport: headerTransport{header: header}},
		MaxRetries: -1, // default options otherwise: a standard client also opens the standalone stream
	}, nil)
	if err != nil {
		return nil, err
	}
	return &Session{cs: cs}, nil
}

// ToolNames lists the tools the server offers.
func (s *Session) ToolNames(t *testing.T) []string {
	t.Helper()
	res, err := s.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// Call calls a tool that must succeed and decodes its structured result into out.
func (s *Session) Call(t *testing.T, tool string, args, out any) {
	t.Helper()
	res := s.call(t, tool, args)
	if res.IsError {
		t.Fatalf("%s failed: %s", tool, text(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("decode %s result %s: %v", tool, raw, err)
	}
}

// CallError calls a tool that must fail and returns its error message.
func (s *Session) CallError(t *testing.T, tool string, args any) string {
	t.Helper()
	res := s.call(t, tool, args)
	if !res.IsError {
		t.Fatalf("%s succeeded, want a tool error: %s", tool, text(res))
	}
	return text(res)
}

func (s *Session) call(t *testing.T, tool string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := s.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}
