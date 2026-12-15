package mcptransport_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// sessionFor connects with a new token of userID that holds scopes.
func (e *saveToolEnv) sessionFor(t *testing.T, userID string, scopes ...string) *mcp.ClientSession {
	t.Helper()
	_, token, err := e.app.CreateAPIToken(t.Context(), userID, app.CreateTokenInput{Name: "Reader", Scopes: scopes})
	if err != nil {
		t.Fatal(err)
	}
	return connectMCPClient(t, e.handler, token)
}

// read calls a read tool, checks the envelope against its advertised outputSchema and returns the text.
func (e *saveToolEnv) read(t *testing.T, session *mcp.ClientSession, name string, args any) (string, bool) {
	t.Helper()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s protocol error: %v", name, err)
	}
	return e.checkEnvelope(t, session, name, res)
}

// checkEnvelope checks a tool result against the tool's advertised outputSchema and returns its text.
// It calls t.Fatal, so run it on the test goroutine.
func (e *saveToolEnv) checkEnvelope(t *testing.T, session *mcp.ClientSession, name string, res *mcp.CallToolResult) (string, bool) {
	t.Helper()
	var schema jsonschema.Schema
	raw, err := json.Marshal(e.tool(t, session, name).OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatalf("resolving the %s outputSchema: %v", name, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("%s returned no content", name)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	var fromText, fromStructured any
	if err := json.Unmarshal([]byte(text), &fromText); err != nil {
		t.Fatalf("content text is not JSON: %v (%s)", err, text)
	}
	if err := resolved.Validate(fromText); err != nil {
		t.Fatalf("result does not match outputSchema: %v\n%s", err, text)
	}
	structured, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(structured, &fromStructured); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromStructured, fromText) {
		t.Fatalf("structuredContent = %v, want the text block %s", res.StructuredContent, text)
	}
	return text, res.IsError
}

func toolNames(t *testing.T, session *mcp.ClientSession) []string {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func TestDocumentReadToolsAreOwnerScoped(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme", "jd_text": "Own ingestion."}))
	id := created.Document.ID

	reader := env.sessionFor(t, env.alice.ID, "read")
	if got, want := toolNames(t, reader), []string{"get_document", "get_profile", "list_documents", "render_document"}; !slices.Equal(got, want) {
		t.Errorf("read token tools = %v, want %v", got, want)
	}

	text, isError := env.read(t, reader, "list_documents", map[string]any{})
	var list domain.DocumentList
	if err := json.Unmarshal([]byte(text), &list); err != nil || isError {
		t.Fatalf("list_documents = %s, %v", text, err)
	}
	if len(list.Documents) != 1 || list.Documents[0].ID != id {
		t.Errorf("documents = %s", text)
	}

	text, isError = env.read(t, reader, "get_document", map[string]any{"document_id": id})
	var view domain.DocumentView
	if err := json.Unmarshal([]byte(text), &view); err != nil || isError {
		t.Fatalf("get_document = %s, %v", text, err)
	}
	if view.Document.JDText != "Own ingestion." || view.Revision.Version != 1 || len(view.Revisions) != 1 ||
		len(view.Revision.Content) == 0 || len(view.Revision.Theme) == 0 {
		t.Errorf("view = %s", text)
	}

	other := env.sessionFor(t, env.bob.ID, "read")
	if text, _ := env.read(t, other, "list_documents", map[string]any{}); text != `{"documents":[]}` {
		t.Errorf("another member lists %s", text)
	}
	text, isError = env.read(t, other, "get_document", map[string]any{"document_id": id})
	want := `{"error":{"code":"not_found","message":"Some IDs were not found","details":[{"field":"document_id","message":"` + id + ` not found"}]}}`
	if !isError || text != want {
		t.Errorf("another member gets %s", text)
	}
}

func TestDocumentReadToolsRejectBadArguments(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme"}))
	id := created.Document.ID

	tests := []struct {
		tool, args, code, field string
	}{
		{"list_documents", `{"limit":1}`, "invalid_input", "limit"},
		{"get_document", `{}`, "invalid_input", "document_id"},
		{"get_document", `{"document_id":null}`, "invalid_input", "document_id"},
		{"get_document", `{"document_id":"nope"}`, "invalid_input", "document_id"},
		{"get_document", `{"document_id":"` + id + `","version":0}`, "invalid_input", "version"},
		{"get_document", `{"document_id":"` + id + `","version":1.5}`, "invalid_input", "version"},
		{"get_document", `{"document_id":"` + id + `","version":1.0000000000000001}`, "invalid_input", "version"},
		{"get_document", `{"document_id":"` + id + `","version":2147483648}`, "not_found", "version"},
		{"get_document", `{"document_id":"` + id + `","version":1e30}`, "not_found", "version"},
		{"get_document", `{"document_id":"` + id + `","version":1e300}`, "not_found", "version"},
		{"get_document", `{"document_id":"` + id + `","version":1e-300}`, "invalid_input", "version"},
		{"get_document", `{"document_id":"` + id + `","version":"1"}`, "invalid_input", "version"},
		{"get_document", `{"document_id":"` + id + `","version":null}`, "invalid_input", "version"},
		{"get_document", `{"document_id":"` + id + `","extra":1}`, "invalid_input", "extra"},
		{"get_document", `{"document_id":"` + id + `","version":2}`, "not_found", "version"},
	}
	for _, tt := range tests {
		text, isError := env.read(t, env.session, tt.tool, json.RawMessage(tt.args))
		var body struct {
			Error struct {
				Code    string          `json:"code"`
				Details []domain.Detail `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(text), &body); err != nil {
			t.Fatal(err)
		}
		if !isError || body.Error.Code != tt.code || len(body.Error.Details) != 1 || body.Error.Details[0].Field != tt.field {
			t.Errorf("%s %s = %s, want %s on %s", tt.tool, tt.args, text, tt.code, tt.field)
		}
	}
	// A version above 2^53 is reported as asked, not rounded to a neighbour.
	big := `{"document_id":"` + id + `","version":9007199254740993}`
	if text, _ := env.read(t, env.session, "get_document", json.RawMessage(big)); !strings.Contains(text, "version 9007199254740993 not found") {
		t.Errorf("large version = %s", text)
	}
	// A whole number written as 1.0 is an integer in JSON Schema.
	if text, isError := env.read(t, env.session, "get_document", json.RawMessage(`{"document_id":"`+id+`","version":1.0}`)); isError {
		t.Errorf("version 1.0 = %s", text)
	}
}

// The advertised schemas are the contract files made self-contained (save_resume.v1 section 2.8).
func TestDocumentReadSchemasMatchTheContract(t *testing.T) {
	env := newSaveToolEnv(t)
	defs := readContractSchema(t, "save_resume.v1.outputs.schema.json")["$defs"].(map[string]any)
	theme := readContractSchema(t, "template-data.v1.theme.schema.json")["$defs"].(map[string]any)
	pick := func(names ...string) map[string]any {
		out := map[string]any{}
		for _, name := range names {
			out[name] = defs[name]
		}
		return out
	}

	listDefs := pick("uuid", "timestamp", "template_ref", "document")
	getDefs := pick("uuid", "timestamp", "template_ref", "document_detail", "revision", "revision_detail")
	for _, name := range []string{"color", "margin", "family", "theme"} {
		getDefs[name] = theme[name]
	}
	detail := getDefs["revision_detail"].(map[string]any)["properties"].(map[string]any)
	detail["content"] = map[string]any{"type": "object", "additionalProperties": true}
	detail["theme"] = map[string]any{"$ref": "#/$defs/theme"}

	schemaOf := func(v any) map[string]any {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	uuid := defs["uuid"]
	for _, tt := range []struct {
		name   string
		input  map[string]any
		output map[string]any
	}{
		{
			"list_documents",
			map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			map[string]any{"type": "object", "$defs": listDefs, "oneOf": []any{defs["list_documents_result"], defs["error"]}},
		},
		{
			"get_document",
			map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"document_id"},
				"properties": map[string]any{"document_id": uuid, "version": map[string]any{"type": "integer", "minimum": 1.0}},
			},
			map[string]any{"type": "object", "$defs": getDefs, "oneOf": []any{defs["get_document_result"], defs["error"]}},
		},
	} {
		tool := env.tool(t, env.session, tt.name)
		if got := schemaOf(tool.InputSchema); !reflect.DeepEqual(got, tt.input) {
			t.Errorf("%s inputSchema = %v", tt.name, got)
		}
		if got := schemaOf(tool.OutputSchema); !reflect.DeepEqual(got, tt.output) {
			t.Errorf("%s outputSchema differs from the contract: %v", tt.name, got)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tt.name)
		}
	}
}
