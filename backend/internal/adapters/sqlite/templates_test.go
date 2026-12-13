package sqlite_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestTemplateRepository(t *testing.T) {
	ctx := t.Context()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "templates.db"), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if _, err := store.TemplateByBuiltinKey(ctx, "resume-classic"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing template = %v, want ErrNotFound", err)
	}

	tmpl := domain.Template{
		ID: domain.NewID(), BuiltinKey: "resume-classic", Kind: domain.DocumentResume,
		Name: "Classic", Visibility: domain.TemplateShared,
	}
	created := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	v1 := domain.TemplateVersion{TemplateID: tmpl.ID, Version: 1, SourceHash: strings.Repeat("a", 64), DefaultThemeJSON: `{"n":1}`, CreatedAt: created}
	v2 := domain.TemplateVersion{TemplateID: tmpl.ID, Version: 2, SourceHash: strings.Repeat("b", 64), DefaultThemeJSON: `{"n":2}`, CreatedAt: created.Add(time.Minute)}
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateTemplate(ctx, tmpl); err != nil {
			return err
		}
		if _, err := tx.LatestTemplateVersion(ctx, tmpl.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("latest of a template without versions = %v, want ErrNotFound", err)
		}
		for _, src := range []struct{ hash, text string }{{v1.SourceHash, "A"}, {v2.SourceHash, "B"}, {v1.SourceHash, "A"}} {
			if err := tx.SaveTemplateSource(ctx, src.hash, src.text); err != nil {
				return err
			}
		}
		if err := tx.CreateTemplateVersion(ctx, v1); err != nil {
			return err
		}
		return tx.CreateTemplateVersion(ctx, v2)
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := store.TemplateByBuiltinKey(ctx, "resume-classic")
	if err != nil || got != tmpl {
		t.Errorf("template = %+v, %v, want %+v", got, err, tmpl)
	}
	latest, err := store.LatestTemplateVersion(ctx, tmpl.ID)
	if err != nil || latest != v2 {
		t.Errorf("latest = %+v, %v, want %+v", latest, err, v2)
	}
	first, err := store.TemplateVersion(ctx, tmpl.ID, 1)
	if err != nil || first != v1 {
		t.Errorf("version 1 = %+v, %v, want %+v", first, err, v1)
	}
	if _, err := store.TemplateVersion(ctx, tmpl.ID, 3); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("version 3 = %v, want ErrNotFound", err)
	}
	if source, err := store.TemplateSource(ctx, v1.SourceHash); err != nil || source != "A" {
		t.Errorf("source = %q, %v, want A", source, err)
	}
	if _, err := store.TemplateSource(ctx, strings.Repeat("c", 64)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing source = %v, want ErrNotFound", err)
	}

	for name, write := range map[string]func(domain.Tx) error{
		"repeated version":     func(tx domain.Tx) error { return tx.CreateTemplateVersion(ctx, v2) },
		"repeated builtin key": func(tx domain.Tx) error { dup := tmpl; dup.ID = domain.NewID(); return tx.CreateTemplate(ctx, dup) },
	} {
		if err := store.InTx(ctx, write); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s = %v, want ErrConflict", name, err)
		}
	}
}

