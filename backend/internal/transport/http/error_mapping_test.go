package httptransport

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestPreviewErrorsMapToContractStatuses(t *testing.T) {
	superseded := mapDomainError(t.Context(), nil, fmt.Errorf("previewing: %w", domain.PreviewSuperseded()), "")
	if superseded.status != http.StatusConflict || superseded.Code != "conflict" ||
		superseded.Message != "Preview was replaced by a newer request" ||
		len(superseded.Details) != 1 || superseded.Details[0].Field != "draft_id" ||
		superseded.Details[0].Message != "preview superseded by a newer request" {
		t.Fatalf("superseded mapping = %+v", superseded)
	}
	if superseded.headers.Get("Retry-After") != "" {
		t.Fatalf("superseded Retry-After = %q", superseded.headers.Get("Retry-After"))
	}
	if !errors.Is(domain.PreviewSuperseded(), domain.ErrConflict) {
		t.Fatal("PreviewSuperseded no longer wraps ErrConflict")
	}

	busy := mapDomainError(t.Context(), nil, domain.PreviewBusy(5), "")
	if busy.status != http.StatusServiceUnavailable || busy.Code != "busy" ||
		busy.Message != "Preview queue is full. Try again shortly" ||
		busy.headers.Get("Retry-After") != "5" ||
		len(busy.Details) != 1 || busy.Details[0].RetryAfterS == nil || *busy.Details[0].RetryAfterS != 5 {
		t.Fatalf("busy mapping = %+v headers=%v", busy, busy.headers)
	}
}
