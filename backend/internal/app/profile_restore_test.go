package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// restoreFixture is a member with basics and one work entry (revisions v1 starting, v2 basics,
// v3 entry), then a document saved against that profile.
type restoreFixture struct {
	svc      *App
	store    *fakeStore
	userID   string
	work     string
	entry    domain.ProfileEntry
	targetID string
	doc      domain.DocumentRevision
}

func newRestoreFixture(t *testing.T) restoreFixture {
	t.Helper()
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	if _, err := svc.SaveProfileBasics(ctx, userID, basicsInput(0, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	entry, err := svc.CreateProfileEntry(ctx, userID, work, json.RawMessage(workData))
	if err != nil {
		t.Fatal(err)
	}
	revs := store.revisionsFor(userID)
	if len(revs) != 3 {
		t.Fatalf("setup revisions = %d, want 3", len(revs))
	}
	doc := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: domain.NewID(), Version: 1, ContentJSON: `{"a":1}`, ContentSchemaVersion: 1,
		SourceProfileRevisionID: revs[2].ID, CreatedBy: "user", CreatedAt: time.Unix(1, 0).UTC(),
	}
	store.revisions[documentVersionKey{documentID: doc.DocumentID, version: 1}] = doc
	return restoreFixture{svc: svc, store: store, userID: userID, work: work, entry: entry, targetID: revs[2].ID, doc: doc}
}

func (f restoreFixture) latestID(t *testing.T) string {
	t.Helper()
	revs := f.store.revisionsFor(f.userID)
	return revs[len(revs)-1].ID
}

func (f restoreFixture) restore(t *testing.T) (RestoreResult, error) {
	t.Helper()
	return f.svc.RestoreProfile(t.Context(), f.userID, f.targetID, RestoreInput{CurrentRevisionID: f.latestID(t), Mode: RestoreModeRestoreOnly})
}

// drift changes the profile after the target: basics, the entry, a new entry, a newer section with
// an entry, and the entry moved out of its section.
func (f restoreFixture) drift(t *testing.T) (newer domain.ProfileSection, added domain.ProfileEntry) {
	t.Helper()
	ctx := t.Context()
	if _, err := f.svc.SaveProfileBasics(ctx, f.userID, basicsInput(1, "Changed Name")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateProfileEntry(ctx, f.userID, f.entry.ID, 1, json.RawMessage(`{"name":"Other Co","position":"Manager","startDate":"2023"}`)); err != nil {
		t.Fatal(err)
	}
	added, err := f.svc.CreateProfileEntry(ctx, f.userID, f.work, json.RawMessage(`{"name":"B","position":"C","startDate":"2020"}`))
	if err != nil {
		t.Fatal(err)
	}
	newer = domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "extra", Title: "Extra", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
	if err := f.store.CreateProfileSection(ctx, newer); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateProfileEntry(ctx, f.userID, newer.ID, json.RawMessage(`{"name":"M","position":"N","startDate":"2021"}`)); err != nil {
		t.Fatal(err)
	}
	// Move the original entry into the newer section, as a future move feature would.
	cur := f.store.profileEntries[f.entry.ID]
	cur.SectionID, cur.SortOrder = newer.ID, 7
	f.store.profileEntries[f.entry.ID] = cur
	return newer, added
}

func TestRestoreOnlyPutsTheProfileBackAndAppendsOneRevision(t *testing.T) {
	f := newRestoreFixture(t)
	newer, added := f.drift(t)
	before := f.store.revisionsFor(f.userID)
	basicsBefore := f.store.profileBasics[f.userID]
	educationID := sectionID(t, f.svc, f.userID, "education")
	educationBefore := f.store.profileSections[educationID]
	otherEntry := f.store.profileEntries[f.entry.ID]

	res, err := f.restore(t)
	if err != nil {
		t.Fatal(err)
	}
	after := f.store.revisionsFor(f.userID)
	if !res.Restored || len(after) != len(before)+1 {
		t.Fatalf("restored = %v, revisions %d -> %d, want one appended", res.Restored, len(before), len(after))
	}
	last := after[len(after)-1]
	if res.Revision.ID != last.ID || last.ChangeSummary != "Restored from v3" || last.CreatedBy != "user" || last.APITokenID != nil {
		t.Errorf("revision = %+v result = %+v", last, res.Revision)
	}

	if b := f.store.profileBasics[f.userID]; b.Name != "Jordan Example" || b.Version != basicsBefore.Version+1 {
		t.Errorf("basics = %+v, want restored name at version %d", b, basicsBefore.Version+1)
	}
	e := f.store.profileEntries[f.entry.ID]
	if e.SectionID != f.work || e.SortOrder != f.entry.SortOrder || e.Data["position"] != "Data Engineer" || e.DeletedAt != nil || e.Version != otherEntry.Version+1 {
		t.Errorf("restored entry = %+v, want it back in work at version %d", e, otherEntry.Version+1)
	}
	if len(highlightsOf(t, e)) != 2 || highlightsOf(t, e)[0]["id"] != highlightsOf(t, f.entry)[0]["id"] {
		t.Errorf("highlights = %v, want the original highlight IDs", highlightsOf(t, e))
	}
	if a := f.store.profileEntries[added.ID]; a.DeletedAt == nil || a.Version != added.Version+1 {
		t.Errorf("entry added since = %+v, want soft-deleted at version %d", a, added.Version+1)
	}
	if s := f.store.profileSections[newer.ID]; !s.IsHidden || s.DeletedAt != nil || s.Version != 2 {
		t.Errorf("newer section = %+v, want hidden, live, version 2", s)
	}
	for id, entry := range f.store.profileEntries {
		if entry.SectionID == newer.ID && entry.DeletedAt == nil {
			t.Errorf("entry %s is still live in the hidden newer section", id)
		}
	}
	if s := f.store.profileSections[educationID]; !reflect.DeepEqual(s, educationBefore) {
		t.Errorf("untouched section changed: %+v -> %+v", educationBefore, s)
	}
	if got := f.store.revisions[documentVersionKey{documentID: f.doc.DocumentID, version: 1}]; !reflect.DeepEqual(got, f.doc) {
		t.Errorf("saved document revision changed: %+v", got)
	}
	if n := len(f.store.revisions); n != 1 {
		t.Errorf("document revisions = %d, want 1", n)
	}
}

func TestRestoreOnlyRepeatAppendsNothing(t *testing.T) {
	f := newRestoreFixture(t)
	f.drift(t)
	first, err := f.restore(t)
	if err != nil || !first.Restored {
		t.Fatalf("first restore = %+v, %v", first, err)
	}
	revsBefore := len(f.store.revisionsFor(f.userID))
	entryBefore := f.store.profileEntries[f.entry.ID]
	second, err := f.restore(t)
	if err != nil {
		t.Fatal(err)
	}
	if second.Restored || second.Revision.ID != first.Revision.ID {
		t.Errorf("repeat restore = %+v, want restored false with the latest revision %s", second, first.Revision.ID)
	}
	if n := len(f.store.revisionsFor(f.userID)); n != revsBefore {
		t.Errorf("revisions = %d, want %d", n, revsBefore)
	}
	if !reflect.DeepEqual(f.store.profileEntries[f.entry.ID], entryBefore) {
		t.Error("a repeat restore rewrote a row")
	}
}

func TestRestoreOnlyToTheLatestRevisionChangesNothing(t *testing.T) {
	f := newRestoreFixture(t)
	revsBefore := len(f.store.revisionsFor(f.userID))
	entryBefore := f.store.profileEntries[f.entry.ID]
	basicsBefore := f.store.profileBasics[f.userID]
	res, err := f.restore(t)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored || len(f.store.revisionsFor(f.userID)) != revsBefore {
		t.Errorf("result = %+v, revisions %d -> %d, want nothing appended", res, revsBefore, len(f.store.revisionsFor(f.userID)))
	}
	if !reflect.DeepEqual(f.store.profileEntries[f.entry.ID], entryBefore) || !reflect.DeepEqual(f.store.profileBasics[f.userID], basicsBefore) {
		t.Error("rows were rewritten although nothing differed")
	}
}

func TestRestoreOnlyTreatsEqualCanonicalFormsAsUnchanged(t *testing.T) {
	f := newRestoreFixture(t)
	ctx := t.Context()
	in := basicsInput(1, "Jordan Example")
	in.Custom = json.RawMessage(`{"n":1}`)
	if _, err := f.svc.SaveProfileBasics(ctx, f.userID, in); err != nil {
		t.Fatal(err)
	}
	target := f.latestID(t)

	// Rewrite rows with different spelling of the same snapshot content: 1.0 for 1, nil for empty
	// summary variants, and an empty list that the snapshot prunes.
	b := f.store.profileBasics[f.userID]
	b.Custom = map[string]any{"n": json.Number("1.0")}
	b.SummaryVariants = nil
	f.store.profileBasics[f.userID] = b
	e := f.store.profileEntries[f.entry.ID]
	e.Data = maps.Clone(e.Data)
	e.Data["extra"] = []any{}
	f.store.profileEntries[f.entry.ID] = e
	basicsBefore, entryBefore := b, e
	revsBefore := len(f.store.revisionsFor(f.userID))

	res, err := f.svc.RestoreProfile(ctx, f.userID, target, RestoreInput{CurrentRevisionID: target, Mode: RestoreModeRestoreOnly})
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored || len(f.store.revisionsFor(f.userID)) != revsBefore {
		t.Errorf("result = %+v, want nothing appended", res)
	}
	if !reflect.DeepEqual(f.store.profileBasics[f.userID], basicsBefore) || !reflect.DeepEqual(f.store.profileEntries[f.entry.ID], entryBefore) {
		t.Errorf("rows that differ only in spelling were rewritten or version-bumped:\n%+v\n%+v\n%+v\n%+v", f.store.profileBasics[f.userID], basicsBefore, f.store.profileEntries[f.entry.ID], entryBefore)
	}
}

func TestRestoreOnlyClearsBasicsAndKeepsTheRow(t *testing.T) {
	f := newRestoreFixture(t)
	first := f.store.revisionsFor(f.userID)[0]
	before := f.store.profileBasics[f.userID]
	res, err := f.svc.RestoreProfile(t.Context(), f.userID, first.ID, RestoreInput{CurrentRevisionID: f.latestID(t), Mode: RestoreModeRestoreOnly})
	if err != nil || !res.Restored {
		t.Fatalf("restore = %+v, %v", res, err)
	}
	got, ok := f.store.profileBasics[f.userID]
	if !ok {
		t.Fatal("the basics row was deleted")
	}
	if got.Name != "" || got.Title != "" || got.Email != "" || len(got.Links) != 0 || got.Location != (domain.Location{}) || got.Version != before.Version+1 {
		t.Errorf("basics = %+v, want cleared at version %d", got, before.Version+1)
	}
	if e := f.store.profileEntries[f.entry.ID]; e.DeletedAt == nil {
		t.Error("an entry added after the starting profile stayed live")
	}
}

func TestRestoreOnlyEmptyTargetLeavesAMissingBasicsRowAlone(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	if _, err := svc.CreateProfileEntry(ctx, userID, work, json.RawMessage(workData)); err != nil {
		t.Fatal(err)
	}
	first := store.revisionsFor(userID)[0]
	if _, err := svc.RestoreProfile(ctx, userID, first.ID, RestoreInput{CurrentRevisionID: store.revisionsFor(userID)[1].ID, Mode: RestoreModeRestoreOnly}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.profileBasics[userID]; ok {
		t.Error("a basics row was created for a member who has none and whose target is empty")
	}
}

func TestRestoreOnlyStaleCurrentRevisionConflictsAndWritesNothing(t *testing.T) {
	f := newRestoreFixture(t)
	f.drift(t)
	entriesBefore := map[string]domain.ProfileEntry{}
	for k, v := range f.store.profileEntries {
		entriesBefore[k] = v
	}
	revsBefore := len(f.store.revisionsFor(f.userID))
	_, err := f.svc.RestoreProfile(t.Context(), f.userID, f.targetID, RestoreInput{CurrentRevisionID: f.targetID, Mode: RestoreModeRestoreOnly})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("error = %v, want conflict", err)
	}
	wantCode(t, err, "conflict", "current_revision_id")
	if !reflect.DeepEqual(entriesBefore, f.store.profileEntries) || len(f.store.revisionsFor(f.userID)) != revsBefore {
		t.Error("a stale restore wrote something")
	}
}

func TestRestoreOnlyRefusesUnknownAndForeignRevisions(t *testing.T) {
	f := newRestoreFixture(t)
	other, err := f.svc.CreateMember(t.Context(), "someoneelse", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"unknown": domain.NewID(), "foreign": f.targetID} {
		_, err := f.svc.RestoreProfile(t.Context(), other.ID, id, RestoreInput{CurrentRevisionID: id, Mode: RestoreModeRestoreOnly})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: error = %v, want not found", name, err)
		}
	}
}

func TestRestoreOnlyUnknownSnapshotSchemaIsInternalError(t *testing.T) {
	f := newRestoreFixture(t)
	rev := f.store.profileRevisions[f.targetID]
	rev.SnapshotSchemaVersion = 2
	f.store.profileRevisions[f.targetID] = rev
	_, err := f.restore(t)
	wantCode(t, err, "internal_error", "")
}

func TestRestoreOnlyValidatesTheRequestShape(t *testing.T) {
	f := newRestoreFixture(t)
	cur := f.latestID(t)
	cases := map[string]struct {
		in    RestoreInput
		field string
	}{
		"no current revision": {RestoreInput{Mode: RestoreModeRestoreOnly}, "current_revision_id"},
		"not a uuid":          {RestoreInput{CurrentRevisionID: "nope", Mode: RestoreModeRestoreOnly}, "current_revision_id"},
		"uuid v4":             {RestoreInput{CurrentRevisionID: "3f2b8c1e-5d4a-4b6f-9a1e-2c7d8e9f0a1b", Mode: RestoreModeRestoreOnly}, "current_revision_id"},
		"merge mode":          {RestoreInput{CurrentRevisionID: cur, Mode: "restore_and_merge"}, "mode"},
		"unknown mode":        {RestoreInput{CurrentRevisionID: cur, Mode: "other"}, "mode"},
		"no mode":             {RestoreInput{CurrentRevisionID: cur}, "mode"},
		"merge object":        {RestoreInput{CurrentRevisionID: cur, Mode: RestoreModeRestoreOnly, HasMerge: true}, "merge"},
	}
	for name, tc := range cases {
		_, err := f.svc.RestoreProfile(t.Context(), f.userID, f.targetID, tc.in)
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: error = %v, want invalid input", name, err)
			continue
		}
		wantCode(t, err, "invalid_input", tc.field)
	}
}

