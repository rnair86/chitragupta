package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestDeleteUser(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test.db")
	store, err := sqlite.Open(ctx, path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// A built-in belongs to nobody, so deleting a user must leave it.
	builtinID := domain.NewID()
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return seedTemplate(ctx, tx, domain.Template{ID: builtinID, BuiltinKey: "resume-classic", Visibility: domain.TemplateShared}, "a")
	}); err != nil {
		t.Fatal(err)
	}

	hashDigit := map[string]string{"member_a": "b", "member_b": "c"}
	seed := func(name string) (string, string) {
		t.Helper()
		id, token := domain.NewID(), name+"-token"
		tokenID, templateID, profileRevisionID := domain.NewID(), domain.NewID(), domain.NewID()
		now := time.Now().UTC()
		err := store.InTx(ctx, func(tx domain.Tx) error {
			if err := tx.CreateUser(ctx, domain.User{ID: id, Username: name, PasswordHash: "hash", Role: domain.RoleUser, CreatedAt: now}); err != nil {
				return err
			}
			if err := tx.CreateSession(ctx, domain.Session{ID: domain.NewID(), UserID: id, TokenHash: token, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
				return err
			}
			if err := seedTemplate(ctx, tx, domain.Template{ID: templateID, OwnerUserID: id, Visibility: domain.TemplatePrivate}, hashDigit[name]); err != nil {
				return err
			}
			if err := tx.CreateAPIToken(ctx, domain.APIToken{
				ID:        tokenID,
				UserID:    id,
				Name:      name + " api token",
				TokenHash: domain.HashAPIToken("cgt_" + name),
				Scopes:    []domain.TokenScope{domain.ScopeRead},
				CreatedAt: now,
			}); err != nil {
				return err
			}
			if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{
				UserID:  id,
				Name:    name,
				Version: 1,
			}); err != nil {
				return err
			}
			secID := domain.NewID()
			if err := tx.CreateProfileSection(ctx, domain.ProfileSection{
				ID:        secID,
				UserID:    id,
				Slug:      "work",
				Title:     "Work",
				EntryType: domain.EntryTypeWork,
				SortOrder: 0,
			}); err != nil {
				return err
			}
			if err := tx.CreateProfileEntry(ctx, domain.ProfileEntry{
				ID:           domain.NewID(),
				UserID:       id,
				SectionID:    secID,
				EntryType:    domain.EntryTypeWork,
				Data:         map[string]any{"name": "Example Corp", "position": "Engineer", "startDate": "2022-01"},
				DisplayStyle: "full",
				SortOrder:    0,
				Version:      1,
				UpdatedAt:    now,
			}); err != nil {
				return err
			}
			if err := tx.CreateProfileRevision(ctx, domain.ProfileRevision{
				ID:                    profileRevisionID,
				UserID:                id,
				Version:               1,
				SnapshotJSON:          `{"basics":{},"sections":[],"snapshot_schema_version":1}`,
				SnapshotSchemaVersion: 1,
				ContentHash:           "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				CreatedBy:             "user",
				CreatedAt:             now,
			}); err != nil {
				return err
			}
			return tx.CreateProfileCheckpoint(ctx, domain.ProfileCheckpoint{RevisionID: profileRevisionID, Name: name + " checkpoint", CreatedAt: now})
		})
		if err != nil {
			t.Fatal(err)
		}
		// Rows are inserted directly so the delete is checked against every column a save can fill.
		documentID, revisionID := domain.NewID(), domain.NewID()
		for _, row := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO documents (id, user_id, kind, title, template_id, template_version, version, updated_at)
				VALUES (?, ?, 'resume', 'Title', ?, 1, 1, 1)`, []any{documentID, id, templateID}},
			{`INSERT INTO document_revisions (id, document_id, version, content_json, content_schema_version,
				template_id, template_version, theme_snapshot_json, created_by, api_token_id, created_at)
				VALUES (?, ?, 1, '{}', 1, ?, 1, '{}', 'agent', ?, 1)`, []any{revisionID, documentID, templateID, tokenID}},
			{`INSERT INTO document_artifacts (document_revision_id, format, bytes, sha256, size_bytes, typst_version, font_fingerprint, created_at)
				VALUES (?, 'pdf', x'25504446', ?, 4, '0.15.1', 'fp', 1)`, []any{revisionID, strings.Repeat("a", 64)}},
			{`INSERT INTO idempotency_keys (api_token_id, key, tool, request_hash, response, created_at)
				VALUES (?, 'key', 'save_resume', 'hash', '{}', 1)`, []any{tokenID}},
		} {
			if _, err := db.ExecContext(ctx, row.query, row.args...); err != nil {
				t.Fatal(err)
			}
		}
		return id, token
	}
	counts := func() map[string]int {
		t.Helper()
		rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'system_settings'`)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		result := make(map[string]int)
		for _, name := range names {
			var count int
			if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+`"`+replaceIdentifier(name)+`"`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			result[name] = count
		}
		return result
	}
	idB, tokenB := seed("member_b")
	baseline := counts()
	idA, tokenA := seed("member_a")
	withA := counts()
	if err := checkUserFixtures(baseline, withA); err != nil {
		t.Error(err)
	}
	service := app.New(store, nil)
	if _, err := db.ExecContext(ctx, `CREATE TABLE unhandled_child (user_id TEXT REFERENCES users(id))`); err != nil {
		t.Fatal(err)
	}
	if err := checkUserFixtures(baseline, counts()); err == nil || !strings.Contains(err.Error(), "unhandled_child") {
		t.Fatalf("unseeded table should fail fixture check: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO unhandled_child (user_id) VALUES (?)`, idA); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteUser(ctx, idA); err == nil {
		t.Fatal("expected foreign key failure for unhandled child")
	}
	if _, err := store.SessionByTokenHash(ctx, tokenA); err != nil {
		t.Fatalf("session lost after foreign key failure: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE unhandled_child`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_user_delete BEFORE DELETE ON users BEGIN SELECT RAISE(ABORT, 'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteUser(ctx, idA); err == nil {
		t.Fatal("expected injected failure")
	}
	for name, count := range counts() {
		if count != withA[name] {
			t.Errorf("table %s has %d rows after rollback, want %d", name, count, withA[name])
		}
	}
	if _, err := store.SessionByTokenHash(ctx, tokenA); err != nil {
		t.Fatalf("session lost after rollback: %v", err)
	}
	if _, err := store.UserByID(ctx, idA); err != nil {
		t.Fatalf("user lost after rollback: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_user_delete`); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteUser(ctx, idA); err != nil {
		t.Fatal(err)
	}
	for name, count := range counts() {
		if count != baseline[name] {
			t.Errorf("table %s has %d rows, want %d", name, count, baseline[name])
		}
	}
	if _, err := store.TemplateVersion(ctx, builtinID, 1); err != nil {
		t.Errorf("built-in template version after a user delete: %v", err)
	}
	if _, err := store.TemplateSource(ctx, strings.Repeat("a", 64)); err != nil {
		t.Errorf("built-in template source after a user delete: %v", err)
	}
	if _, err := store.UserByID(ctx, idA); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("deleted user: %v", err)
	}
	if _, err := store.SessionByTokenHash(ctx, tokenA); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("deleted session: %v", err)
	}
	if _, err := store.APITokenByHash(ctx, domain.HashAPIToken("cgt_member_a")); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("deleted api token: %v", err)
	}
	if _, err := store.APITokenByHash(ctx, domain.HashAPIToken("cgt_member_b")); err != nil {
		t.Errorf("other api token: %v", err)
	}
	if _, err := store.SessionByTokenHash(ctx, tokenB); err != nil {
		t.Errorf("other session: %v", err)
	}
	for member, want := range map[string]int{"member_a": 0, "member_b": 1} {
		var got int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM profile_checkpoints WHERE name = ?`, member+" checkpoint").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s checkpoints after deleting member_a = %d, want %d", member, got, want)
		}
	}
	if user, err := store.UserByID(ctx, idB); err != nil || user.Username != "member_b" {
		t.Errorf("other user: %+v, %v", user, err)
	}
}

// seedTemplate stores a template with one version whose source hash repeats digit.
func seedTemplate(ctx context.Context, tx domain.Tx, tmpl domain.Template, digit string) error {
	tmpl.Kind, tmpl.Name = domain.DocumentResume, "Template"
	hash := strings.Repeat(digit, 64)
	if err := tx.CreateTemplate(ctx, tmpl); err != nil {
		return err
	}
	if err := tx.SaveTemplateSource(ctx, hash, "source "+digit); err != nil {
		return err
	}
	return tx.CreateTemplateVersion(ctx, domain.TemplateVersion{
		TemplateID: tmpl.ID, Version: 1, SourceHash: hash, DefaultThemeJSON: "{}", CreatedAt: time.Now(),
	})
}

func replaceIdentifier(name string) string {
	return strings.ReplaceAll(name, `"`, `""`)
}

func checkUserFixtures(before, after map[string]int) error {
	var missing []string
	for name, count := range after {
		if count <= before[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("tables lack a fixture for each user: %s", strings.Join(missing, ", "))
	}
	return nil
}
