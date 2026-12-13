package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) LatestProfileRevision(ctx context.Context, userID string) (domain.ProfileRevision, error) {
	var (
		rev        domain.ProfileRevision
		apiTokenID sql.NullString
		createdMs  int64
	)
	err := r.q.QueryRowContext(ctx, `
		SELECT id, user_id, version, snapshot_json, snapshot_schema_version,
		       content_hash, created_by, api_token_id, change_summary, created_at
		FROM profile_revisions
		WHERE user_id = ?
		ORDER BY version DESC
		LIMIT 1`, userID).Scan(
		&rev.ID, &rev.UserID, &rev.Version, &rev.SnapshotJSON, &rev.SnapshotSchemaVersion,
		&rev.ContentHash, &rev.CreatedBy, &apiTokenID, &rev.ChangeSummary, &createdMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProfileRevision{}, fmt.Errorf("reading the latest profile revision for user %s: %w", userID, domain.ErrNotFound)
	}
	if err != nil {
		return domain.ProfileRevision{}, fmt.Errorf("reading the latest profile revision for user %s: %w", userID, err)
	}
	if apiTokenID.Valid {
		rev.APITokenID = &apiTokenID.String
	}
	rev.CreatedAt = time.UnixMilli(createdMs).UTC()
	return rev, nil
}

func (w writer) CreateProfileRevision(ctx context.Context, rev domain.ProfileRevision) error {
	var apiTokenID any
	if rev.APITokenID != nil {
		apiTokenID = *rev.APITokenID
	}
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO profile_revisions (
			id, user_id, version, snapshot_json, snapshot_schema_version,
			content_hash, created_by, api_token_id, change_summary, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rev.ID,
		rev.UserID,
		rev.Version,
		rev.SnapshotJSON,
		rev.SnapshotSchemaVersion,
		rev.ContentHash,
		rev.CreatedBy,
		apiTokenID,
		rev.ChangeSummary,
		rev.CreatedAt.UTC().UnixMilli(),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating profile revision v%d for user %s: %w", rev.Version, rev.UserID, domain.ErrConflict)
		}
		return fmt.Errorf("creating profile revision v%d for user %s: %w", rev.Version, rev.UserID, err)
	}
	return nil
}

func (w writer) DeleteUserProfileRevisions(ctx context.Context, userID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM profile_revisions WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("deleting profile revisions for user %s: %w", userID, err)
	}
	return nil
}
