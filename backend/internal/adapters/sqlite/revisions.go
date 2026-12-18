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

// Two fixed statements, not one with a nullable bound: "? IS NULL OR version < ?" keeps SQLite from
// seeking the (user_id, version) index range, so deep pages would scan past every newer revision.
const (
	listRevisionsSelect = `
		SELECT pr.id, pr.version, pr.created_at, pr.created_by, pr.api_token_id, t.name, pr.change_summary
		FROM profile_revisions pr
		LEFT JOIN api_tokens t ON t.id = pr.api_token_id AND t.user_id = pr.user_id`
	listRevisionsFirstPage = listRevisionsSelect + `
		WHERE pr.user_id = ?
		ORDER BY pr.version DESC
		LIMIT ?`
	listRevisionsBefore = listRevisionsSelect + `
		WHERE pr.user_id = ? AND pr.version < ?
		ORDER BY pr.version DESC
		LIMIT ?`
)

func (r reader) ListProfileRevisions(ctx context.Context, userID string, beforeVersion *int, limit int) ([]domain.ProfileRevisionSummary, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if beforeVersion == nil {
		rows, err = r.q.QueryContext(ctx, listRevisionsFirstPage, userID, limit)
	} else {
		rows, err = r.q.QueryContext(ctx, listRevisionsBefore, userID, *beforeVersion, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("listing profile revisions for user %s: %w", userID, err)
	}
	defer rows.Close()

	out := []domain.ProfileRevisionSummary{}
	for rows.Next() {
		s, err := scanProfileRevisionSummary(rows)
		if err != nil {
			return nil, fmt.Errorf("listing profile revisions for user %s: %w", userID, err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing profile revisions for user %s: %w", userID, err)
	}
	return out, nil
}

func (r reader) GetProfileRevision(ctx context.Context, userID, revisionID string) (domain.ProfileRevisionDetail, error) {
	row := r.q.QueryRowContext(ctx, `
		SELECT pr.id, pr.version, pr.created_at, pr.created_by, pr.api_token_id, t.name, pr.change_summary,
		       pr.snapshot_json, pr.snapshot_schema_version
		FROM profile_revisions pr
		LEFT JOIN api_tokens t ON t.id = pr.api_token_id AND t.user_id = pr.user_id
		WHERE pr.user_id = ? AND pr.id = ?`, userID, revisionID)
	var d domain.ProfileRevisionDetail
	err := scanProfileRevision(row, &d.ProfileRevisionSummary, &d.SnapshotJSON, &d.SnapshotSchemaVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProfileRevisionDetail{}, fmt.Errorf("reading profile revision %s: %w", revisionID, domain.ErrNotFound)
	}
	if err != nil {
		return domain.ProfileRevisionDetail{}, fmt.Errorf("reading profile revision %s: %w", revisionID, err)
	}
	return d, nil
}

func scanProfileRevisionSummary(row rowScanner) (domain.ProfileRevisionSummary, error) {
	var s domain.ProfileRevisionSummary
	err := scanProfileRevision(row, &s)
	return s, err
}

// scanProfileRevision scans the seven summary columns, then any extra destinations.
func scanProfileRevision(row rowScanner, s *domain.ProfileRevisionSummary, extra ...any) error {
	var (
		createdMs  int64
		apiTokenID sql.NullString
		tokenName  sql.NullString
	)
	dest := append([]any{&s.ID, &s.Version, &createdMs, &s.CreatedBy, &apiTokenID, &tokenName, &s.ChangeSummary}, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	if apiTokenID.Valid {
		s.APITokenID = &apiTokenID.String
	}
	if tokenName.Valid {
		s.TokenName = &tokenName.String
	}
	s.CreatedAt = time.UnixMilli(createdMs).UTC()
	return nil
}
