package mcptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestToolErrorAndMapping(t *testing.T) {
	t.Run("toolError emits isError with structuredContent and matching compact JSON text", func(t *testing.T) {
		idx := 0
		res := toolError("invalid_input", "Some fields are not valid", domain.Detail{
			Index:   &idx,
			Field:   "view",
			Message: "Must be full or summary",
		})
		if !res.IsError {
			t.Fatal("expected IsError=true")
		}
		if len(res.Content) != 1 {
			t.Fatalf("content len = %d, want 1", len(res.Content))
		}
		txt, ok := res.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("content[0] type = %T, want *mcp.TextContent", res.Content[0])
		}
		scBytes, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		if txt.Text != string(scBytes) {
			t.Fatalf("text = %s, want %s", txt.Text, scBytes)
		}
		if !strings.Contains(txt.Text, `"index":0`) {
			t.Fatalf("expected index 0 preserved in %s", txt.Text)
		}
	})

	t.Run("empty details is omitted completely", func(t *testing.T) {
		res := toolError("forbidden", "This token does not have the required scope for this tool")
		txt := res.Content[0].(*mcp.TextContent).Text
		if strings.Contains(txt, "details") {
			t.Fatalf("unexpected details key in %s", txt)
		}
	})

	t.Run("mapToolError maps sentinels and hides internal causes", func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		ctx := context.Background()

		cases := []struct {
			err  error
			code string
		}{
			{domain.ErrNotFound, "not_found"},
			{domain.ErrConflict, "conflict"},
			{domain.ErrInvalidInput, "invalid_input"},
			{domain.ErrForbidden, "forbidden"},
			{errors.New("sqlite-secret-detail"), "internal_error"},
			{fmt.Errorf("exporting: unsupported-kind-detail: %w", &domain.Error{Code: "internal_error", Message: "An unexpected error occurred"}), "internal_error"},
		}
		for _, tc := range cases {
			res := mapToolError(ctx, logger, "req-123", tc.err)
			if !res.IsError {
				t.Errorf("%v: expected IsError=true", tc.err)
			}
			txt := res.Content[0].(*mcp.TextContent).Text
			if !strings.Contains(txt, `"code":"`+tc.code+`"`) {
				t.Errorf("%v: got %s, want code %q", tc.err, txt, tc.code)
			}
			if strings.Contains(txt, "sqlite-secret-detail") || strings.Contains(txt, "unsupported-kind-detail") {
				t.Errorf("internal error leaked cause: %s", txt)
			}
		}
		if !strings.Contains(logs.String(), "sqlite-secret-detail") ||
			!strings.Contains(logs.String(), "unsupported-kind-detail") ||
			!strings.Contains(logs.String(), "req-123") {
			t.Errorf("expected internal error causes and request_id in logs, got %s", &logs)
		}
	})
}
