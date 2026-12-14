package mcptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func registerDocumentReadTools(register func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	register(&mcp.Tool{
		Name:         "list_documents",
		Description:  "List the member's saved documents, newest first.",
		InputSchema:  listDocumentsInputSchema,
		OutputSchema: listDocumentsOutputSchema,
		Annotations:  readOnly,
	}, domain.ScopeRead, listDocumentsHandler(cfg))
	register(&mcp.Tool{
		Name: "get_document",
		Description: "Read one saved document: its head and job description, one revision's frozen content and theme " +
			"(the latest unless version is given) and every revision's metadata.",
		InputSchema:  getDocumentInputSchema,
		OutputSchema: getDocumentOutputSchema,
		Annotations:  readOnly,
	}, domain.ScopeRead, getDocumentHandler(cfg))
}

func listDocumentsHandler(cfg Config) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		auth, ok := authTokenFromContext(ctx)
		if !ok {
			return toolError("forbidden", "This token does not have the required scope for this tool"), nil
		}
		fields, errRes := decodeStrictObjectArgs(req.Params.Arguments)
		if errRes != nil {
			return errRes, nil
		}
		if errRes := rejectUnknownFields(fields); errRes != nil {
			return errRes, nil
		}
		list, err := cfg.App.ListDocuments(ctx, auth.User.ID)
		if err != nil {
			return mapToolError(ctx, cfg.Logger, requestIDFromContext(ctx), err), nil
		}
		return toolSuccess(list)
	}
}

func getDocumentHandler(cfg Config) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		auth, ok := authTokenFromContext(ctx)
		if !ok {
			return toolError("forbidden", "This token does not have the required scope for this tool"), nil
		}
		documentID, version, errRes := parseGetDocumentArgs(req.Params.Arguments)
		if errRes != nil {
			return errRes, nil
		}
		view, err := cfg.App.GetDocument(ctx, auth.User.ID, documentID, version)
		if err != nil {
			return mapToolError(ctx, cfg.Logger, requestIDFromContext(ctx), err), nil
		}
		return toolSuccess(view)
	}
}

// parseGetDocumentArgs returns version 0 when it was omitted.
func parseGetDocumentArgs(raw json.RawMessage) (string, int, *mcp.CallToolResult) {
	fields, errRes := decodeStrictObjectArgs(raw)
	if errRes != nil {
		return "", 0, errRes
	}
	invalid := func(field, message string) (string, int, *mcp.CallToolResult) {
		return "", 0, toolError("invalid_input", "Some fields are not valid", domain.Detail{Field: field, Message: message})
	}

	id, present := fields["document_id"]
	if !present {
		return invalid("document_id", "Required")
	}
	var documentID string
	if err := json.Unmarshal(id, &documentID); err != nil || !domain.IsUUID(documentID) {
		return invalid("document_id", "Must be a UUID")
	}
	delete(fields, "document_id")

	version := 0
	if value, present := fields["version"]; present {
		var ok bool
		if version, ok = parseVersion(value); !ok {
			return invalid("version", "Must be a whole number of 1 or more")
		}
		delete(fields, "version")
	}
	if errRes := rejectUnknownFields(fields); errRes != nil {
		return "", 0, errRes
	}
	return documentID, version, nil
}

// parseVersion reads a JSON integer of 1 or more exactly, so a fraction is never rounded onto a
// revision. One too large to store reads as a revision the document does not have.
func parseVersion(value json.RawMessage) (int, bool) {
	// Plain digits convert exactly; WholeNumber's float64 would round them above 2^53.
	if number, err := strconv.Atoi(string(value)); err == nil {
		return number, number >= 1
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	var literal any
	if err := decoder.Decode(&literal); err != nil {
		return 0, false
	}
	number, ok := domain.WholeNumber(literal)
	if !ok || number < 1 {
		return 0, false
	}
	if number >= math.MaxInt {
		return math.MaxInt, true
	}
	return int(number), true
}

// rejectUnknownFields reports the first key of fields, in name order.
func rejectUnknownFields(fields map[string]json.RawMessage) *mcp.CallToolResult {
	if len(fields) == 0 {
		return nil
	}
	key := slices.Min(slices.Collect(maps.Keys(fields)))
	return toolError("invalid_input", "Some fields are not valid", domain.Detail{
		Field:   key,
		Message: fmt.Sprintf("Unknown field %q", key),
	})
}
