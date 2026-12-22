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

// recordedTime rounds up to the milliseconds storage keeps, so a key never expires early.
func recordedTime(now time.Time) time.Time {
	return now.Add(time.Millisecond - 1).Truncate(time.Millisecond)
}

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
	if now.Sub(record.CreatedAt) >= a.idempotencyTTL {
		return nil, nil
	}
	if record.Tool != tool || record.RequestHash != requestHash {
		return nil, &domain.Error{Code: "idempotency_key_reused", Message: "This idempotency key was already used with a different request"}
	}
	return record.Response, nil
}

// keyedWrite answers a repeated call from its record. Otherwise it runs write and, when that succeeds,
// records the answer in the same transaction. An empty record.Key runs write alone.
func (a *App) keyedWrite(ctx context.Context, tx domain.Tx, record domain.IdempotencyRecord, now time.Time, write func() ([]byte, error)) ([]byte, error) {
	if record.Key == "" {
		return write()
	}
	replay, err := a.replayed(ctx, tx, record.APITokenID, record.Key, record.Tool, record.RequestHash, now)
	if err != nil || replay != nil {
		return replay, err
	}
	if record.Response, err = write(); err != nil {
		return nil, err
	}
	record.CreatedAt = recordedTime(now)
	if err := tx.SaveIdempotencyRecord(ctx, record); err != nil {
		return nil, err
	}
	return record.Response, nil
}

// CleanupExpiredIdempotencyKeys deletes expired records in bounded 500-row transactions until
// none are left.
func (a *App) CleanupExpiredIdempotencyKeys(ctx context.Context) (int64, error) {
	total, err := a.deleteInBatches(ctx, func(tx domain.Tx) (int64, error) {
		return tx.DeleteExpiredIdempotencyKeys(ctx, a.now().UTC().Add(-a.idempotencyTTL), maintenanceBatchSize)
	})
	if err != nil {
		return total, fmt.Errorf("cleaning expired idempotency keys: %w", err)
	}
	return total, nil
}
