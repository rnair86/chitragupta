package domain_test

import (
	"errors"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestRetryErrorsCarryTheDelay(t *testing.T) {
	for code, err := range map[string]*domain.Error{
		domain.CodeRateLimited: domain.RateLimited(12),
		domain.CodeBusy:        domain.Busy(5),
	} {
		var got *domain.Error
		if !errors.As(err, &got) || got.Code != code {
			t.Fatalf("%s: code = %v", code, err)
		}
		if len(got.Details) != 1 || got.Details[0].RetryAfterS == nil || *got.Details[0].RetryAfterS < 5 {
			t.Errorf("%s: details = %+v", code, got.Details)
		}
	}
}

func TestPreviewSupersededWrapsConflictOnDraftID(t *testing.T) {
	err := domain.PreviewSuperseded()
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err = %v, want it to wrap ErrConflict", err)
	}
	var got *domain.Error
	if !errors.As(err, &got) {
		t.Fatalf("err = %v, want a coded domain.Error", err)
	}
	if got.Code != "conflict" {
		t.Errorf("code = %q, want conflict", got.Code)
	}
	if got.Message != "Preview was replaced by a newer request" {
		t.Errorf("message = %q", got.Message)
	}
	if len(got.Details) != 1 || got.Details[0].Field != "draft_id" || got.Details[0].Message != "preview superseded by a newer request" {
		t.Errorf("details = %+v", got.Details)
	}
}

func TestPreviewBusyCarriesTheDelay(t *testing.T) {
	de := domain.PreviewBusy(7)
	if de.Code != domain.CodeBusy {
		t.Errorf("code = %q, want %q", de.Code, domain.CodeBusy)
	}
	if de.Message != "Preview queue is full. Try again shortly" {
		t.Errorf("message = %q", de.Message)
	}
	if len(de.Details) != 1 || de.Details[0].RetryAfterS == nil || *de.Details[0].RetryAfterS != 7 {
		t.Errorf("details = %+v", de.Details)
	}
	if got := domain.PreviewBusy(0); len(got.Details) != 1 || got.Details[0].RetryAfterS == nil || *got.Details[0].RetryAfterS != 1 {
		t.Errorf("zero delay details = %+v", got.Details)
	}
}
