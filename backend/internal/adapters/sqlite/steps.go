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
// non-admin user created before Phase 4. The section list and SQL are frozen in this step so
// upgrades from schema 0002 remain deterministic even if live code evolves later.
func migrate0004DefaultSections(ctx context.Context, tx *sql.Tx) error {
	type defaultSectionRow struct {
		slug      string
		title     string
		entryType string
		sortOrder int
	}
	frozenDefaults := []defaultSectionRow{
		{slug: "work", title: "Work", entryType: "work", sortOrder: 0},
		{slug: "education", title: "Education", entryType: "education", sortOrder: 1},
		{slug: "projects", title: "Projects", entryType: "project", sortOrder: 2},
		{slug: "skills", title: "Skills", entryType: "skill", sortOrder: 3},
		{slug: "certificates", title: "Certificates", entryType: "certificate", sortOrder: 4},
		{slug: "awards", title: "Awards", entryType: "award", sortOrder: 5},
		{slug: "publications", title: "Publications", entryType: "publication", sortOrder: 6},
		{slug: "volunteer", title: "Volunteer", entryType: "volunteer", sortOrder: 7},
		{slug: "languages", title: "Languages", entryType: "language", sortOrder: 8},
		{slug: "interests", title: "Interests", entryType: "interest", sortOrder: 9},
	}

	rows, err := tx.QueryContext(ctx, `SELECT id FROM users WHERE role = 'user' ORDER BY created_at ASC, id ASC`)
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

	for _, userID := range userIDs {
		for _, sec := range frozenDefaults {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO profile_sections (id, user_id, slug, title, entry_type, sort_order, is_hidden, is_custom, deleted_at)
				VALUES (?, ?, ?, ?, ?, ?, 0, 0, NULL)`,
				domain.NewID(),
				userID,
				sec.slug,
				sec.title,
				sec.entryType,
				sec.sortOrder,
			)
			if err != nil {
				return fmt.Errorf("seeding default section %q for user %s: %w", sec.slug, userID, err)
			}
		}
	}
	return nil
}
