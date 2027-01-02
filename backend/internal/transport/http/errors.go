package httptransport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// APIError is the single error envelope shared across Huma routes and transport middleware (errors.v1).
type APIError struct {
	status  int
	headers http.Header
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Details []domain.Detail `json:"details,omitempty" nullable:"false"`
}

func (e *APIError) Error() string           { return e.Message }
func (e *APIError) GetStatus() int          { return e.status }
func (e *APIError) GetHeaders() http.Header { return e.headers }

var overrideHumaErrorOnce sync.Once

func initHumaErrorModel() {
	overrideHumaErrorOnce.Do(func() {
		huma.NewError = newHumaAPIError
		// Reject JSON keys that match a field only case-insensitively (errors.v1: unknown fields are 400).
		// Set once: Huma reads this global while validating, so it must not be written per API build.
		huma.ValidateStrictCasing = true
	})
}

func newHumaAPIError(status int, msg string, errs ...error) huma.StatusError {
	for _, err := range errs {
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			return &APIError{
				status:  http.StatusRequestEntityTooLarge,
				Code:    "invalid_input",
				Message: "The request body is larger than 1 MB",
			}
		}
	}

	if status == http.StatusRequestEntityTooLarge {
		return &APIError{
			status:  http.StatusRequestEntityTooLarge,
			Code:    "invalid_input",
			Message: "The request body is larger than 1 MB",
		}
	}

	// Remap Huma's 422 validation status to 400 invalid_input (errors.v1 §2).
	if status == http.StatusUnprocessableEntity {
		details := extractHumaDetails(errs)
		message := "Some fields are not valid"
		if len(details) == 0 {
			message = "The request body is not valid"
		}
		return &APIError{
			status:  http.StatusBadRequest,
			Code:    "invalid_input",
			Message: message,
			Details: details,
		}
	}

	switch status {
	case http.StatusBadRequest:
		details := extractHumaDetails(errs)
		if len(details) > 0 {
			return &APIError{
				status:  http.StatusBadRequest,
				Code:    "invalid_input",
				Message: "Some fields are not valid",
				Details: details,
			}
		}
		return &APIError{
			status:  http.StatusBadRequest,
			Code:    "invalid_input",
			Message: "The request body is not valid JSON",
		}
	case http.StatusUnauthorized:
		return &APIError{
			status:  http.StatusUnauthorized,
			Code:    "unauthorized",
			Message: fallbackMessage(msg, "Sign in to continue"),
		}
	case http.StatusForbidden:
		return &APIError{
			status:  http.StatusForbidden,
			Code:    "forbidden",
			Message: fallbackMessage(msg, "You do not have access to this"),
		}
	case http.StatusNotFound:
		return &APIError{
			status:  http.StatusNotFound,
			Code:    "not_found",
			Message: fallbackMessage(msg, "No such route"),
		}
	case http.StatusMethodNotAllowed:
		return &APIError{
			status:  http.StatusMethodNotAllowed,
			Code:    "method_not_allowed",
			Message: "This route does not accept that method",
		}
	case http.StatusConflict:
		return &APIError{
			status:  http.StatusConflict,
			Code:    "conflict",
			Message: fallbackMessage(msg, "Conflict"),
		}
	case http.StatusTooManyRequests:
		return &APIError{
			status:  http.StatusTooManyRequests,
			Code:    "rate_limited",
			Message: fallbackMessage(msg, "Too many requests. Try again shortly"),
		}
	case http.StatusUnsupportedMediaType:
		return &APIError{
			status:  http.StatusBadRequest,
			Code:    "invalid_input",
			Message: "Content-Type must be application/json",
		}
	default:
		if status >= 500 {
			return &APIError{
				status:  http.StatusInternalServerError,
				Code:    "internal_error",
				Message: "An unexpected error occurred",
			}
		}
		return &APIError{
			status:  status,
			Code:    "invalid_input",
			Message: fallbackMessage(msg, "Invalid request"),
		}
	}
}

func extractHumaDetails(errs []error) []domain.Detail {
	var details []domain.Detail
	for _, err := range errs {
		var ed *huma.ErrorDetail
		if !errors.As(err, &ed) || ed == nil {
			continue
		}
		field, index := splitHumaIndex(normalizeHumaLocation(ed.Location))
		message := ed.Message
		if missing, ok := extractRequiredPropertyName(ed.Message); ok {
			// Keep merge.conflict_resolutions as the reported field so omitted entry_id matches empty entry_id (rest-routes 8.4).
			if field == "merge.conflict_resolutions" && missing == "entry_id" {
				message = "entry_id is required"
			} else {
				field = strings.TrimPrefix(field+"."+missing, ".")
				message = "Required"
			}
		}
		if field == "" {
			continue
		}
		details = append(details, domain.Detail{
			Field:   field,
			Index:   index,
			Message: message,
		})
	}
	return details
}

