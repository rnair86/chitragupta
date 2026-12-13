package sqlite

import (
	"context"
	"fmt"
)

// DeleteUserDocuments removes the user's documents and their revisions.
func (w writer) DeleteUserDocuments(ctx context.Context, userID string) error {
	for _, query := range []string{
		`DELETE FROM document_revisions WHERE document_id IN (SELECT id FROM documents WHERE user_id = ?)`,
		`DELETE FROM documents WHERE user_id = ?`,
	} {
		if _, err := w.q.ExecContext(ctx, query, userID); err != nil {
			return fmt.Errorf("deleting user documents: %w", err)
		}
	}
	return nil
}
