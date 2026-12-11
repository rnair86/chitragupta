package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// goSteps are the migrations written in Go. They share one number sequence with migrations/*.sql.
var goSteps = []step{
	{
		version: 4,
		run:     migrate0004DefaultSections,
	},
}

// migrate0004DefaultSections seeds the ten standard Master Profile sections for every existing
// non-admin user created before Phase 4.
func migrate0004DefaultSections(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM users WHERE role = ? ORDER BY created_at ASC, id ASC`, string(domain.RoleUser))
	if err != nil {
		return fmt.Errorf("listing non-admin users for default sections: %w", err)
	}
	var userIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("scanning user id: %w", err)
		}
		userIDs = append(userIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterating non-admin users: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("closing user rows: %w", err)
	}

	w := writer{reader{tx}}
	for _, userID := range userIDs {
		for _, sec := range domain.NewDefaultSectionsForUser(userID) {
			if err := w.CreateProfileSection(ctx, sec); err != nil {
				return fmt.Errorf("seeding default section %q for user %s: %w", sec.Slug, userID, err)
			}
		}
	}
	return nil
}