// The schema is final when first created (design §4 rule 4), so its constraints are pinned here.
func TestDocumentSchemaConstraints(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "schema.db")
	store, err := sqlite.Open(ctx, path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	exec := func(query string) error {
		_, err := db.ExecContext(ctx, query)
		return err
	}
	hash := strings.Repeat("a", 64)
	for _, query := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u', 'member', 'hash', 'user', 1)`,
		`INSERT INTO api_tokens (id, user_id, name, token_hash, scopes_json, created_at) VALUES ('k', 'u', 'n', 'h', '[]', 1)`,
		`INSERT INTO template_sources (hash, source) VALUES ('` + hash + `', 'src')`,
		`INSERT INTO templates (id, builtin_key, kind, name, visibility) VALUES ('t', 'resume-classic', 'resume', 'Classic', 'shared')`,
		`INSERT INTO template_versions (template_id, version, source_hash, default_theme_json, created_at) VALUES ('t', 1, '` + hash + `', '{}', 1)`,
		`INSERT INTO documents (id, user_id, kind, title, template_id, template_version, version, updated_at) VALUES ('d', 'u', 'resume', 'T', 't', 1, 1, 1)`,
		`INSERT INTO document_revisions (id, document_id, version, content_json, content_schema_version, template_id, template_version, theme_snapshot_json, created_by, created_at)
			VALUES ('r', 'd', 1, '{}', 1, 't', 1, '{}', 'agent', 1)`,
		`INSERT INTO idempotency_keys (api_token_id, key, tool, request_hash, response, created_at) VALUES ('k', 'one', 'save_resume', 'h', '{}', 1)`,
	} {
		if err := exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	var company, role, jd, overrides string
	if err := db.QueryRowContext(ctx, `SELECT company, role, jd_text, theme_overrides_json FROM documents WHERE id = 'd'`).
		Scan(&company, &role, &jd, &overrides); err != nil || company != "" || role != "" || jd != "" || overrides != "{}" {
		t.Errorf("document defaults = %q %q %q %q, %v", company, role, jd, overrides, err)
	}

	rejected := map[string]string{
		"unknown kind":             `INSERT INTO templates (id, kind, name, visibility) VALUES ('t2', 'letter', 'n', 'shared')`,
		"owned builtin":            `INSERT INTO templates (id, builtin_key, owner_user_id, kind, name, visibility) VALUES ('t3', 'other', 'u', 'resume', 'n', 'shared')`,
		"short source hash":        `INSERT INTO template_sources (hash, source) VALUES ('ab', 'src')`,
		"version without source":   `INSERT INTO template_versions (template_id, version, source_hash, default_theme_json, created_at) VALUES ('t', 2, '` + strings.Repeat("f", 64) + `', '{}', 1)`,
		"theme not json":           `INSERT INTO template_versions (template_id, version, source_hash, default_theme_json, created_at) VALUES ('t', 2, '` + hash + `', 'x', 1)`,
		"missing template version": `INSERT INTO documents (id, user_id, kind, title, template_id, template_version, version, updated_at) VALUES ('d2', 'u', 'resume', 'T', 't', 9, 1, 1)`,
		"repeated revision":        `INSERT INTO document_revisions (id, document_id, version, content_json, content_schema_version, template_id, template_version, theme_snapshot_json, created_by, created_at) VALUES ('r2', 'd', 1, '{}', 1, 't', 1, '{}', 'agent', 1)`,
		"unknown author":           `INSERT INTO document_revisions (id, document_id, version, content_json, content_schema_version, template_id, template_version, theme_snapshot_json, created_by, created_at) VALUES ('r3', 'd', 2, '{}', 1, 't', 1, '{}', 'system', 1)`,
		"repeated idempotency key": `INSERT INTO idempotency_keys (api_token_id, key, tool, request_hash, response, created_at) VALUES ('k', 'one', 'save_resume', 'h', '{}', 2)`,
		"key without token":        `INSERT INTO idempotency_keys (api_token_id, key, tool, request_hash, response, created_at) VALUES ('nobody', 'two', 'save_resume', 'h', '{}', 2)`,
		"delete does not cascade":  `DELETE FROM documents WHERE id = 'd'`,
	}
	for name, query := range rejected {
		if err := exec(query); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	var indexed int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema s, pragma_index_info(s.name) i
		WHERE s.type = 'index' AND s.tbl_name = 'idempotency_keys' AND i.seqno = 0 AND i.name = 'created_at'`).Scan(&indexed)
	if err != nil || indexed != 1 {
		t.Errorf("idempotency_keys indexes on created_at = %d, %v", indexed, err)
	}
	var loose int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_list
		WHERE name IN ('template_sources', 'templates', 'template_versions', 'documents', 'document_revisions', 'idempotency_keys') AND strict = 1`).Scan(&loose)
	if err != nil || loose != 6 {
		t.Errorf("strict tables = %d, %v, want 6", loose, err)
	}
}
