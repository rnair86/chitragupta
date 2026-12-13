package sqlite

import (
	"context"
	"fmt"
)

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
