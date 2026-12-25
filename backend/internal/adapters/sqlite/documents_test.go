package sqlite_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type documentFixture struct {
	store    *sqlite.Store
	userID   string
	tokenID  string
	template domain.Template
}

func newDocumentFixture(t *testing.T) documentFixture {
	t.Helper()
	ctx := t.Context()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "documents.db"), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	f := documentFixture{store: store, userID: domain.NewID(), tokenID: domain.NewID(), template: domain.Template{
		ID: domain.NewID(), BuiltinKey: "resume-classic", Kind: domain.DocumentResume, Name: "Classic", Visibility: domain.TemplateShared,
	}}
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, domain.User{ID: f.userID, Username: "demo", PasswordHash: "x", Role: domain.RoleUser, CreatedAt: now}); err != nil {
			return err
		}
		if err := tx.CreateAPIToken(ctx, domain.APIToken{ID: f.tokenID, UserID: f.userID, Name: "Agent", TokenHash: "hash", Scopes: []domain.TokenScope{domain.ScopeRead}, CreatedAt: now}); err != nil {
			return err
		}
		if err := tx.CreateTemplate(ctx, f.template); err != nil {
			return err
		}
		if err := tx.SaveTemplateSource(ctx, strings.Repeat("a", 64), "src"); err != nil {
			return err
		}
		return tx.CreateTemplateVersion(ctx, domain.TemplateVersion{TemplateID: f.template.ID, Version: 1, SourceHash: strings.Repeat("a", 64), DefaultThemeJSON: `{}`, CreatedAt: now})
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTemplateByID(t *testing.T) {
	f := newDocumentFixture(t)
	got, err := f.store.TemplateByID(t.Context(), f.template.ID)
	if err != nil || got != f.template {
		t.Fatalf("TemplateByID = %+v, %v", got, err)
	}
	if _, err := f.store.TemplateByID(t.Context(), domain.NewID()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing = %v, want ErrNotFound", err)
	}
}

func TestDocumentRepository(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	doc := domain.Document{
		ID: domain.NewID(), UserID: f.userID, Kind: domain.DocumentResume, Title: "T", Company: "C", Role: "R", JDText: "jd",
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeOverridesJSON: `{}`, Version: 1, UpdatedAt: at,
	}
	rev := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: doc.ID, Version: 1, ContentJSON: `{"a":1}`, ContentSchemaVersion: 1,
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeSnapshotJSON: `{"b":2}`, CreatedBy: domain.CreatedByAgent,
		APITokenID: f.tokenID, CreatedAt: at,
		RequestKey: "req-1", RequestHash: "h1", ThemeOverridesJSON: `{"c":3}`,
	}
	err := f.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateDocument(ctx, doc); err != nil {
			return err
		}
		return tx.CreateDocumentRevision(ctx, rev)
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.store.DocumentByID(ctx, f.userID, doc.ID)
	if err != nil || !reflect.DeepEqual(got, doc) {
		t.Errorf("document = %+v, %v\nwant %+v", got, err, doc)
	}
	gotRev, err := f.store.DocumentRevision(ctx, f.userID, doc.ID, 1)
	rev.APITokenName = "Agent" // filled by the read
	if err != nil || !reflect.DeepEqual(gotRev, rev) {
		t.Errorf("revision = %+v, %v\nwant %+v", gotRev, err, rev)
	}
	for name, read := range map[string]func() error{
		"another user's document": func() error { _, err := f.store.DocumentByID(ctx, domain.NewID(), doc.ID); return err },
		"another user's revision": func() error { _, err := f.store.DocumentRevision(ctx, domain.NewID(), doc.ID, 1); return err },
		"missing version":         func() error { _, err := f.store.DocumentRevision(ctx, f.userID, doc.ID, 2); return err },
	} {
		if err := read(); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s = %v, want ErrNotFound", name, err)
		}
	}

	next := doc
	next.Version, next.Title, next.JDText, next.UpdatedAt = 2, "T2", "", at.Add(time.Minute)
	other := domain.Template{ID: domain.NewID(), Kind: domain.DocumentResume, Name: "Other", Visibility: domain.TemplateShared}
	next.TemplateID, next.TemplateVersion, next.ThemeOverridesJSON = other.ID, 2, `{"d":4}`
	if err := f.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateTemplate(ctx, other); err != nil {
			return err
		}
		return tx.CreateTemplateVersion(ctx, domain.TemplateVersion{TemplateID: other.ID, Version: 2, SourceHash: strings.Repeat("a", 64), DefaultThemeJSON: `{}`, CreatedAt: at})
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateDocument(ctx, next) }); err != nil {
		t.Fatal(err)
	}
	if got, err := f.store.DocumentByID(ctx, f.userID, doc.ID); err != nil || !reflect.DeepEqual(got, next) {
		t.Errorf("updated = %+v, %v", got, err)
	}
	foreign := next
	foreign.UserID = domain.NewID()
	err = f.store.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateDocument(ctx, foreign) })
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign update = %v, want ErrNotFound", err)
	}
	clash := rev
	clash.ID = domain.NewID()
	err = f.store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateDocumentRevision(ctx, clash) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("repeated version = %v, want ErrConflict", err)
	}
}

