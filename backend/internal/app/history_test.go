package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func newFakeApp(t *testing.T) (*App, *fakeStore) {
	t.Helper()
	store := newFakeStore()
	return New(store, &fakeHasher{}), store
}

const emptySnapshotJSON = `{"basics":{},"sections":[],"snapshot_schema_version":1}`

func addRevision(store *fakeStore, userID string, version int) domain.ProfileRevision {
	rev := domain.ProfileRevision{
		ID: domain.NewID(), UserID: userID, Version: version, SnapshotJSON: emptySnapshotJSON,
		SnapshotSchemaVersion: 1, ContentHash: "h", CreatedBy: "user",
		CreatedAt: time.UnixMilli(1_760_000_000_000 + int64(version)),
	}
	store.profileRevisions[rev.ID] = rev
	return rev
}

func TestListProfileRevisionsPagesByVersionCursor(t *testing.T) {
	application, store := newFakeApp(t)
	ctx := t.Context()
	for v := 1; v <= 30; v++ {
		addRevision(store, "member", v)
	}
	addRevision(store, "other", 99)

	page1, err := application.ListProfileRevisions(ctx, "member", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageVersions(page1); !slices.Equal(got, descending(30, 6)) || page1.NextBeforeVersion == nil || *page1.NextBeforeVersion != 6 {
		t.Fatalf("page1 versions = %v, next %v, want 30 down to 6 and 6", got, page1.NextBeforeVersion)
	}
	if page1.Revisions[0].Checkpoints == nil || len(page1.Revisions[0].Checkpoints) != 0 {
		t.Errorf("checkpoints = %#v, want empty non-nil", page1.Revisions[0].Checkpoints)
	}

	// A save between the two calls does not shift the older page.
	addRevision(store, "member", 31)
	page2, err := application.ListProfileRevisions(ctx, "member", page1.NextBeforeVersion)
	if err != nil {
		t.Fatal(err)
	}
	if got := pageVersions(page2); !slices.Equal(got, descending(5, 1)) || page2.NextBeforeVersion != nil {
		t.Errorf("page2 versions = %v, next %v, want 5 down to 1 and nil", got, page2.NextBeforeVersion)
	}
}

func TestListProfileRevisionsExactlyOnePageHasNoCursor(t *testing.T) {
	application, store := newFakeApp(t)
	for v := 1; v <= RevisionPageSize; v++ {
		addRevision(store, "member", v)
	}
	page, err := application.ListProfileRevisions(t.Context(), "member", nil)
	if got := pageVersions(page); err != nil || !slices.Equal(got, descending(RevisionPageSize, 1)) || page.NextBeforeVersion != nil {
		t.Errorf("page versions = %v, next %v, err %v", got, page.NextBeforeVersion, err)
	}
	empty, err := application.ListProfileRevisions(t.Context(), "nobody", nil)
	if err != nil || empty.Revisions == nil || len(empty.Revisions) != 0 || empty.NextBeforeVersion != nil {
		t.Errorf("empty page = %+v, err %v", empty, err)
	}
}

func TestGetProfileRevisionDecodesSnapshotAndScopesToMember(t *testing.T) {
	application, store := newFakeApp(t)
	rev := addRevision(store, "member", 1)

	got, err := application.GetProfileRevision(t.Context(), "member", rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Snapshot.SchemaVersion != 1 || got.Snapshot.Sections == nil || got.Checkpoints == nil {
		t.Errorf("detail = %+v", got)
	}
	for _, id := range []string{rev.ID, "not-a-uuid"} {
		user := "other"
		if id != rev.ID {
			user = "member"
		}
		if _, err := application.GetProfileRevision(t.Context(), user, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("GetProfileRevision(%s, %s): err = %v, want ErrNotFound", user, id, err)
		}
	}
}

func TestGetProfileRevisionRejectsSchemaMismatch(t *testing.T) {
	application, store := newFakeApp(t)
	column := addRevision(store, "member", 1)
	column.SnapshotSchemaVersion = 2
	store.profileRevisions[column.ID] = column
	field := addRevision(store, "member", 2)
	field.SnapshotJSON = `{"basics":{},"sections":[],"snapshot_schema_version":2}`
	store.profileRevisions[field.ID] = field

	for _, id := range []string{column.ID, field.ID} {
		_, err := application.GetProfileRevision(t.Context(), "member", id)
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "internal_error" {
			t.Errorf("revision %s: err = %v, want internal_error", id, err)
		}
	}
}

func pageVersions(p RevisionPage) []int {
	out := make([]int, 0, len(p.Revisions))
	for _, r := range p.Revisions {
		out = append(out, r.Version)
	}
	return out
}

// descending returns from, from-1, ... to.
func descending(from, to int) []int {
	var out []int
	for v := from; v >= to; v-- {
		out = append(out, v)
	}
	return out
}

func TestListProfileRevisionsNamesOnlyTheOwnersToken(t *testing.T) {
	application, store := newFakeApp(t)
	own, foreign := domain.NewID(), domain.NewID()
	store.apiTokens[own] = domain.APIToken{ID: own, UserID: "member", Name: "Importer"}
	store.apiTokens[foreign] = domain.APIToken{ID: foreign, UserID: "other", Name: "Not yours"}
	missing := domain.NewID()
	for v, id := range map[int]*string{1: &own, 2: &foreign, 3: &missing, 4: nil} {
		rev := addRevision(store, "member", v)
		rev.APITokenID = id
		store.profileRevisions[rev.ID] = rev
	}
	page, err := application.ListProfileRevisions(t.Context(), "member", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]*string{}
	for _, r := range page.Revisions {
		got[r.Version] = r.TokenName
	}
	if got[1] == nil || *got[1] != "Importer" || got[2] != nil || got[3] != nil || got[4] != nil {
		t.Errorf("token names by version = %v, want only version 1 named", got)
	}
}
