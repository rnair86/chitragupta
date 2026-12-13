package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// DefaultIdempotencyTTL is how long a write's answer is kept under its key (design 11.5).
const DefaultIdempotencyTTL = 24 * time.Hour

// Stored times are truncated to milliseconds, so a record can look up to 1 ms older than it is.
// Expiry waits that much longer to never drop a key early.
const storedTimeResolution = time.Millisecond

// replayed returns the stored response for a live record of the same request, nil when the key is
// unused or expired, and idempotency_key_reused for a different request.
func (a *App) replayed(ctx context.Context, tx domain.Tx, tokenID, key, tool, requestHash string, now time.Time) ([]byte, error) {
	record, err := tx.IdempotencyRecord(ctx, tokenID, key)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if now.Sub(record.CreatedAt) >= a.idempotencyTTL+storedTimeResolution {
		return nil, nil
	}
	if record.Tool != tool || record.RequestHash != requestHash {
		return nil, &domain.Error{Code: "idempotency_key_reused", Message: "This idempotency key was already used with a different request"}
	}
	return record.Response, nil
}

// CleanupExpiredIdempotencyKeys deletes expired records in bounded 500-row transactions until
// none are left.
func (a *App) CleanupExpiredIdempotencyKeys(ctx context.Context) (int64, error) {
	total, err := a.deleteInBatches(ctx, func(tx domain.Tx) (int64, error) {
		return tx.DeleteExpiredIdempotencyKeys(ctx, a.now().UTC().Add(-a.idempotencyTTL-storedTimeResolution), maintenanceBatchSize)
	})
	if err != nil {
		return total, fmt.Errorf("cleaning expired idempotency keys: %w", err)
	}
	return total, nil
}
