package sqlite

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveMetadataMigrationUpgradesAndConstrains(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	steps, err := loadSteps()
	if err != nil {
		t.Fatal(err)
	}
	mustStart(t, path, "v0.1.0", steps[:9])
	insert := func(id, version, extraColumns, extraValues string) string {
		return `INSERT INTO document_revisions (id, document_id, version, content_json, content_schema_version,
			template_id, template_version, theme_snapshot_json, created_by, created_at` + extraColumns + `)
			VALUES ('` + id + `', 'd', ` + version + `, '{}', 1, 't', 1, '{}', 'user', 0` + extraValues + `)`
	}
	// rawExec leaves foreign keys off, so the revision needs no parent rows.
	rawExec(t, path, insert("old", "1", "", ""))

	store := openTest(t, path)
	var nulls int
	err = store.readers.QueryRowContext(t.Context(), `SELECT count(*) FROM document_revisions
		WHERE id = 'old' AND request_key IS NULL AND request_hash IS NULL AND theme_overrides_json IS NULL`).Scan(&nulls)
	if err != nil || nulls != 1 {
		t.Errorf("upgraded row with null metadata = %d, %v, want 1", nulls, err)
	}
	var index string
	err = store.readers.QueryRowContext(t.Context(),
		`SELECT sql FROM sqlite_schema WHERE type = 'index' AND name = 'document_revisions_request_key'`).Scan(&index)
	if err != nil || !strings.Contains(index, "WHERE request_key IS NOT NULL") {
		t.Errorf("index = %q, %v, want a partial index", index, err)
	}
	_, err = store.writer.ExecContext(t.Context(), `PRAGMA foreign_keys = OFF`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.writer.ExecContext(t.Context(), insert("bad", "2", ", theme_overrides_json", ", '{not json'"))
	if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Errorf("invalid theme_overrides_json = %v, want the CHECK constraint", err)
	}
}

func TestRequestKeyLookupUsesThePartialIndex(t *testing.T) {
	store := openTest(t, filepath.Join(t.TempDir(), "plan.db"))
	rows, err := store.readers.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+revisionByRequestKey, "key", "user")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(plan, " | ")
	if !strings.Contains(joined, "document_revisions_request_key") {
		t.Errorf("plan = %s, want document_revisions_request_key", joined)
	}
	t.Log(joined)
}
