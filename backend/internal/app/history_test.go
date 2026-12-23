package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func newFakeApp(t *testing.T) (*App, *fakeStore) {
	t.Helper()
	store := newFakeStore()
	return New(store, &fakeHasher{store: store}), store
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

func TestCreateProfileCheckpointStoresTrimmedNameWithoutTouchingTheProfile(t *testing.T) {
	a, store := newFakeApp(t)
	fixed := time.UnixMilli(1_760_000_123_456).Add(789 * time.Microsecond)
	a.now = func() time.Time { return fixed }
	rev := addRevision(store, "u1", 1)

	got, err := a.CreateProfileCheckpoint(t.Context(), "u1", rev.ID, "  Before import \t")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Before import" || !got.CreatedAt.Equal(time.UnixMilli(1_760_000_123_456)) {
		t.Errorf("checkpoint = %+v, want trimmed name and millisecond created_at", got)
	}
	if len(store.profileRevisions) != 1 || len(store.profileBasics) != 0 {
		t.Errorf("revisions = %d, basics = %d, want the profile untouched", len(store.profileRevisions), len(store.profileBasics))
	}
}

func TestCreateProfileCheckpointRejectsInvalidNames(t *testing.T) {
	a, store := newFakeApp(t)
	rev := addRevision(store, "u1", 1)
	for name, raw := range map[string]string{
		"empty":       "",
		"whitespace":  " \t ",
		"newline":     "a\nb",
		"carriage":    "a\rb",
		"control":     "a\x00b",
		"unicode nel": "a\u0085b",
		"line sep":    "a\u2028b",
		"para sep":    "a\u2029b",
		"bidi":        "a\u202eb",
		"bad utf8":    "a\xffb",
		"101 runes":   strings.Repeat("é", 101),
	} {
		_, err := a.CreateProfileCheckpoint(t.Context(), "u1", rev.ID, raw)
		var coded *domain.Error
		if !errors.As(err, &coded) || coded.Code != "invalid_input" || len(coded.Details) != 1 || coded.Details[0].Field != "name" {
			t.Errorf("%s: err = %v, want invalid_input on field name", name, err)
		}
	}
	if len(store.checkpoints) != 0 {
		t.Errorf("rejected names stored %d checkpoints", len(store.checkpoints))
	}
	// The limit counts runes after trimming, not bytes.
	if _, err := a.CreateProfileCheckpoint(t.Context(), "u1", rev.ID, " "+strings.Repeat("é", 100)+" "); err != nil {
		t.Errorf("100 runes after trimming: %v", err)
	}
}

func TestCreateProfileCheckpointScopesToTheOwner(t *testing.T) {
	a, store := newFakeApp(t)
	theirs := addRevision(store, "u2", 1)
	for _, id := range []string{theirs.ID, domain.NewID(), "not-a-uuid"} {
		if _, err := a.CreateProfileCheckpoint(t.Context(), "u1", id, "Mine"); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("revision %q: err = %v, want ErrNotFound", id, err)
		}
	}
	if len(store.checkpoints) != 0 {
		t.Error("a foreign or unknown revision must write nothing")
	}
}

func TestCreateProfileCheckpointDuplicateIsConflictOnName(t *testing.T) {
	a, store := newFakeApp(t)
	first, other := addRevision(store, "u1", 1), addRevision(store, "u1", 2)
	if _, err := a.CreateProfileCheckpoint(t.Context(), "u1", first.ID, "Stable"); err != nil {
		t.Fatal(err)
	}
	_, err := a.CreateProfileCheckpoint(t.Context(), "u1", first.ID, " Stable ")
	var coded *domain.Error
	if !errors.Is(err, domain.ErrConflict) || !errors.As(err, &coded) || coded.Details[0].Field != "name" {
		t.Fatalf("duplicate: err = %v, want conflict on field name", err)
	}
	// The same name on a different revision is allowed.
	if _, err := a.CreateProfileCheckpoint(t.Context(), "u1", other.ID, "Stable"); err != nil {
		t.Errorf("same name on another revision: %v", err)
	}
}

func TestHistoryReadsHydrateCheckpointsInOrder(t *testing.T) {
	a, store := newFakeApp(t)
	rev := addRevision(store, "u1", 1)
	bare := addRevision(store, "u1", 2)
	t0 := time.UnixMilli(1_760_000_000_000)
	store.checkpoints = []domain.ProfileCheckpoint{
		{RevisionID: rev.ID, Name: "b", CreatedAt: t0.Add(time.Second)},
		{RevisionID: rev.ID, Name: "z", CreatedAt: t0},
		{RevisionID: rev.ID, Name: "a", CreatedAt: t0},
	}
	names := func(c []RevisionCheckpoint) []string {
		out := []string{}
		for _, x := range c {
			out = append(out, x.Name)
		}
		return out
	}
	page, err := a.ListProfileRevisions(t.Context(), "u1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(page.Revisions[1].Checkpoints); !slices.Equal(got, []string{"a", "z", "b"}) {
		t.Errorf("list checkpoints = %v, want created_at then name order", got)
	}
	if page.Revisions[0].ID != bare.ID || page.Revisions[0].Checkpoints == nil || len(page.Revisions[0].Checkpoints) != 0 {
		t.Errorf("a revision without checkpoints must carry an empty, non-nil list: %+v", page.Revisions[0])
	}
	detail, err := a.GetProfileRevision(t.Context(), "u1", rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(detail.Checkpoints); !slices.Equal(got, []string{"a", "z", "b"}) {
		t.Errorf("get checkpoints = %v", got)
	}
}

func TestCreateProfileCheckpointStopsAtThePerRevisionLimit(t *testing.T) {
	a, store := newFakeApp(t)
	rev := addRevision(store, "u1", 1)
	other := addRevision(store, "u1", 2)
	for i := 0; i < 50; i++ {
		if _, err := a.CreateProfileCheckpoint(t.Context(), "u1", rev.ID, fmt.Sprintf("c%02d", i)); err != nil {
			t.Fatalf("checkpoint %d: %v", i, err)
		}
	}
	_, err := a.CreateProfileCheckpoint(t.Context(), "u1", rev.ID, "one too many")
	var coded *domain.Error
	if !errors.Is(err, domain.ErrConflict) || !errors.As(err, &coded) || coded.Details[0].Field != "name" {
		t.Fatalf("over the limit: err = %v, want a conflict on field name", err)
	}
	// On a full revision the cap is reported first, even for a name that is also a duplicate.
	_, err = a.CreateProfileCheckpoint(t.Context(), "u1", rev.ID, "c00")
	if !errors.Is(err, domain.ErrConflict) || !errors.As(err, &coded) || !strings.Contains(coded.Message, "at most 50 checkpoints") {
		t.Fatalf("duplicate at capacity: err = %v, want the cap message", err)
	}
	if len(store.checkpoints) != 50 {
		t.Errorf("stored %d checkpoints, want 50", len(store.checkpoints))
	}
	// The cap is per revision.
	if _, err := a.CreateProfileCheckpoint(t.Context(), "u1", other.ID, "fresh"); err != nil {
		t.Errorf("another revision: %v", err)
	}
}
