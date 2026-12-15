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