func extractRequiredPropertyName(msg string) (string, bool) {
	const prefix = "expected required property "
	const suffix = " to be present"
	if strings.HasPrefix(msg, prefix) && strings.HasSuffix(msg, suffix) {
		name := strings.TrimSuffix(strings.TrimPrefix(msg, prefix), suffix)
		if name != "" {
			return name, true
		}
	}
	return "", false
}

// splitHumaIndex turns a Huma path such as links[1].url into the contract form:
// field links.url with index 1 (errors.v1 details). Only the first list index is reported.
func splitHumaIndex(loc string) (string, *int) {
	var index *int
	var b strings.Builder
	for i := 0; i < len(loc); i++ {
		if loc[i] != '[' {
			b.WriteByte(loc[i])
			continue
		}
		end := strings.IndexByte(loc[i:], ']')
		if end < 0 {
			b.WriteString(loc[i:])
			break
		}
		if n, err := strconv.Atoi(loc[i+1 : i+end]); err == nil && index == nil {
			index = &n
		}
		i += end
	}
	return b.String(), index
}

func normalizeHumaLocation(loc string) string {
	loc = strings.TrimPrefix(strings.TrimPrefix(loc, "body."), "query.")
	if loc == "body" {
		return ""
	}
	return loc
}

func fallbackMessage(msg, fallback string) string {
	if strings.TrimSpace(msg) != "" {
		return msg
	}
	return fallback
}

// writeError writes the error envelope shared by REST and MCP for rejections made outside Huma.
func writeError(w http.ResponseWriter, status int, code, message string, details ...domain.Detail) {
	writeJSON(w, status, APIError{
		Code:    code,
		Message: message,
		Details: details,
	})
}

func mapDomainError(ctx context.Context, logger *slog.Logger, err error, unauthorizedMsg string) *APIError {
	if err == nil {
		return nil
	}

	var domErr *domain.Error
	if errors.As(err, &domErr) {
		if domErr.Code == "internal_error" && logger != nil {
			logger.LogAttrs(ctx, slog.LevelError, "internal error",
				slog.String("request_id", requestIDFromContext(ctx)),
				slog.Any("error", err),
			)
		}
		apiErr := &APIError{
			status:  statusForCode(domErr.Code),
			Code:    domErr.Code,
			Message: domErr.Message,
			Details: domErr.Details,
		}
		if (domErr.Code == "rate_limited" || domErr.Code == "busy") &&
			len(domErr.Details) > 0 && domErr.Details[0].RetryAfterS != nil {
			apiErr.headers = http.Header{
				"Retry-After": []string{strconv.Itoa(*domErr.Details[0].RetryAfterS)},
			}
		}
		return apiErr
	}

	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		return &APIError{
			status:  http.StatusBadRequest,
			Code:    "invalid_input",
			Message: "Some fields are not valid",
		}
	case errors.Is(err, domain.ErrUnauthorized):
		return &APIError{
			status:  http.StatusUnauthorized,
			Code:    "unauthorized",
			Message: fallbackMessage(unauthorizedMsg, "Sign in to continue"),
		}
	case errors.Is(err, domain.ErrForbidden):
		return &APIError{
			status:  http.StatusForbidden,
			Code:    "forbidden",
			Message: "You do not have access to this",
		}
	case errors.Is(err, domain.ErrNotFound):
		return &APIError{
			status:  http.StatusNotFound,
			Code:    "not_found",
			Message: "Not found",
		}
	case errors.Is(err, domain.ErrConflict):
		return &APIError{
			status:  http.StatusConflict,
			Code:    "conflict",
			Message: "Conflict",
		}
	default:
		if logger != nil {
			logger.LogAttrs(ctx, slog.LevelError, "internal error",
				slog.String("request_id", requestIDFromContext(ctx)),
				slog.Any("error", err),
			)
		}
		return &APIError{
			status:  http.StatusInternalServerError,
			Code:    "internal_error",
			Message: "An unexpected error occurred",
		}
	}
}

func statusForCode(code string) int {
	switch code {
	case "invalid_input", "unsupported_schema_version", "unsupported_field":
		return http.StatusBadRequest
	case "unauthorized":
		return http.StatusUnauthorized
	case "forbidden":
		return http.StatusForbidden
	case "not_found":
		return http.StatusNotFound
	case "method_not_allowed":
		return http.StatusMethodNotAllowed
	case "conflict", "idempotency_key_reused":
		return http.StatusConflict
	case "misdirected_request":
		return http.StatusMisdirectedRequest
	case "rate_limited":
		return http.StatusTooManyRequests
	case "busy":
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
