package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) ArtifactByRevision(ctx context.Context, revisionID, format string) (domain.Artifact, error) {
	a := domain.Artifact{RevisionID: revisionID, Format: format}
	var createdAt int64
	err := r.q.QueryRowContext(ctx, `SELECT bytes, sha256, size_bytes, typst_version, font_fingerprint, created_at
		FROM document_artifacts WHERE document_revision_id = ? AND format = ?`, revisionID, format).
		Scan(&a.Bytes, &a.SHA256, &a.Size, &a.TypstVersion, &a.FontFingerprint, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Artifact{}, fmt.Errorf("reading artifact: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("reading artifact: %w", err)
	}
	a.CreatedAt = time.UnixMilli(createdAt).UTC()
	return a, nil
}

func (r reader) ArtifactMetaByRevision(ctx context.Context, revisionID, format string) (domain.Artifact, error) {
	a := domain.Artifact{RevisionID: revisionID, Format: format}
	var createdAt int64
	err := r.q.QueryRowContext(ctx, `SELECT sha256, size_bytes, typst_version, font_fingerprint, created_at
		FROM document_artifacts WHERE document_revision_id = ? AND format = ?`, revisionID, format).
		Scan(&a.SHA256, &a.Size, &a.TypstVersion, &a.FontFingerprint, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Artifact{}, fmt.Errorf("reading artifact: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("reading artifact: %w", err)
	}
	a.CreatedAt = time.UnixMilli(createdAt).UTC()
	return a, nil
}

func (w writer) SaveArtifact(ctx context.Context, a domain.Artifact) error {
	_, err := w.q.ExecContext(ctx, `INSERT INTO document_artifacts
		(document_revision_id, format, bytes, sha256, size_bytes, typst_version, font_fingerprint, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (document_revision_id, format) DO NOTHING`,
		a.RevisionID, a.Format, a.Bytes, a.SHA256, a.Size, a.TypstVersion, a.FontFingerprint, a.CreatedAt.UTC().UnixMilli())
	if err != nil {
		return fmt.Errorf("saving artifact: %w", err)
	}
	return nil
}

func (w writer) DeleteUserArtifacts(ctx context.Context, userID string) error {
	_, err := w.q.ExecContext(ctx, `DELETE FROM document_artifacts WHERE document_revision_id IN
		(SELECT v.id FROM document_revisions v JOIN documents d ON d.id = v.document_id WHERE d.user_id = ?)`, userID)
	if err != nil {
		return fmt.Errorf("deleting user artifacts: %w", err)
	}
	return nil
}