// failingEntryRestore fails the entry write after the basics and section writes already happened.
type failingEntryRestore struct{ *fakeStore }

func (f failingEntryRestore) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	return f.fakeStore.InTx(ctx, func(tx domain.Tx) error { return fn(failingEntryRestoreTx{tx}) })
}

type failingEntryRestoreTx struct{ domain.Tx }

func (failingEntryRestoreTx) UpdateProfileEntryForRestore(context.Context, domain.ProfileEntry) error {
	return errors.New("disk full")
}

func TestRestoreOnlyRollsBackEverythingWhenAWriteFails(t *testing.T) {
	f := newRestoreFixture(t)
	f.drift(t)
	sections := map[string]domain.ProfileSection{}
	for k, v := range f.store.profileSections {
		sections[k] = v
	}
	basics := f.store.profileBasics[f.userID]
	revsBefore := len(f.store.revisionsFor(f.userID))

	svc := New(failingEntryRestore{f.store}, &fakeHasher{})
	if _, err := svc.RestoreProfile(t.Context(), f.userID, f.targetID, RestoreInput{CurrentRevisionID: f.latestID(t), Mode: RestoreModeRestoreOnly}); err == nil {
		t.Fatal("restore succeeded although a write failed")
	}
	if !reflect.DeepEqual(sections, f.store.profileSections) || !reflect.DeepEqual(basics, f.store.profileBasics[f.userID]) {
		t.Error("basics or sections were committed although a write failed")
	}
	if n := len(f.store.revisionsFor(f.userID)); n != revsBefore {
		t.Errorf("revisions = %d, want %d", n, revsBefore)
	}
}

