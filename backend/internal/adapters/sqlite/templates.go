package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) TemplateByBuiltinKey(ctx context.Context, builtinKey string) (domain.Template, error) {
	return scanTemplate(r.q.QueryRowContext(ctx, templateColumns+`WHERE builtin_key = ?`, builtinKey))
}

func (r reader) TemplateByID(ctx context.Context, templateID string) (domain.Template, error) {
	return scanTemplate(r.q.QueryRowContext(ctx, templateColumns+`WHERE id = ?`, templateID))
}

const templateColumns = `SELECT id, COALESCE(builtin_key, ''), COALESCE(owner_user_id, ''), kind, name, visibility FROM templates `

func scanTemplate(row *sql.Row) (domain.Template, error) {
	var t domain.Template
	err := row.Scan(&t.ID, &t.BuiltinKey, &t.OwnerUserID, &t.Kind, &t.Name, &t.Visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Template{}, fmt.Errorf("reading template: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.Template{}, fmt.Errorf("reading template: %w", err)
	}
	return t, nil
}

const templateVersionColumns = `SELECT template_id, version, source_hash, default_theme_json, created_at FROM template_versions `

func (r reader) LatestTemplateVersion(ctx context.Context, templateID string) (domain.TemplateVersion, error) {
	return scanTemplateVersion(r.q.QueryRowContext(ctx,
		templateVersionColumns+`WHERE template_id = ? ORDER BY version DESC LIMIT 1`, templateID))
}

func (r reader) TemplateVersion(ctx context.Context, templateID string, version int) (domain.TemplateVersion, error) {
	return scanTemplateVersion(r.q.QueryRowContext(ctx,
		templateVersionColumns+`WHERE template_id = ? AND version = ?`, templateID, version))
}

func scanTemplateVersion(row *sql.Row) (domain.TemplateVersion, error) {
	var v domain.TemplateVersion
	var createdAt int64
	err := row.Scan(&v.TemplateID, &v.Version, &v.SourceHash, &v.DefaultThemeJSON, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TemplateVersion{}, fmt.Errorf("reading template version: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.TemplateVersion{}, fmt.Errorf("reading template version: %w", err)
	}
	v.CreatedAt = time.UnixMilli(createdAt).UTC()
	return v, nil
}

func (r reader) TemplateSource(ctx context.Context, hash string) (string, error) {
	var source string
	err := r.q.QueryRowContext(ctx, `SELECT source FROM template_sources WHERE hash = ?`, hash).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("reading template source: %w", domain.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("reading template source: %w", err)
	}
	return source, nil
}

func (w writer) CreateTemplate(ctx context.Context, t domain.Template) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO templates (id, builtin_key, owner_user_id, kind, name, visibility)
		VALUES (?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)`,
		t.ID, t.BuiltinKey, t.OwnerUserID, t.Kind, t.Name, t.Visibility,
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating template: %w", domain.ErrConflict)
		}
		return fmt.Errorf("creating template: %w", err)
	}
	return nil
}

// SaveTemplateSource stores source text once; a hash that is already stored keeps its row.
func (w writer) SaveTemplateSource(ctx context.Context, hash, source string) error {
	_, err := w.q.ExecContext(ctx,
		`INSERT INTO template_sources (hash, source) VALUES (?, ?) ON CONFLICT (hash) DO NOTHING`, hash, source)
	if err != nil {
		return fmt.Errorf("saving template source: %w", err)
	}
	return nil
}

func (w writer) CreateTemplateVersion(ctx context.Context, v domain.TemplateVersion) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO template_versions (template_id, version, source_hash, default_theme_json, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		v.TemplateID, v.Version, v.SourceHash, v.DefaultThemeJSON, v.CreatedAt.UTC().UnixMilli(),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating template version: %w", domain.ErrConflict)
		}
		return fmt.Errorf("creating template version: %w", err)
	}
	return nil
}

// DeleteUserTemplates removes the user's own templates and any source text left without a version.
func (w writer) DeleteUserTemplates(ctx context.Context, userID string) error {
	for _, query := range []string{
		`DELETE FROM template_versions WHERE template_id IN (SELECT id FROM templates WHERE owner_user_id = ?1)`,
		`DELETE FROM templates WHERE owner_user_id = ?1`,
	} {
		if _, err := w.q.ExecContext(ctx, query, userID); err != nil {
			return fmt.Errorf("deleting user templates: %w", err)
		}
	}
	if _, err := w.q.ExecContext(ctx, `DELETE FROM template_sources WHERE NOT EXISTS (SELECT 1 FROM template_versions v WHERE v.source_hash = template_sources.hash)`); err != nil {
		return fmt.Errorf("deleting unused template sources: %w", err)
	}
	return nil
}
