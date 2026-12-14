package sqlite_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// saveDocument writes a head at version len(times) with one revision per time.
func (f documentFixture) saveDocument(t *testing.T, id, userID, tokenID string, times ...time.Time) domain.Document {
	t.Helper()
	ctx := t.Context()
	doc := domain.Document{
		ID: id, UserID: userID, Kind: domain.DocumentResume, Title: "T", Company: "C", Role: "R", JDText: "jd",
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeOverridesJSON: `{}`,
		Version: len(times), UpdatedAt: times[len(times)-1],
	}
	err := f.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateDocument(ctx, doc); err != nil {
			return err
		}
		for i, at := range times {
			if err := tx.CreateDocumentRevision(ctx, domain.DocumentRevision{
				ID: domain.NewID(), DocumentID: id, Version: i + 1, ContentJSON: `{"a":1}`, ContentSchemaVersion: 1,
				TemplateID: f.template.ID, TemplateVersion: 1, ThemeSnapshotJSON: `{"b":2}`,
				CreatedBy: domain.CreatedByAgent, APITokenID: tokenID, CreatedAt: at,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestListDocumentsNewestFirstForOneOwner(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	other := domain.NewID()
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	if err := f.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateUser(ctx, domain.User{ID: other, Username: "other", PasswordHash: "x", Role: domain.RoleUser, CreatedAt: at})
	}); err != nil {
		t.Fatal(err)
	}
	// NewID is ordered, so tieLater is the larger of two IDs saved at the same time.
	older := f.saveDocument(t, domain.NewID(), f.userID, f.tokenID, at)
	tieEarlier := f.saveDocument(t, domain.NewID(), f.userID, f.tokenID, at.Add(time.Hour))
	tieLater := f.saveDocument(t, domain.NewID(), f.userID, f.tokenID, at.Add(time.Hour))
	f.saveDocument(t, domain.NewID(), other, "", at.Add(2*time.Hour))

	got, err := f.store.ListDocuments(ctx, f.userID)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Document{tieLater, tieEarlier, older}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListDocuments = %+v, want %+v", got, want)
	}
	if empty, err := f.store.ListDocuments(ctx, domain.NewID()); err != nil || len(empty) != 0 {
		t.Errorf("unknown user = %+v, %v", empty, err)
	}
}

func TestListDocumentRevisionsNamesTheToken(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	doc := f.saveDocument(t, domain.NewID(), f.userID, f.tokenID, at, at.Add(time.Minute))
	// A revoked token keeps naming the revisions it wrote.
	if err := f.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.RevokeAPIToken(ctx, f.userID, f.tokenID, at.Add(time.Hour))
	}); err != nil {
		t.Fatal(err)
	}

	got, err := f.store.ListDocumentRevisions(ctx, f.userID, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Version != 2 || got[1].Version != 1 {
		t.Fatalf("revisions = %+v, want versions 2 then 1", got)
	}
	for _, rev := range got {
		if rev.APITokenName != "Agent" || rev.APITokenID != f.tokenID {
			t.Errorf("token = %q %q", rev.APITokenID, rev.APITokenName)
		}
		if rev.ContentJSON != "" || rev.ThemeSnapshotJSON != "" {
			t.Errorf("a list row carries content: %+v", rev)
		}
	}
	one, err := f.store.DocumentRevision(ctx, f.userID, doc.ID, 1)
	if err != nil || one.APITokenName != "Agent" || one.ContentJSON != `{"a":1}` {
		t.Errorf("DocumentRevision = %+v, %v", one, err)
	}
	foreign, err := f.store.ListDocumentRevisions(ctx, domain.NewID(), doc.ID)
	if err != nil || len(foreign) != 0 {
		t.Errorf("foreign = %+v, %v", foreign, err)
	}
}

func TestViewReadsOneSnapshot(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	f.saveDocument(t, domain.NewID(), f.userID, f.tokenID, at)

	err := f.store.View(ctx, func(r domain.Reader) error {
		before, err := r.ListDocuments(ctx, f.userID)
		if err != nil {
			return err
		}
		// A save that commits during the view stays invisible to it, and is not blocked by it.
		f.saveDocument(t, domain.NewID(), f.userID, f.tokenID, at.Add(time.Minute))
		after, err := r.ListDocuments(ctx, f.userID)
		if err != nil {
			return err
		}
		if len(before) != 1 || len(after) != 1 {
			t.Errorf("view saw %d then %d documents, want 1 and 1", len(before), len(after))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.store.ListDocuments(ctx, f.userID); err != nil || len(got) != 2 {
		t.Errorf("after the view = %d documents, %v", len(got), err)
	}
}
