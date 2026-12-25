package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const documentColumns = `SELECT id, user_id, kind, title, company, role, jd_text, template_id, template_version,
	theme_overrides_json, version, updated_at FROM documents `

func scanDocument(row interface{ Scan(...any) error }) (domain.Document, error) {
	var d domain.Document
	var updatedAt int64
	err := row.Scan(&d.ID, &d.UserID, &d.Kind, &d.Title, &d.Company, &d.Role, &d.JDText, &d.TemplateID, &d.TemplateVersion,
		&d.ThemeOverridesJSON, &d.Version, &updatedAt)
	d.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	return d, err
}

func (r reader) DocumentByID(ctx context.Context, userID, documentID string) (domain.Document, error) {
	d, err := scanDocument(r.q.QueryRowContext(ctx, documentColumns+`WHERE id = ? AND user_id = ?`, documentID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Document{}, fmt.Errorf("reading document: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.Document{}, fmt.Errorf("reading document: %w", err)
	}
	return d, nil
}

func (r reader) ListDocuments(ctx context.Context, userID string) ([]domain.Document, error) {
	rows, err := r.q.QueryContext(ctx, documentColumns+`WHERE user_id = ? ORDER BY updated_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing documents: %w", err)
	}
	defer rows.Close()
	var documents []domain.Document
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, fmt.Errorf("listing documents: %w", err)
		}
		documents = append(documents, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing documents: %w", err)
	}
	return documents, nil
}

// revisionColumns leaves content and theme to the query, so a list does not load them.
const revisionColumns = `v.id, v.document_id, v.version, v.content_schema_version, v.template_id,
	v.template_version, COALESCE(v.source_profile_revision_id, ''), v.created_by,
	COALESCE(v.api_token_id, ''), COALESCE(t.name, ''), v.created_at,
	COALESCE(v.request_key, ''), COALESCE(v.request_hash, '')`

const revisionJoins = ` FROM document_revisions v
	JOIN documents d ON d.id = v.document_id
	LEFT JOIN api_tokens t ON t.id = v.api_token_id AND t.user_id = d.user_id `

func scanRevision(row interface{ Scan(...any) error }, content ...any) (domain.DocumentRevision, error) {
	var rev domain.DocumentRevision
	var createdAt int64
	err := row.Scan(append([]any{&rev.ID, &rev.DocumentID, &rev.Version, &rev.ContentSchemaVersion, &rev.TemplateID,
		&rev.TemplateVersion, &rev.SourceProfileRevisionID, &rev.CreatedBy,
		&rev.APITokenID, &rev.APITokenName, &createdAt, &rev.RequestKey, &rev.RequestHash}, content...)...)
	rev.CreatedAt = time.UnixMilli(createdAt).UTC()
	return rev, err
}

// revisionWithContent selects a whole revision, in the order readRevision scans it.
const revisionWithContent = `SELECT ` + revisionColumns + `, v.content_json, v.theme_snapshot_json,
	COALESCE(v.theme_overrides_json, '')` + revisionJoins

const revisionByRequestKey = revisionWithContent + `WHERE v.request_key = ? AND d.user_id = ?`

func readRevision(row interface{ Scan(...any) error }) (domain.DocumentRevision, error) {
	var content, theme, overrides string
	rev, err := scanRevision(row, &content, &theme, &overrides)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DocumentRevision{}, fmt.Errorf("reading document revision: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.DocumentRevision{}, fmt.Errorf("reading document revision: %w", err)
	}
	rev.ContentJSON, rev.ThemeSnapshotJSON, rev.ThemeOverridesJSON = content, theme, overrides
	return rev, nil
}

func (r reader) DocumentRevision(ctx context.Context, userID, documentID string, version int) (domain.DocumentRevision, error) {
	return readRevision(r.q.QueryRowContext(ctx,
		revisionWithContent+`WHERE d.id = ? AND d.user_id = ? AND v.version = ?`, documentID, userID, version))
}

func (r reader) DocumentRevisionByRequestKey(ctx context.Context, userID, requestKey string) (domain.DocumentRevision, error) {
	return readRevision(r.q.QueryRowContext(ctx, revisionByRequestKey, requestKey, userID))
}

func (r reader) ListDocumentRevisions(ctx context.Context, userID, documentID string) ([]domain.DocumentRevision, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT `+revisionColumns+revisionJoins+`WHERE d.id = ? AND d.user_id = ? ORDER BY v.version DESC`,
		documentID, userID)
	if err != nil {
		return nil, fmt.Errorf("listing document revisions: %w", err)
	}
	defer rows.Close()
	var revisions []domain.DocumentRevision
	for rows.Next() {
		rev, err := scanRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("listing document revisions: %w", err)
		}
		revisions = append(revisions, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing document revisions: %w", err)
	}
	return revisions, nil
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
		UPDATE documents SET title = ?, company = ?, role = ?, jd_text = ?, template_id = ?, template_version = ?,
			theme_overrides_json = ?, version = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		d.Title, d.Company, d.Role, d.JDText, d.TemplateID, d.TemplateVersion, d.ThemeOverridesJSON, d.Version, d.UpdatedAt.UTC().UnixMilli(), d.ID, d.UserID)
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
			api_token_id, created_at, request_key, request_hash, theme_overrides_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, NULLIF(?, ''), ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`,
		rev.ID, rev.DocumentID, rev.Version, rev.ContentJSON, rev.ContentSchemaVersion, rev.TemplateID,
		rev.TemplateVersion, rev.ThemeSnapshotJSON, rev.SourceProfileRevisionID, rev.CreatedBy,
		rev.APITokenID, rev.CreatedAt.UTC().UnixMilli(), rev.RequestKey, rev.RequestHash, rev.ThemeOverridesJSON)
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
