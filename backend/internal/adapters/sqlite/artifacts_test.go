package sqlite_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func saveRevision(t *testing.T, f documentFixture) domain.DocumentRevision {
	t.Helper()
	ctx := t.Context()
	at := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	doc := domain.Document{
		ID: domain.NewID(), UserID: f.userID, Kind: domain.DocumentResume, Title: "T",
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeOverridesJSON: `{}`, Version: 1, UpdatedAt: at,
	}
	rev := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: doc.ID, Version: 1, ContentJSON: `{}`, ContentSchemaVersion: 1,
		TemplateID: f.template.ID, TemplateVersion: 1, ThemeSnapshotJSON: `{}`, CreatedBy: domain.CreatedByAgent,
		APITokenID: f.tokenID, CreatedAt: at,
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
	return rev
}

func TestArtifactIsStoredOnceAndTheFirstBytesWin(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	rev := saveRevision(t, f)

	if _, err := f.store.ArtifactByRevision(ctx, rev.ID, domain.FormatPDF); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("before saving = %v, want ErrNotFound", err)
	}

	first := domain.NewArtifact(rev.ID, []byte("%PDF-first"), domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"},
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC))
	second := domain.NewArtifact(rev.ID, []byte("%PDF-second"), domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"},
		time.Date(2026, 12, 14, 0, 0, 1, 0, time.UTC))
	for _, a := range []domain.Artifact{first, second} {
		if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.SaveArtifact(ctx, a) }); err != nil {
			t.Fatalf("SaveArtifact = %v, want an ignored duplicate", err)
		}
	}

	got, err := f.store.ArtifactByRevision(ctx, rev.ID, domain.FormatPDF)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes, first.Bytes) || got.SHA256 != first.SHA256 || got.Size != int64(len(first.Bytes)) {
		t.Errorf("stored %q sha %s size %d, want the first save's", got.Bytes, got.SHA256, got.Size)
	}
	if got.TypstVersion != "0.15.1" || got.FontFingerprint != "fp" || !got.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("metadata = %+v", got)
	}
}

func TestDeleteUserArtifactsRemovesOnlyThatUsersArtifacts(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	rev := saveRevision(t, f)
	a := domain.NewArtifact(rev.ID, []byte("%PDF"), domain.Toolchain{TypstVersion: "v", FontFingerprint: "f"}, time.Now())
	if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.SaveArtifact(ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.DeleteUserArtifacts(ctx, domain.NewID()) }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ArtifactByRevision(ctx, rev.ID, domain.FormatPDF); err != nil {
		t.Fatalf("another user's delete removed it: %v", err)
	}
	if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.DeleteUserArtifacts(ctx, f.userID) }); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ArtifactByRevision(ctx, rev.ID, domain.FormatPDF); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("after delete = %v, want ErrNotFound", err)
	}
}

func TestArtifactMetaByRevisionReadsEverythingButTheBytes(t *testing.T) {
	ctx := t.Context()
	f := newDocumentFixture(t)
	rev := saveRevision(t, f)
	if _, err := f.store.ArtifactMetaByRevision(ctx, rev.ID, domain.FormatPDF); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("before saving: %v", err)
	}
	saved := domain.NewArtifact(rev.ID, []byte("%PDF-meta"), domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"}, time.Now())
	if err := f.store.InTx(ctx, func(tx domain.Tx) error { return tx.SaveArtifact(ctx, saved) }); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.ArtifactMetaByRevision(ctx, rev.ID, domain.FormatPDF)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bytes != nil || got.Size != saved.Size || got.SHA256 != saved.SHA256 || got.TypstVersion != "0.15.1" {
		t.Errorf("meta = %+v, want no bytes and size %d", got, saved.Size)
	}
}
