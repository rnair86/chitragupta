package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) DocumentByID(ctx context.Context, userID, documentID string) (domain.Document, error) {
	var d domain.Document
	var updatedAt int64
	err := r.q.QueryRowContext(ctx, `
		SELECT id, user_id, kind, title, company, role, jd_text, template_id, template_version,
			theme_overrides_json, version, updated_at
		FROM documents WHERE id = ? AND user_id = ?`, documentID, userID,
	).Scan(&d.ID, &d.UserID, &d.Kind, &d.Title, &d.Company, &d.Role, &d.JDText, &d.TemplateID, &d.TemplateVersion,
		&d.ThemeOverridesJSON, &d.Version, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Document{}, fmt.Errorf("reading document: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.Document{}, fmt.Errorf("reading document: %w", err)
	}
	d.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	return d, nil
}

func (r reader) DocumentRevision(ctx context.Context, userID, documentID string, version int) (domain.DocumentRevision, error) {
	var rev domain.DocumentRevision
	var createdAt int64
	err := r.q.QueryRowContext(ctx, `
		SELECT v.id, v.document_id, v.version, v.content_json, v.content_schema_version, v.template_id,
			v.template_version, v.theme_snapshot_json, COALESCE(v.source_profile_revision_id, ''),
			v.created_by, COALESCE(v.api_token_id, ''), v.created_at
		FROM document_revisions v JOIN documents d ON d.id = v.document_id
		WHERE d.id = ? AND d.user_id = ? AND v.version = ?`, documentID, userID, version,
	).Scan(&rev.ID, &rev.DocumentID, &rev.Version, &rev.ContentJSON, &rev.ContentSchemaVersion, &rev.TemplateID,
		&rev.TemplateVersion, &rev.ThemeSnapshotJSON, &rev.SourceProfileRevisionID,
		&rev.CreatedBy, &rev.APITokenID, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DocumentRevision{}, fmt.Errorf("reading document revision: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.DocumentRevision{}, fmt.Errorf("reading document revision: %w", err)
	}
	rev.CreatedAt = time.UnixMilli(createdAt).UTC()
	return rev, nil
}

func (w writer) CreateDocument(ctx context.Context, d domain.Document) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO documents (id, user_id, kind, title, company, role, jd_text, template_id, template_version,
			theme_overrides_json, version, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.UserID, d.Kind, d.Title, d.Company, d.Role, d.JDText, d.TemplateID, d.TemplateVersion,
		d.ThemeOverridesJSON, d.Version, d.UpdatedAt.UTC().UnixMilli())
	if err != nil {
		return fmt.Errorf("creating document: %w", err)
	}
	return nil
}

func (w writer) UpdateDocument(ctx context.Context, d domain.Document) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE documents SET title = ?, company = ?, role = ?, jd_text = ?, version = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		d.Title, d.Company, d.Role, d.JDText, d.Version, d.UpdatedAt.UTC().UnixMilli(), d.ID, d.UserID)
	if err != nil {
		return fmt.Errorf("updating document: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("updating document: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("updating document: %w", domain.ErrNotFound)
	}
	return nil
}

func (w writer) CreateDocumentRevision(ctx context.Context, rev domain.DocumentRevision) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO document_revisions (id, document_id, version, content_json, content_schema_version,
			template_id, template_version, theme_snapshot_json, source_profile_revision_id, created_by,
			api_token_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, NULLIF(?, ''), ?)`,
		rev.ID, rev.DocumentID, rev.Version, rev.ContentJSON, rev.ContentSchemaVersion, rev.TemplateID,
		rev.TemplateVersion, rev.ThemeSnapshotJSON, rev.SourceProfileRevisionID, rev.CreatedBy,
		rev.APITokenID, rev.CreatedAt.UTC().UnixMilli())
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating document revision: %w", domain.ErrConflict)
		}
		return fmt.Errorf("creating document revision: %w", err)
	}
	return nil
}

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
