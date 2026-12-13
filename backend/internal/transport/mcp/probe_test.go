package mcptransport_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const probeOutputSchemaJSON = `{
  "type": "object",
  "$defs": {
    "error_body": {
      "type": "object",
      "required": ["code", "message"],
      "additionalProperties": false,
      "properties": {
        "code": { "type": "string" },
        "message": { "type": "string" },
        "details": {
          "type": "array",
          "minItems": 1,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "properties": {
              "field": { "type": "string" },
              "message": { "type": "string" }
            }
          }
        }
      }
    }
  },
  "oneOf": [
    {
      "type": "object",
      "required": ["view", "name"],
      "additionalProperties": false,
      "properties": {
        "view": { "type": "string", "enum": ["full"] },
        "name": { "type": "string" }
      }
    },
    {
      "type": "object",
      "required": ["view", "count"],
      "additionalProperties": false,
      "properties": {
        "view": { "type": "string", "enum": ["summary"] },
        "count": { "type": "integer", "minimum": 0 }
      }
    },
    {
      "type": "object",
      "required": ["error"],
      "additionalProperties": false,
      "properties": {
        "error": { "$ref": "#/$defs/error_body" }
      }
    }
  ]
}`

// TestPhase5CompatibilityProbe verifies the Phase 5 open item in docs/system_design.md §16:
// whether github.com/modelcontextprotocol/go-sdk accepts root type:object + oneOf output schemas
// and structuredContent alongside isError:true on CallToolResult.
func TestPhase5CompatibilityProbe(t *testing.T) {
	ctx := t.Context()

	var parsedOut jsonschema.Schema
	if err := json.Unmarshal([]byte(probeOutputSchemaJSON), &parsedOut); err != nil {
		t.Fatalf("jsonschema.Schema unmarshal: %v", err)
	}
	resolvedOut, err := parsedOut.Resolve(nil)
	if err != nil {
		t.Fatalf("jsonschema.Schema resolve: %v", err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "chitragupta-probe", Version: "0.1.0"}, nil)
	server.AddTool(&mcp.Tool{
		Name:         "probe_tool",
		Description:  "Phase 5 compatibility probe",
		InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"mode":{"type":"string"}}}`),
		OutputSchema: json.RawMessage(probeOutputSchemaJSON),
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Mode string `json:"mode"`
		}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
		}
		switch args.Mode {
		case "full":
			payload := map[string]any{"view": "full", "name": "Jordan Example"}
			raw, _ := json.Marshal(payload)
			return &mcp.CallToolResult{
				StructuredContent: payload,
				Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
			}, nil
		case "summary":
			payload := map[string]any{"view": "summary", "count": 2}
			raw, _ := json.Marshal(payload)
			return &mcp.CallToolResult{
				StructuredContent: payload,
				Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
			}, nil
		default:
			payload := map[string]any{
				"error": map[string]any{
					"code":    "invalid_input",
					"message": "Some fields are not valid",
					"details": []map[string]any{{"field": "mode", "message": "Must be full or summary"}},
				},
			}
			raw, _ := json.Marshal(payload)
			return &mcp.CallToolResult{
				IsError:           true,
				StructuredContent: payload,
				Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
			}, nil
		}
	})

	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: true,
	})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "probe-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer session.Close()

	// 1. tools/list accepts root type:object + $defs + oneOf outputSchema.
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(listed.Tools) != 1 || listed.Tools[0].Name != "probe_tool" {
		t.Fatalf("unexpected tools list: %+v", listed.Tools)
	}
	if listed.Tools[0].OutputSchema == nil {
		t.Fatal("OutputSchema missing from tools/list response")
	}

	validateJSON := func(t *testing.T, v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal structuredContent: %v", err)
		}
		var normalized any
		if err := json.Unmarshal(raw, &normalized); err != nil {
			t.Fatalf("unmarshal structuredContent: %v", err)
		}
		if err := resolvedOut.Validate(normalized); err != nil {
			t.Fatalf("structuredContent failed oneOf validation: %v (raw=%s)", err, raw)
		}
	}

	// 2. Success branches validate against oneOf and carry structuredContent + text JSON.
	for _, mode := range []string{"full", "summary"} {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "probe_tool",
			Arguments: map[string]any{"mode": mode},
		})
		if err != nil {
			t.Fatalf("CallTool(%s): %v", mode, err)
		}
		if res.IsError {
			t.Fatalf("CallTool(%s) unexpected isError=true", mode)
		}
		validateJSON(t, res.StructuredContent)
		if len(res.Content) != 1 {
			t.Fatalf("CallTool(%s) content len = %d, want 1", mode, len(res.Content))
		}
	}

	// 3. Error branch returns isError:true WITH structuredContent and matching text JSON.
	errRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "probe_tool",
		Arguments: map[string]any{"mode": "bad"},
	})
	if err != nil {
		t.Fatalf("CallTool(bad) protocol error: %v", err)
	}
	if !errRes.IsError {
		t.Fatal("CallTool(bad) expected isError=true")
	}
	if errRes.StructuredContent == nil {
		t.Fatal("CallTool(bad) dropped structuredContent on isError=true")
	}
	validateJSON(t, errRes.StructuredContent)
	if len(errRes.Content) != 1 {
		t.Fatalf("CallTool(bad) content len = %d, want 1", len(errRes.Content))
	}
}
