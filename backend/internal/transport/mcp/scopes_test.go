package mcptransport_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	mcptransport "github.com/rnair86/chitragupta/backend/internal/transport/mcp"
)

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(clone)
}

func connectMCPClient(t *testing.T, handler http.Handler, token string) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	httpClient := &http.Client{
		Transport: bearerRoundTripper{token: token, base: ts.Client().Transport},
	}
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: httpClient,
	}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestMCPScopeEnforcementWithTestOnlyWriteProbe(t *testing.T) {
	var probeExecuted bool
	probeTool := &mcp.Tool{
		Name:        "test_write_probe",
		Description: "Test-only write probe for Phase 5 scope verification",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	}
	env := newTestMCPEnv(t, mcptransport.WithExtraTool(probeTool, domain.ScopeDocumentsWrite, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		probeExecuted = true
		return &mcp.CallToolResult{
			StructuredContent: map[string]any{"ok": true},
			Content:           []mcp.Content{&mcp.TextContent{Text: `{"ok":true}`}},
		}, nil
	}))
	ctx := t.Context()

	_, readToken, err := env.app.CreateAPIToken(ctx, env.alice.ID, app.CreateTokenInput{
		Name:   "Read Only",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, tailorToken, err := env.app.CreateAPIToken(ctx, env.alice.ID, app.CreateTokenInput{
		Name:   "Tailoring",
		Scopes: []string{"documents:write"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Read-only token: tools/list omits test_write_probe, keeps get_profile.
	readSession := connectMCPClient(t, env.handler, readToken)
	listed, err := readSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("read ListTools: %v", err)
	}
	if len(listed.Tools) != 1 || listed.Tools[0].Name != "get_profile" {
		t.Fatalf("read token tools = %+v, want only [get_profile]", listed.Tools)
	}

	// 2. Read-only token: direct tools/call to test_write_probe returns isError forbidden BEFORE execution.
	callRes, err := readSession.CallTool(ctx, &mcp.CallToolParams{Name: "test_write_probe", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("read CallTool(test_write_probe) protocol error: %v", err)
	}
	if probeExecuted {
		t.Fatal("test_write_probe handler executed for read-only token")
	}
	if !callRes.IsError {
		t.Fatal("expected IsError=true for forbidden tool call")
	}
	txt := callRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(txt, `"code":"forbidden"`) {
		t.Fatalf("expected forbidden error envelope, got %s", txt)
	}

	// 3. Unknown tool is a JSON-RPC protocol error, not a scope denial.
	if _, err := readSession.CallTool(ctx, &mcp.CallToolParams{Name: "nonexistent_tool", Arguments: map[string]any{}}); err == nil {
		t.Fatal("expected protocol error for unknown tool")
	}

	// 4. Tailoring token (documents:write implies read): sees every tool and can execute test_write_probe.
	tailorSession := connectMCPClient(t, env.handler, tailorToken)
	tailorListed, err := tailorSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tailor ListTools: %v", err)
	}
	if len(tailorListed.Tools) != 3 {
		t.Fatalf("tailor token tools count = %d, want get_profile, save_resume and test_write_probe", len(tailorListed.Tools))
	}
	okRes, err := tailorSession.CallTool(ctx, &mcp.CallToolParams{Name: "test_write_probe", Arguments: map[string]any{}})
	if err != nil || okRes.IsError || !probeExecuted {
		t.Fatalf("tailor CallTool(test_write_probe) = (%+v, %v), executed=%v", okRes, err, probeExecuted)
	}
}
