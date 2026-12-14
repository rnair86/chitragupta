package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) IdempotencyRecord(ctx context.Context, apiTokenID, key string) (domain.IdempotencyRecord, error) {
	rec := domain.IdempotencyRecord{APITokenID: apiTokenID, Key: key}
	var createdAt int64
	err := r.q.QueryRowContext(ctx,
		`SELECT tool, request_hash, response, created_at FROM idempotency_keys WHERE api_token_id = ? AND key = ?`,
		apiTokenID, key,
	).Scan(&rec.Tool, &rec.RequestHash, &rec.Response, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.IdempotencyRecord{}, fmt.Errorf("reading idempotency key: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.IdempotencyRecord{}, fmt.Errorf("reading idempotency key: %w", err)
	}
	rec.CreatedAt = time.UnixMilli(createdAt).UTC()
	return rec, nil
}

func (w writer) SaveIdempotencyRecord(ctx context.Context, rec domain.IdempotencyRecord) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO idempotency_keys (api_token_id, key, tool, request_hash, response, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (api_token_id, key) DO UPDATE SET tool = excluded.tool, request_hash = excluded.request_hash,
			response = excluded.response, created_at = excluded.created_at`,
		rec.APITokenID, rec.Key, rec.Tool, rec.RequestHash, string(rec.Response), rec.CreatedAt.UTC().UnixMilli())
	if err != nil {
		return fmt.Errorf("saving idempotency key: %w", err)
	}
	return nil
}

func (w writer) DeleteExpiredIdempotencyKeys(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	res, err := w.q.ExecContext(ctx, `
		DELETE FROM idempotency_keys WHERE rowid IN
			(SELECT rowid FROM idempotency_keys WHERE created_at <= ? ORDER BY created_at LIMIT ?)`,
		cutoff.UTC().UnixMilli(), limit)
	if err != nil {
		return 0, fmt.Errorf("deleting expired idempotency keys: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("deleting expired idempotency keys: %w", err)
	}
	return n, nil
}

// DeleteUserIdempotencyKeys removes the keys held by the user's API tokens, so it runs before
// the tokens are deleted.
func (w writer) DeleteUserIdempotencyKeys(ctx context.Context, userID string) error {
	_, err := w.q.ExecContext(ctx,
		`DELETE FROM idempotency_keys WHERE api_token_id IN (SELECT id FROM api_tokens WHERE user_id = ?)`, userID)
	if err != nil {
		return fmt.Errorf("deleting user idempotency keys: %w", err)
	}
	return nil
}