func TestRestoreOnlyRefusesAFormLoadedBeforeIt(t *testing.T) {
	f := newRestoreFixture(t)
	f.drift(t)
	// A form loaded now holds the drifted versions.
	basicsVersion := f.store.profileBasics[f.userID].Version
	entryVersion := f.store.profileEntries[f.entry.ID].Version
	if _, err := f.restore(t); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveProfileBasics(t.Context(), f.userID, basicsInput(basicsVersion, "Stale Edit")); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("stale basics save = %v, want conflict", err)
	}
	_, err := f.svc.UpdateProfileEntry(t.Context(), f.userID, f.entry.ID, entryVersion, json.RawMessage(`{"name":"X","position":"Y","startDate":"2020"}`))
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("stale entry save = %v, want conflict", err)
	}
}

func TestRestoreOnlyNeverTouchesAnotherMember(t *testing.T) {
	f := newRestoreFixture(t)
	other, err := f.svc.CreateMember(t.Context(), "bystander", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	otherWork := sectionID(t, f.svc, other.ID, "work")
	if _, err := f.svc.CreateProfileEntry(t.Context(), other.ID, otherWork, json.RawMessage(workData)); err != nil {
		t.Fatal(err)
	}
	f.drift(t)
	sections, entries, revs := map[string]domain.ProfileSection{}, map[string]domain.ProfileEntry{}, f.store.revisionsFor(other.ID)
	for k, v := range f.store.profileSections {
		if v.UserID == other.ID {
			sections[k] = v
		}
	}
	for k, v := range f.store.profileEntries {
		if v.UserID == other.ID {
			entries[k] = v
		}
	}
	basics := f.store.profileBasics[other.ID]
	if _, err := f.restore(t); err != nil {
		t.Fatal(err)
	}
	for k, v := range sections {
		if !reflect.DeepEqual(f.store.profileSections[k], v) {
			t.Errorf("another member's section %s changed", k)
		}
	}
	for k, v := range entries {
		if !reflect.DeepEqual(f.store.profileEntries[k], v) {
			t.Errorf("another member's entry %s changed", k)
		}
	}
	if !reflect.DeepEqual(basics, f.store.profileBasics[other.ID]) || len(f.store.revisionsFor(other.ID)) != len(revs) {
		t.Error("another member's basics or revisions changed")
	}
}

// appendedSnapshot is the snapshot the restore appended, decoded, plus its stored revision.
func (f restoreFixture) appendedSnapshot(t *testing.T) (domain.ProfileRevision, domain.SnapshotContent) {
	t.Helper()
	revs := f.store.revisionsFor(f.userID)
	last := revs[len(revs)-1]
	snap, err := domain.DecodeProfileSnapshot([]byte(last.SnapshotJSON), last.SnapshotSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	return last, snap
}

func TestRestoreOnlyAppendedSnapshotIsTheCanonicalLiveProfileAndKeepsTheHiddenNewerSection(t *testing.T) {
	f := newRestoreFixture(t)
	newer, _ := f.drift(t)
	target := f.store.profileRevisions[f.targetID]
	if _, err := f.restore(t); err != nil {
		t.Fatal(err)
	}
	last, snap := f.appendedSnapshot(t)

	var found *domain.SnapshotSection
	for i := range snap.Sections {
		if snap.Sections[i].ID == newer.ID {
			found = &snap.Sections[i]
		}
	}
	if found == nil || !found.IsHidden || len(found.Entries) != 0 {
		t.Errorf("newer section in the appended snapshot = %+v, want present, hidden and empty", found)
	}
	// The same bytes and hash a fresh snapshot of the live rows gives.
	live, err := f.svc.GetProfile(t.Context(), f.userID)
	if err != nil {
		t.Fatal(err)
	}
	want, err := domain.NewProfileSnapshot(live)
	if err != nil {
		t.Fatal(err)
	}
	if last.ContentHash != want.ContentHash || last.SnapshotJSON != string(want.JSON) {
		t.Errorf("appended revision differs from the canonical live snapshot:\n%s\n%s", last.SnapshotJSON, want.JSON)
	}
	if last.ContentHash == target.ContentHash {
		t.Error("the appended hash equals the target's although the hidden newer section is part of it")
	}
}

func TestRestoreOnlyRecoversADeletedEntryWithItsIDsAndOneVersionBump(t *testing.T) {
	f := newRestoreFixture(t)
	ctx := t.Context()
	if err := f.svc.DeleteProfileEntry(ctx, f.userID, f.entry.ID, f.entry.Version); err != nil {
		t.Fatal(err)
	}
	deleted := f.store.profileEntries[f.entry.ID]
	if deleted.DeletedAt == nil {
		t.Fatal("setup did not delete the entry")
	}
	res, err := f.restore(t)
	if err != nil || !res.Restored {
		t.Fatalf("restore = %+v, %v", res, err)
	}
	got := f.store.profileEntries[f.entry.ID]
	if got.DeletedAt != nil || got.Version != deleted.Version+1 || got.SectionID != f.entry.SectionID || got.SortOrder != f.entry.SortOrder {
		t.Errorf("entry = %+v, want live in its section at version %d", got, deleted.Version+1)
	}
	if !reflect.DeepEqual(highlightsOf(t, got), highlightsOf(t, f.entry)) || got.Data["name"] != f.entry.Data["name"] {
		t.Errorf("entry data = %v, want the original data and highlight IDs %v", got.Data, highlightsOf(t, f.entry))
	}
	if n := len(f.store.profileEntries); n != 1 {
		t.Errorf("entries = %d, want the original row reused", n)
	}
}

func TestRestoreOnlyReversesASectionOnlyMove(t *testing.T) {
	f := newRestoreFixture(t)
	other := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "extra", Title: "Extra", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true}
	if err := f.store.CreateProfileSection(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	// Only the section differs; a later save appends the revision that records the move.
	moved := f.store.profileEntries[f.entry.ID]
	moved.SectionID = other.ID
	f.store.profileEntries[f.entry.ID] = moved
	if _, err := f.svc.SaveProfileBasics(t.Context(), f.userID, basicsInput(1, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	res, err := f.restore(t)
	if err != nil || !res.Restored {
		t.Fatalf("restore = %+v, %v", res, err)
	}
	got := f.store.profileEntries[f.entry.ID]
	if got.SectionID != f.work || got.Version != moved.Version+1 || got.DeletedAt != nil || !reflect.DeepEqual(got.Data, f.entry.Data) {
		t.Errorf("entry = %+v, want it back in %s at version %d with its data", got, f.work, moved.Version+1)
	}
}

func TestRestoreOnlyRestoresDataAndSortOrderChangesSeparately(t *testing.T) {
	t.Run("data only", func(t *testing.T) {
		f := newRestoreFixture(t)
		changed, err := f.svc.UpdateProfileEntry(t.Context(), f.userID, f.entry.ID, f.entry.Version, json.RawMessage(`{"name":"Other Co","position":"Manager","startDate":"2023"}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.restore(t); err != nil {
			t.Fatal(err)
		}
		got := f.store.profileEntries[f.entry.ID]
		if got.Version != changed.Version+1 || got.SortOrder != f.entry.SortOrder || got.SectionID != f.work || got.Data["position"] != "Data Engineer" {
			t.Errorf("entry = %+v, want the original data at version %d", got, changed.Version+1)
		}
		if !reflect.DeepEqual(highlightsOf(t, got), highlightsOf(t, f.entry)) {
			t.Errorf("highlights = %v, want %v", highlightsOf(t, got), highlightsOf(t, f.entry))
		}
	})
	t.Run("sort order only", func(t *testing.T) {
		f := newRestoreFixture(t)
		bumped := f.store.profileEntries[f.entry.ID]
		bumped.SortOrder = 5
		f.store.profileEntries[f.entry.ID] = bumped
		if _, err := f.svc.SaveProfileBasics(t.Context(), f.userID, basicsInput(1, "Jordan Example")); err != nil {
			t.Fatal(err)
		}
		res, err := f.restore(t)
		if err != nil || !res.Restored {
			t.Fatalf("restore = %+v, %v", res, err)
		}
		got := f.store.profileEntries[f.entry.ID]
		if got.SortOrder != f.entry.SortOrder || got.Version != bumped.Version+1 || !reflect.DeepEqual(got.Data, f.entry.Data) {
			t.Errorf("entry = %+v, want sort order %d at version %d with its data", got, f.entry.SortOrder, bumped.Version+1)
		}
	})
}

func TestRestoreOnlyRecoversASoftDeletedTargetSection(t *testing.T) {
	f := newRestoreFixture(t)
	educationID := sectionID(t, f.svc, f.userID, "education")
	education := f.store.profileSections[educationID]
	if education.Version != 1 {
		t.Fatalf("the fake starts sections at version %d, want 1 like SQLite", education.Version)
	}
	gone := time.Now().UTC()
	education.DeletedAt, education.Version = &gone, education.Version+1
	f.store.profileSections[educationID] = education
	// A later save appends the revision in which the section is absent.
	if _, err := f.svc.SaveProfileBasics(t.Context(), f.userID, basicsInput(1, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	res, err := f.restore(t)
	if err != nil || !res.Restored {
		t.Fatalf("restore = %+v, %v", res, err)
	}
	got := f.store.profileSections[educationID]
	if got.DeletedAt != nil || got.Version != education.Version+1 || got.ID != educationID || got.Slug != "education" {
		t.Errorf("section = %+v, want the original live row at version %d", got, education.Version+1)
	}
	_, snap := f.appendedSnapshot(t)
	if !slices.ContainsFunc(snap.Sections, func(s domain.SnapshotSection) bool { return s.ID == educationID }) {
		t.Error("the appended snapshot does not contain the recovered section")
	}
}

// recordingEntries records which entry IDs restore asked the store for.
type recordingEntries struct {
	*fakeStore
	asked *[]string
}

func (r recordingEntries) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	return r.fakeStore.InTx(ctx, func(tx domain.Tx) error { return fn(recordingEntriesTx{tx, r.asked}) })
}

type recordingEntriesTx struct {
	domain.Tx
	asked *[]string
}

func (r recordingEntriesTx) ProfileEntriesByIDs(ctx context.Context, userID string, ids []string) ([]domain.ProfileEntry, error) {
	*r.asked = append(*r.asked, ids...)
	return r.Tx.ProfileEntriesByIDs(ctx, userID, ids)
}

func TestRestoreOnlyNeverReadsHistoricalDeletedEntriesItDoesNotNeed(t *testing.T) {
	f := newRestoreFixture(t)
	// Many entries that were deleted long ago and are not in the target.
	old := time.Unix(100, 0).UTC()
	history := map[string]domain.ProfileEntry{}
	for range 200 {
		e := domain.ProfileEntry{ID: domain.NewID(), UserID: f.userID, SectionID: f.work, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Old"}, DisplayStyle: "full", Version: 2, DeletedAt: &old, UpdatedAt: old}
		f.store.profileEntries[e.ID] = e
		history[e.ID] = e
	}
	var asked []string
	svc := New(recordingEntries{f.store, &asked}, &fakeHasher{})
	revsBefore := len(f.store.revisionsFor(f.userID))

	// A no-op restore to the latest revision.
	res, err := svc.RestoreProfile(t.Context(), f.userID, f.targetID, RestoreInput{CurrentRevisionID: f.latestID(t), Mode: RestoreModeRestoreOnly})
	if err != nil || res.Restored || len(f.store.revisionsFor(f.userID)) != revsBefore {
		t.Fatalf("restore = %+v, %v, want a no-op", res, err)
	}
	if len(asked) != 0 {
		t.Errorf("a no-op restore asked for %d inactive entries %v, want none", len(asked), asked)
	}
	for id, e := range history {
		if !reflect.DeepEqual(f.store.profileEntries[id], e) {
			t.Fatalf("historical entry %s changed", id)
		}
	}

	// After the target's entry is deleted, only that one is read back.
	if err := f.svc.DeleteProfileEntry(t.Context(), f.userID, f.entry.ID, f.entry.Version); err != nil {
		t.Fatal(err)
	}
	asked = nil
	if _, err := svc.RestoreProfile(t.Context(), f.userID, f.targetID, RestoreInput{CurrentRevisionID: f.latestID(t), Mode: RestoreModeRestoreOnly}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, []string{f.entry.ID}) {
		t.Errorf("asked for %v, want only the target's deleted entry %s", asked, f.entry.ID)
	}
}