func TestDocumentRevisionByRequestKey(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	other := domain.NewID()
	doc := domain.Document{
		ID: domain.NewID(), UserID: f.userID, Kind: domain.DocumentResume, Title: "T",
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeOverridesJSON: `{}`, Version: 2, UpdatedAt: at,
	}
	keyed := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: doc.ID, Version: 1, ContentJSON: `{"a":1}`, ContentSchemaVersion: 1,
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeSnapshotJSON: `{"b":2}`, CreatedBy: domain.CreatedByUser,
		CreatedAt: at, RequestKey: "req-1", RequestHash: "h1", ThemeOverridesJSON: `{"c":3}`,
	}
	plain := keyed
	plain.ID, plain.Version, plain.RequestKey, plain.RequestHash, plain.ThemeOverridesJSON = domain.NewID(), 2, "", "", ""
	err := f.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, domain.User{ID: other, Username: "other", PasswordHash: "x", Role: domain.RoleUser, CreatedAt: at}); err != nil {
			return err
		}
		if err := tx.CreateDocument(ctx, doc); err != nil {
			return err
		}
		if err := tx.CreateDocumentRevision(ctx, keyed); err != nil {
			return err
		}
		return tx.CreateDocumentRevision(ctx, plain)
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.store.DocumentRevisionByRequestKey(ctx, f.userID, "req-1")
	if err != nil || !reflect.DeepEqual(got, keyed) {
		t.Errorf("by key = %+v, %v\nwant %+v", got, err, keyed)
	}
	if got, err := f.store.DocumentRevision(ctx, f.userID, doc.ID, 2); err != nil || !reflect.DeepEqual(got, plain) {
		t.Errorf("revision without metadata = %+v, %v\nwant %+v", got, err, plain)
	}
	list, err := f.store.ListDocumentRevisions(ctx, f.userID, doc.ID)
	if err != nil || len(list) != 2 || list[1].RequestKey != "req-1" || list[1].RequestHash != "h1" || list[1].ThemeOverridesJSON != "" {
		t.Errorf("list = %+v, %v, want the retry key and no theme", list, err)
	}
	for name, lookup := range map[string]struct{ userID, key string }{
		"another member": {other, "req-1"}, "unknown key": {f.userID, "req-2"}, "empty key": {f.userID, ""},
	} {
		if _, err := f.store.DocumentRevisionByRequestKey(ctx, lookup.userID, lookup.key); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s = %v, want ErrNotFound", name, err)
		}
	}
}

func TestIdempotencyRepository(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	record := domain.IdempotencyRecord{APITokenID: f.tokenID, Key: "k", Tool: "save_resume", RequestHash: "h1", Response: []byte(`{"n":1}`), CreatedAt: at}
	save := func(r domain.IdempotencyRecord) {
		t.Helper()
		if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.SaveIdempotencyRecord(ctx, r) }); err != nil {
			t.Fatal(err)
		}
	}
	save(record)
	got, err := f.store.IdempotencyRecord(ctx, f.tokenID, "k")
	if err != nil || !reflect.DeepEqual(got, record) {
		t.Fatalf("record = %+v, %v", got, err)
	}
	if _, err := f.store.IdempotencyRecord(ctx, domain.NewID(), "k"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another token's key = %v, want ErrNotFound", err)
	}
	record.RequestHash, record.CreatedAt = "h2", at.Add(time.Hour)
	save(record)
	if got, err := f.store.IdempotencyRecord(ctx, f.tokenID, "k"); err != nil || got.RequestHash != "h2" {
		t.Errorf("replaced record = %+v, %v", got, err)
	}

	for _, key := range []string{"old1", "old2", "old3"} {
		old := record
		old.Key, old.CreatedAt = key, at
		save(old)
	}
	prune := func() (n int64) {
		t.Helper()
		err := f.store.InTx(ctx, func(tx domain.Tx) error {
			var err error
			n, err = tx.DeleteExpiredIdempotencyKeys(ctx, at, 2)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if first, second, third := prune(), prune(), prune(); first != 2 || second != 1 || third != 0 {
		t.Errorf("pruned %d, %d, %d, want 2, 1, 0", first, second, third)
	}
	if _, err := f.store.IdempotencyRecord(ctx, f.tokenID, "k"); err != nil {
		t.Errorf("record newer than the cutoff was pruned: %v", err)
	}
}
