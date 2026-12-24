package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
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
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	entry, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{})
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
	if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Changed Name")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateProfileEntry(ctx, memberSession(f.store, f.userID), f.entry.ID, 1, json.RawMessage(`{"name":"Other Co","position":"Manager","startDate":"2023"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	added, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.work, json.RawMessage(`{"name":"B","position":"C","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	newer = domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "extra", Title: "Extra", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
	if err := f.store.CreateProfileSection(ctx, newer); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newer.ID, json.RawMessage(`{"name":"M","position":"N","startDate":"2021"}`), domain.DisplayFlags{}); err != nil {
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
	if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), in); err != nil {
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
	if _, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{}); err != nil {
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
		"missing merge":       {RestoreInput{CurrentRevisionID: cur, Mode: RestoreModeRestoreAndMerge}, "merge"},
		"unknown mode":        {RestoreInput{CurrentRevisionID: cur, Mode: "other"}, "mode"},
		"no mode":             {RestoreInput{CurrentRevisionID: cur}, "mode"},
		"merge object":        {RestoreInput{CurrentRevisionID: cur, Mode: RestoreModeRestoreOnly, Merge: &RestoreMergeInput{}}, "merge"},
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
	if _, err := f.svc.SaveProfileBasics(t.Context(), memberSession(f.store, f.userID), basicsInput(basicsVersion, "Stale Edit")); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("stale basics save = %v, want conflict", err)
	}
	_, err := f.svc.UpdateProfileEntry(t.Context(), memberSession(f.store, f.userID), f.entry.ID, entryVersion, json.RawMessage(`{"name":"X","position":"Y","startDate":"2020"}`), domain.DisplayFlags{})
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
	activateMember(f.store, other.ID)
	otherWork := sectionID(t, f.svc, other.ID, "work")
	if _, err := f.svc.CreateProfileEntry(t.Context(), memberSession(f.store, other.ID), otherWork, json.RawMessage(workData), domain.DisplayFlags{}); err != nil {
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
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), f.entry.ID, f.entry.Version); err != nil {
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
	if _, err := f.svc.SaveProfileBasics(t.Context(), memberSession(f.store, f.userID), basicsInput(1, "Jordan Example")); err != nil {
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
		changed, err := f.svc.UpdateProfileEntry(t.Context(), memberSession(f.store, f.userID), f.entry.ID, f.entry.Version, json.RawMessage(`{"name":"Other Co","position":"Manager","startDate":"2023"}`), domain.DisplayFlags{})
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
		if _, err := f.svc.SaveProfileBasics(t.Context(), memberSession(f.store, f.userID), basicsInput(1, "Jordan Example")); err != nil {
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
	if _, err := f.svc.SaveProfileBasics(t.Context(), memberSession(f.store, f.userID), basicsInput(1, "Jordan Example")); err != nil {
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
	if err := f.svc.DeleteProfileEntry(t.Context(), memberSession(f.store, f.userID), f.entry.ID, f.entry.Version); err != nil {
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

type mergeFixture struct {
	svc             *App
	store           *fakeStore
	userID          string
	workID          string
	eduID           string
	entryKeepSameID domain.ProfileEntry
	entryToDelete   domain.ProfileEntry
	eduEntry        domain.ProfileEntry
	targetID        string
}

func newMergeFixture(t *testing.T) mergeFixture {
	t.Helper()
	ctx := t.Context()
	svc, store, userID := newMember(t)
	workID := sectionID(t, svc, userID, "work")
	eduID := sectionID(t, svc, userID, "education")
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	e1, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), workID, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	e2, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), workID, json.RawMessage(`{"name":"Beta Labs","position":"Intern","startDate":"2019","highlights":[{"text":"Built tests"}]}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	edu, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), eduID, json.RawMessage(`{"institution":"State U","area":"CS","studyType":"BS"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	revs := store.revisionsFor(userID)
	return mergeFixture{
		svc:             svc,
		store:           store,
		userID:          userID,
		workID:          workID,
		eduID:           eduID,
		entryKeepSameID: e1,
		entryToDelete:   e2,
		eduEntry:        edu,
		targetID:        revs[len(revs)-1].ID,
	}
}

func (f mergeFixture) latestID(t *testing.T) string {
	t.Helper()
	revs := f.store.revisionsFor(f.userID)
	return revs[len(revs)-1].ID
}

func (f mergeFixture) snapshotState(t *testing.T) (
	map[string]domain.ProfileSection,
	map[string]domain.ProfileEntry,
	domain.ProfileBasics,
	int,
) {
	t.Helper()
	sections := map[string]domain.ProfileSection{}
	for k, v := range f.store.profileSections {
		sections[k] = v
	}
	entries := map[string]domain.ProfileEntry{}
	for k, v := range f.store.profileEntries {
		entries[k] = v
	}
	return sections, entries, f.store.profileBasics[f.userID], len(f.store.revisionsFor(f.userID))
}

func TestRestoreMergeAppliesPairsConflictsAndKeptOrdering(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()

	// Create a newer work section and an unrelated newer project section.
	newerWork := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "work-2", Title: "Recent Work", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
	if err := f.store.CreateProfileSection(ctx, newerWork); err != nil {
		t.Fatal(err)
	}
	newerProjects := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "projects-2", Title: "New Projects", EntryType: domain.EntryTypeProject, SortOrder: 21, IsCustom: true, Version: 1}
	if err := f.store.CreateProfileSection(ctx, newerProjects); err != nil {
		t.Fatal(err)
	}

	// Modify e1 and move it into newerWork (same-ID moved conflict).
	if _, err := f.svc.UpdateProfileEntry(ctx, memberSession(f.store, f.userID), f.entryKeepSameID.ID, f.entryKeepSameID.Version, json.RawMessage(`{"name":"Acme Corp","position":"Principal Engineer","startDate":"2022"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	moved := f.store.profileEntries[f.entryKeepSameID.ID]
	moved.SectionID = newerWork.ID
	moved.DisplayStyle = "compact"
	moved.IsFeatured = true
	moved.SortOrder = 9
	f.store.profileEntries[f.entryKeepSameID.ID] = moved

	// Delete e2 and create a replacement in newerWork.
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), f.entryToDelete.ID, f.entryToDelete.Version); err != nil {
		t.Fatal(err)
	}
	replacement, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerWork.ID, json.RawMessage(`{"name":"Beta Labs","position":"Staff Intern","startDate":"2019"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}

	// Create kept newer entries (one in newerWork, one in workID) and unkept entries to soft-delete.
	keptFromNewer, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerWork.ID, json.RawMessage(`{"name":"Gamma","position":"Lead","startDate":"2024"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	keptFromWork, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Delta","position":"CTO","startDate":"2025"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	// Set explicit sort_orders so keptFromWork (sort_order=1) precedes keptFromNewer (sort_order=5).
	kw := f.store.profileEntries[keptFromWork.ID]
	kw.SortOrder = 1
	f.store.profileEntries[keptFromWork.ID] = kw
	kn := f.store.profileEntries[keptFromNewer.ID]
	kn.SortOrder = 5
	f.store.profileEntries[keptFromNewer.ID] = kn

	droppedInNewer, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerWork.ID, json.RawMessage(`{"name":"Dropped","position":"Temp","startDate":"2024"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	droppedInProjects, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerProjects.ID, json.RawMessage(`{"name":"Side App"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}

	revsBefore := len(f.store.revisionsFor(f.userID))
	eduBefore := f.store.profileSections[f.eduID]
	eduEntryBefore := f.store.profileEntries[f.eduEntry.ID]
	deletedBefore := f.store.profileEntries[f.entryToDelete.ID]

	res, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
		CurrentRevisionID: f.latestID(t),
		Mode:              RestoreModeRestoreAndMerge,
		Merge: &RestoreMergeInput{
			SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
			EntryPairs:   []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: replacement.ID}},
			ConflictResolutions: []MergeConflictResolution{
				{EntryID: f.entryKeepSameID.ID, Keep: ConflictKeepCurrent},
				{EntryID: replacement.ID, Keep: ConflictKeepRestored},
			},
			KeepCurrentEntryIDs: []string{keptFromNewer.ID, keptFromWork.ID},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	revsAfter := f.store.revisionsFor(f.userID)
	if !res.Restored || len(revsAfter) != revsBefore+1 {
		t.Fatalf("restored = %v, revisions %d -> %d, want 1 appended", res.Restored, revsBefore, len(revsAfter))
	}
	lastRev := revsAfter[len(revsAfter)-1]
	if res.Revision.ID != lastRev.ID || lastRev.ChangeSummary != "Restored from v5" {
		t.Errorf("revision = %+v, want Restored from v5", lastRev)
	}

	// Same-ID conflict resolved with keep: "current" moves back to workID at restored position 0 with current content.
	got1 := f.store.profileEntries[f.entryKeepSameID.ID]
	if got1.SectionID != f.workID || got1.SortOrder != 0 || got1.DeletedAt != nil ||
		got1.Data["position"] != "Principal Engineer" || got1.DisplayStyle != "compact" || !got1.IsFeatured {
		t.Errorf("entry 1 = %+v, want in workID at sort_order 0 with current content", got1)
	}

	// Manual pair resolved with keep: "restored" keeps replacement's ID live in workID at position 1 with restored content.
	gotRep := f.store.profileEntries[replacement.ID]
	if gotRep.SectionID != f.workID || gotRep.SortOrder != 1 || gotRep.DeletedAt != nil ||
		gotRep.Data["position"] != "Intern" || gotRep.DisplayStyle != "full" || gotRep.IsFeatured {
		t.Errorf("replacement = %+v, want live in workID at sort_order 1 with restored content", gotRep)
	}
	if len(highlightsOf(t, gotRep)) != 1 || highlightsOf(t, gotRep)[0]["id"] != highlightsOf(t, f.entryToDelete)[0]["id"] {
		t.Errorf("replacement highlights = %v, want restored highlight ID", highlightsOf(t, gotRep))
	}
	// Restored entry ID stays soft-deleted and untouched.
	if gotDel := f.store.profileEntries[f.entryToDelete.ID]; !reflect.DeepEqual(gotDel, deletedBefore) {
		t.Errorf("restored_entry_id row changed: %+v -> %+v", deletedBefore, gotDel)
	}

	// Kept newer entries append after restored entries in (sort_order, id) order with contiguous sort_orders.
	gotKW := f.store.profileEntries[keptFromWork.ID]
	gotKN := f.store.profileEntries[keptFromNewer.ID]
	if gotKW.SectionID != f.workID || gotKW.SortOrder != 2 || gotKW.DeletedAt != nil {
		t.Errorf("keptFromWork = %+v, want workID sort_order 2", gotKW)
	}
	if gotKN.SectionID != f.workID || gotKN.SortOrder != 3 || gotKN.DeletedAt != nil {
		t.Errorf("keptFromNewer = %+v, want workID sort_order 3", gotKN)
	}

	// Non-kept, non-paired entries are soft-deleted; paired and unpaired newer sections are hidden.
	if got := f.store.profileEntries[droppedInNewer.ID]; got.DeletedAt == nil {
		t.Error("droppedInNewer remained live")
	}
	if got := f.store.profileEntries[droppedInProjects.ID]; got.DeletedAt == nil {
		t.Error("droppedInProjects remained live")
	}
	if got := f.store.profileSections[newerWork.ID]; !got.IsHidden || got.DeletedAt != nil || got.Version != 2 {
		t.Errorf("newerWork = %+v, want hidden live at version 2", got)
	}
	if got := f.store.profileSections[newerProjects.ID]; !got.IsHidden || got.DeletedAt != nil || got.Version != 2 {
		t.Errorf("newerProjects = %+v, want hidden live at version 2", got)
	}

	// Untouched rows do not bump version.
	if got := f.store.profileSections[f.eduID]; !reflect.DeepEqual(got, eduBefore) {
		t.Errorf("untouched section changed: %+v -> %+v", eduBefore, got)
	}
	if got := f.store.profileEntries[f.eduEntry.ID]; !reflect.DeepEqual(got, eduEntryBefore) {
		t.Errorf("untouched entry changed: %+v -> %+v", eduEntryBefore, got)
	}

	// Appended snapshot matches GetProfile canonical snapshot.
	live, err := f.svc.GetProfile(ctx, f.userID)
	if err != nil {
		t.Fatal(err)
	}
	wantSnap, err := domain.NewProfileSnapshot(live)
	if err != nil {
		t.Fatal(err)
	}
	if lastRev.ContentHash != wantSnap.ContentHash || lastRev.SnapshotJSON != string(wantSnap.JSON) {
		t.Errorf("appended snapshot differs from live profile")
	}
}

func TestRestoreMergeManualPairKeepCurrentAndTieBreakOrdering(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()

	// Delete e2 and recreate in same section (no section_pairs needed).
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), f.entryToDelete.ID, f.entryToDelete.Version); err != nil {
		t.Fatal(err)
	}
	replacement, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Beta Labs v2","position":"Staff Engineer","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	rep := f.store.profileEntries[replacement.ID]
	rep.DisplayStyle = "compact"
	rep.IsFeatured = true
	f.store.profileEntries[replacement.ID] = rep

	// Add two kept entries with equal sort_order to verify tie-break by id asc.
	keptA, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Tie A","position":"Eng","startDate":"2023"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	keptB, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Tie B","position":"Eng","startDate":"2023"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	ka := f.store.profileEntries[keptA.ID]
	kb := f.store.profileEntries[keptB.ID]
	ka.SortOrder, kb.SortOrder = 10, 10
	f.store.profileEntries[keptA.ID] = ka
	f.store.profileEntries[keptB.ID] = kb
	// Persist a revision reflecting the current display_style, is_featured, and sort_orders.
	if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Jordan Example Merged")); err != nil {
		t.Fatal(err)
	}

	// Introduce a gap in target sort_orders (0, 5) to verify contiguous assignment across section when kept entries exist.
	var targetRev domain.ProfileRevision
	for _, r := range f.store.revisionsFor(f.userID) {
		if r.ID == f.targetID {
			targetRev = r
			break
		}
	}
	targetRev.SnapshotJSON = strings.Replace(targetRev.SnapshotJSON, `"sort_order":1`, `"sort_order":5`, 1)
	f.store.profileRevisions[f.targetID] = targetRev

	res, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
		CurrentRevisionID: f.latestID(t),
		Mode:              RestoreModeRestoreAndMerge,
		Merge: &RestoreMergeInput{
			EntryPairs:          []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: replacement.ID}},
			ConflictResolutions: []MergeConflictResolution{{EntryID: replacement.ID, Keep: ConflictKeepCurrent}},
			KeepCurrentEntryIDs: []string{keptB.ID, keptA.ID},
		},
	})
	if err != nil || !res.Restored {
		t.Fatalf("restore = %+v, %v", res, err)
	}

	gotRep := f.store.profileEntries[replacement.ID]
	if gotRep.SortOrder != 1 || gotRep.Data["name"] != "Beta Labs v2" || gotRep.DisplayStyle != "compact" || !gotRep.IsFeatured || gotRep.DeletedAt != nil {
		t.Errorf("replacement = %+v, want kept current content at sort_order 1", gotRep)
	}
	if f.store.profileEntries[f.entryToDelete.ID].DeletedAt == nil {
		t.Error("restored_entry_id was un-deleted")
	}

	// Tie-break by ID ascending.
	firstID, secondID := keptA.ID, keptB.ID
	if cmp.Compare(keptB.ID, keptA.ID) < 0 {
		firstID, secondID = keptB.ID, keptA.ID
	}
	if got := f.store.profileEntries[firstID]; got.SortOrder != 2 {
		t.Errorf("first tie-broken kept entry sort_order = %d, want 2", got.SortOrder)
	}
	if got := f.store.profileEntries[secondID]; got.SortOrder != 3 {
		t.Errorf("second tie-broken kept entry sort_order = %d, want 3", got.SortOrder)
	}
}

func TestRestoreMergeSameIDConflictsAndCanonicalEquality(t *testing.T) {
	t.Run("canonical equal spelling creates no conflict", func(t *testing.T) {
		f := newMergeFixture(t)
		ctx := t.Context()
		// Save with custom n:1, then rewrite stored entry with n:1.0 and empty list.
		if _, err := f.svc.UpdateProfileEntry(ctx, memberSession(f.store, f.userID), f.entryKeepSameID.ID, f.entryKeepSameID.Version, json.RawMessage(`{"name":"Acme","position":"Data Engineer","startDate":"2022","custom":{"n":1}}`), domain.DisplayFlags{}); err != nil {
			t.Fatal(err)
		}
		target := f.latestID(t)
		e := f.store.profileEntries[f.entryKeepSameID.ID]
		e.Data = maps.Clone(e.Data)
		e.Data["custom"] = map[string]any{"n": json.Number("1.0")}
		e.Data["extra"] = []any{}
		f.store.profileEntries[f.entryKeepSameID.ID] = e

		res, err := f.svc.RestoreProfile(ctx, f.userID, target, RestoreInput{
			CurrentRevisionID: target,
			Mode:              RestoreModeRestoreAndMerge,
			Merge:             &RestoreMergeInput{},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Restored {
			t.Error("expected no-op restore when only canonical spelling differed")
		}
	})

	t.Run("moved entry differing in data, display_style, or is_featured requires conflict resolution", func(t *testing.T) {
		for kind, mutate := range map[string]func(*domain.ProfileEntry){
			"data": func(e *domain.ProfileEntry) {
				e.Data = map[string]any{"name": "Changed", "position": "X", "startDate": "2022"}
			},
			"display_style": func(e *domain.ProfileEntry) { e.DisplayStyle = "compact" },
			"is_featured":   func(e *domain.ProfileEntry) { e.IsFeatured = true },
		} {
			t.Run(kind, func(t *testing.T) {
				f := newMergeFixture(t)
				ctx := t.Context()
				newer := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "extra", Title: "Extra", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
				if err := f.store.CreateProfileSection(ctx, newer); err != nil {
					t.Fatal(err)
				}
				e := f.store.profileEntries[f.entryKeepSameID.ID]
				e.SectionID = newer.ID
				mutate(&e)
				f.store.profileEntries[f.entryKeepSameID.ID] = e
				if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Jordan Example")); err != nil {
					t.Fatal(err)
				}
				sectionsBefore, entriesBefore, basicsBefore, revsBefore := f.snapshotState(t)

				_, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
					CurrentRevisionID: f.latestID(t),
					Mode:              RestoreModeRestoreAndMerge,
					Merge:             &RestoreMergeInput{},
				})
				wantCode(t, err, "invalid_input", "merge.conflict_resolutions")

				sectionsAfter, entriesAfter, basicsAfter, revsAfter := f.snapshotState(t)
				if !reflect.DeepEqual(sectionsBefore, sectionsAfter) || !reflect.DeepEqual(entriesBefore, entriesAfter) ||
					!reflect.DeepEqual(basicsBefore, basicsAfter) || revsBefore != revsAfter {
					t.Error("omitted conflict resolution mutated state")
				}

				// Providing keep: "restored" succeeds and puts original content back in workID.
				res, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
					CurrentRevisionID: f.latestID(t),
					Mode:              RestoreModeRestoreAndMerge,
					Merge: &RestoreMergeInput{
						ConflictResolutions: []MergeConflictResolution{{EntryID: f.entryKeepSameID.ID, Keep: ConflictKeepRestored}},
					},
				})
				if err != nil || !res.Restored {
					t.Fatalf("restore with resolution = %+v, %v", res, err)
				}
				got := f.store.profileEntries[f.entryKeepSameID.ID]
				if got.SectionID != f.workID || got.DisplayStyle != "full" || got.IsFeatured || got.Data["name"] != f.entryKeepSameID.Data["name"] {
					t.Errorf("restored entry = %+v, want target content in workID", got)
				}
			})
		}
	})

	t.Run("moved entry with identical canonical content is not a conflict", func(t *testing.T) {
		f := newMergeFixture(t)
		ctx := t.Context()
		newer := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "extra", Title: "Extra", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
		if err := f.store.CreateProfileSection(ctx, newer); err != nil {
			t.Fatal(err)
		}
		e := f.store.profileEntries[f.entryKeepSameID.ID]
		e.SectionID = newer.ID
		f.store.profileEntries[f.entryKeepSameID.ID] = e
		if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Jordan Example")); err != nil {
			t.Fatal(err)
		}
		res, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
			CurrentRevisionID: f.latestID(t),
			Mode:              RestoreModeRestoreAndMerge,
			Merge:             &RestoreMergeInput{},
		})
		if err != nil || !res.Restored {
			t.Fatalf("restore = %+v, %v", res, err)
		}
		if got := f.store.profileEntries[f.entryKeepSameID.ID]; got.SectionID != f.workID {
			t.Errorf("section = %s, want %s", got.SectionID, f.workID)
		}
	})
}

func TestRestoreMergeValidationRejectsInvalidInputsWithoutWriting(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()

	// Another member's section and entry (foreign IDs).
	other, err := f.svc.CreateMember(ctx, "foreigner", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	activateMember(f.store, other.ID)
	foreignWork := sectionID(t, f.svc, other.ID, "work")
	foreignEntry, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, other.ID), foreignWork, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}

	// Drift f's profile.
	newerWork := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "work-2", Title: "New Work", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
	newerWork2 := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "work-3", Title: "New Work 2", EntryType: domain.EntryTypeWork, SortOrder: 21, IsCustom: true, Version: 1}
	newerEdu := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "edu-2", Title: "New Edu", EntryType: domain.EntryTypeEducation, SortOrder: 22, IsCustom: true, Version: 1}
	deletedSec := domain.ProfileSection{ID: domain.NewID(), UserID: f.userID, Slug: "old-work", Title: "Old Work", EntryType: domain.EntryTypeWork, SortOrder: 23, IsCustom: true, Version: 1}
	gone := time.Now().UTC()
	deletedSec.DeletedAt = &gone
	for _, s := range []domain.ProfileSection{newerWork, newerWork2, newerEdu, deletedSec} {
		if err := f.store.CreateProfileSection(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	// Soft-delete e2 so it can be used on restored_entry_id side.
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), f.entryToDelete.ID, f.entryToDelete.Version); err != nil {
		t.Fatal(err)
	}
	newerEntryWork, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerWork.ID, json.RawMessage(`{"name":"NewCo","position":"Eng","startDate":"2024"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	newerEntryWork2, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerWork2.ID, json.RawMessage(`{"name":"NewCo2","position":"Eng","startDate":"2024"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	newerEntryEdu, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), newerEdu.ID, json.RawMessage(`{"institution":"MIT","area":"AI","studyType":"MS"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	deletedNewerEntry, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Temp","position":"Eng","startDate":"2024"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), deletedNewerEntry.ID, deletedNewerEntry.Version); err != nil {
		t.Fatal(err)
	}
	// Change basics too so basics would differ if anything wrote.
	if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Changed")); err != nil {
		t.Fatal(err)
	}

	cur := f.latestID(t)
	cases := map[string]struct {
		merge RestoreMergeInput
		field string
	}{
		"empty restored_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: "", CurrentSectionID: newerWork.ID}}},
			"merge.section_pairs.restored_section_id",
		},
		"unknown restored_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: domain.NewID(), CurrentSectionID: newerWork.ID}}},
			"merge.section_pairs.restored_section_id",
		},
		"duplicate restored_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{
				{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID},
				{RestoredSectionID: f.workID, CurrentSectionID: newerWork2.ID},
			}},
			"merge.section_pairs.restored_section_id",
		},
		"empty current_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: ""}}},
			"merge.section_pairs.current_section_id",
		},
		"deleted current_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: deletedSec.ID}}},
			"merge.section_pairs.current_section_id",
		},
		"foreign current_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: foreignWork}}},
			"merge.section_pairs.current_section_id",
		},
		"current_section_id already in target": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: f.workID}}},
			"merge.section_pairs.current_section_id",
		},
		"duplicate current_section_id": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{
				{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID},
				{RestoredSectionID: f.eduID, CurrentSectionID: newerWork.ID},
			}},
			"merge.section_pairs.current_section_id",
		},
		"incompatible section entry_type": {
			RestoreMergeInput{SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerEdu.ID}}},
			"merge.section_pairs.current_section_id",
		},
		"empty restored_entry_id": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: "", CurrentEntryID: newerEntryWork.ID}}},
			"merge.entry_pairs.restored_entry_id",
		},
		"unknown restored_entry_id": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: domain.NewID(), CurrentEntryID: newerEntryWork.ID}}},
			"merge.entry_pairs.restored_entry_id",
		},
		"restored_entry_id still live": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryKeepSameID.ID, CurrentEntryID: newerEntryWork.ID}}},
			"merge.entry_pairs.restored_entry_id",
		},
		"duplicate restored_entry_id": {
			RestoreMergeInput{
				SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				EntryPairs: []MergeEntryPair{
					{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID},
					{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork2.ID},
				},
			},
			"merge.entry_pairs.restored_entry_id",
		},
		"empty current_entry_id": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: ""}}},
			"merge.entry_pairs.current_entry_id",
		},
		"deleted current_entry_id": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: deletedNewerEntry.ID}}},
			"merge.entry_pairs.current_entry_id",
		},
		"foreign current_entry_id": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: foreignEntry.ID}}},
			"merge.entry_pairs.current_entry_id",
		},
		"current_entry_id already in target": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: f.entryKeepSameID.ID}}},
			"merge.entry_pairs.current_entry_id",
		},
		"duplicate current_entry_id": {
			RestoreMergeInput{
				SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				EntryPairs: []MergeEntryPair{
					{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID},
					{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID},
				},
			},
			"merge.entry_pairs.restored_entry_id",
		},
		"entry pair incompatible entry_type": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryEdu.ID}}},
			"merge.entry_pairs.current_entry_id",
		},
		"entry pair unpaired sections of same type": {
			RestoreMergeInput{EntryPairs: []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID}}},
			"merge.entry_pairs.current_entry_id",
		},
		"keep empty id": {
			RestoreMergeInput{KeepCurrentEntryIDs: []string{""}},
			"merge.keep_current_entry_ids",
		},
		"keep duplicate id": {
			RestoreMergeInput{
				SectionPairs:        []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				KeepCurrentEntryIDs: []string{newerEntryWork.ID, newerEntryWork.ID},
			},
			"merge.keep_current_entry_ids",
		},
		"keep foreign entry": {
			RestoreMergeInput{KeepCurrentEntryIDs: []string{foreignEntry.ID}},
			"merge.keep_current_entry_ids",
		},
		"keep deleted entry": {
			RestoreMergeInput{KeepCurrentEntryIDs: []string{deletedNewerEntry.ID}},
			"merge.keep_current_entry_ids",
		},
		"keep entry already in target": {
			RestoreMergeInput{KeepCurrentEntryIDs: []string{f.entryKeepSameID.ID}},
			"merge.keep_current_entry_ids",
		},
		"keep overlaps entry_pairs": {
			RestoreMergeInput{
				SectionPairs:        []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				EntryPairs:          []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID}},
				KeepCurrentEntryIDs: []string{newerEntryWork.ID},
			},
			"merge.keep_current_entry_ids",
		},
		"keep entry in unpaired newer section": {
			RestoreMergeInput{KeepCurrentEntryIDs: []string{newerEntryWork.ID}},
			"merge.keep_current_entry_ids",
		},
		"conflict resolution empty entry_id": {
			RestoreMergeInput{ConflictResolutions: []MergeConflictResolution{{EntryID: "", Keep: ConflictKeepRestored}}},
			"merge.conflict_resolutions",
		},
		"conflict resolution invalid keep": {
			RestoreMergeInput{
				SectionPairs:        []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				EntryPairs:          []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID}},
				ConflictResolutions: []MergeConflictResolution{{EntryID: newerEntryWork.ID, Keep: "neither"}},
			},
			"merge.conflict_resolutions.keep",
		},
		"conflict resolution non-conflicting entry": {
			RestoreMergeInput{ConflictResolutions: []MergeConflictResolution{{EntryID: f.entryKeepSameID.ID, Keep: ConflictKeepRestored}}},
			"merge.conflict_resolutions",
		},
		"conflict resolution missing manual pair": {
			RestoreMergeInput{
				SectionPairs:        []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				EntryPairs:          []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID}},
				ConflictResolutions: []MergeConflictResolution{},
			},
			"merge.conflict_resolutions",
		},
		"conflict resolution duplicate": {
			RestoreMergeInput{
				SectionPairs: []MergeSectionPair{{RestoredSectionID: f.workID, CurrentSectionID: newerWork.ID}},
				EntryPairs:   []MergeEntryPair{{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: newerEntryWork.ID}},
				ConflictResolutions: []MergeConflictResolution{
					{EntryID: newerEntryWork.ID, Keep: ConflictKeepRestored},
					{EntryID: newerEntryWork.ID, Keep: ConflictKeepCurrent},
				},
			},
			"merge.conflict_resolutions",
		},
	}

	sectionsBefore, entriesBefore, basicsBefore, revsBefore := f.snapshotState(t)
	for name, tc := range cases {
		_, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
			CurrentRevisionID: cur,
			Mode:              RestoreModeRestoreAndMerge,
			Merge:             &tc.merge,
		})
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: error = %v, want invalid input", name, err)
			continue
		}
		wantCode(t, err, "invalid_input", tc.field)
		sectionsAfter, entriesAfter, basicsAfter, revsAfter := f.snapshotState(t)
		if !reflect.DeepEqual(sectionsBefore, sectionsAfter) || !reflect.DeepEqual(entriesBefore, entriesAfter) ||
			!reflect.DeepEqual(basicsBefore, basicsAfter) || revsBefore != revsAfter {
			t.Fatalf("%s: validation failure mutated state", name)
		}
	}
}

func TestRestoreMergeDuplicateCurrentEntryIDInEntryPairs(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()
	// Create two target entries that are soft-deleted later so both restored_entry_ids are distinct.
	e3, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Gamma","position":"Eng","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	target := f.latestID(t)
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), f.entryToDelete.ID, f.entryToDelete.Version); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteProfileEntry(ctx, memberSession(f.store, f.userID), e3.ID, e3.Version); err != nil {
		t.Fatal(err)
	}
	rep, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"Rep","position":"Eng","startDate":"2021"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.svc.RestoreProfile(ctx, f.userID, target, RestoreInput{
		CurrentRevisionID: f.latestID(t),
		Mode:              RestoreModeRestoreAndMerge,
		Merge: &RestoreMergeInput{
			EntryPairs: []MergeEntryPair{
				{RestoredEntryID: f.entryToDelete.ID, CurrentEntryID: rep.ID},
				{RestoredEntryID: e3.ID, CurrentEntryID: rep.ID},
			},
		},
	})
	wantCode(t, err, "invalid_input", "merge.entry_pairs.current_entry_id")
}

func TestRestoreMergeStaleCurrentRevisionConflictsBeforeMergeValidation(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()
	if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Updated")); err != nil {
		t.Fatal(err)
	}
	sectionsBefore, entriesBefore, basicsBefore, revsBefore := f.snapshotState(t)

	// Even with an incomplete/invalid merge payload, stale current_revision_id must return 409 first.
	_, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
		CurrentRevisionID: f.targetID,
		Mode:              RestoreModeRestoreAndMerge,
		Merge: &RestoreMergeInput{
			SectionPairs: []MergeSectionPair{{RestoredSectionID: domain.NewID(), CurrentSectionID: domain.NewID()}},
		},
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("error = %v, want conflict", err)
	}
	wantCode(t, err, "conflict", "current_revision_id")
	sectionsAfter, entriesAfter, basicsAfter, revsAfter := f.snapshotState(t)
	if !reflect.DeepEqual(sectionsBefore, sectionsAfter) || !reflect.DeepEqual(entriesBefore, entriesAfter) ||
		!reflect.DeepEqual(basicsBefore, basicsAfter) || revsBefore != revsAfter {
		t.Error("stale merge wrote something")
	}
}

func TestRestoreMergeNoOpWhenMergedStateMatchesLatest(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()

	// Edit e1 and add a new entry eNew in workID.
	if _, err := f.svc.UpdateProfileEntry(ctx, memberSession(f.store, f.userID), f.entryKeepSameID.ID, f.entryKeepSameID.Version, json.RawMessage(`{"name":"Acme","position":"Lead","startDate":"2022"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	eNew, err := f.svc.CreateProfileEntry(ctx, memberSession(f.store, f.userID), f.workID, json.RawMessage(`{"name":"NewCo","position":"Eng","startDate":"2025"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	sectionsBefore, entriesBefore, _, revsBefore := f.snapshotState(t)

	// Restoring targetID while keeping current on e1 and keeping eNew produces the exact latest state.
	res, err := f.svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
		CurrentRevisionID: f.latestID(t),
		Mode:              RestoreModeRestoreAndMerge,
		Merge: &RestoreMergeInput{
			ConflictResolutions: []MergeConflictResolution{{EntryID: f.entryKeepSameID.ID, Keep: ConflictKeepCurrent}},
			KeepCurrentEntryIDs: []string{eNew.ID},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored {
		t.Error("expected Restored = false when merged result matches latest revision")
	}
	sectionsAfter, entriesAfter, _, revsAfter := f.snapshotState(t)
	if !reflect.DeepEqual(sectionsBefore, sectionsAfter) || !reflect.DeepEqual(entriesBefore, entriesAfter) || revsBefore != revsAfter {
		t.Error("no-op merge modified rows or revisions")
	}
}

func TestRestoreMergeRollsBackEverythingWhenAWriteFails(t *testing.T) {
	f := newMergeFixture(t)
	ctx := t.Context()
	if _, err := f.svc.SaveProfileBasics(ctx, memberSession(f.store, f.userID), basicsInput(1, "Changed Name")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateProfileEntry(ctx, memberSession(f.store, f.userID), f.entryKeepSameID.ID, f.entryKeepSameID.Version, json.RawMessage(`{"name":"Changed","position":"PM","startDate":"2023"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	sectionsBefore, entriesBefore, basicsBefore, revsBefore := f.snapshotState(t)

	svc := New(failingEntryRestore{f.store}, &fakeHasher{})
	_, err := svc.RestoreProfile(ctx, f.userID, f.targetID, RestoreInput{
		CurrentRevisionID: f.latestID(t),
		Mode:              RestoreModeRestoreAndMerge,
		Merge: &RestoreMergeInput{
			ConflictResolutions: []MergeConflictResolution{{EntryID: f.entryKeepSameID.ID, Keep: ConflictKeepRestored}},
		},
	})
	if err == nil {
		t.Fatal("restore succeeded although entry write failed")
	}
	sectionsAfter, entriesAfter, basicsAfter, revsAfter := f.snapshotState(t)
	if !reflect.DeepEqual(sectionsBefore, sectionsAfter) || !reflect.DeepEqual(entriesBefore, entriesAfter) ||
		!reflect.DeepEqual(basicsBefore, basicsAfter) || revsBefore != revsAfter {
		t.Error("failed merge committed partial changes")
	}
}

func TestRestoreResponseCarriesTheLatestRevisionsCheckpoints(t *testing.T) {
	f := newRestoreFixture(t)
	// Restoring to the latest revision appends nothing, so the returned revision is that one.
	f.store.checkpoints = []domain.ProfileCheckpoint{{RevisionID: f.latestID(t), Name: "Stable", CreatedAt: time.UnixMilli(1_760_000_000_000)}}
	res, err := f.restore(t)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored || len(res.Revision.Checkpoints) != 1 || res.Revision.Checkpoints[0].Name != "Stable" {
		t.Errorf("result = %+v, want the latest revision with its Stable checkpoint", res)
	}
}

// importToken gives the fixture member an API token that may write the profile.
func importToken(store *fakeStore, userID string) AuthToken {
	token := domain.APIToken{
		ID: domain.NewID(), UserID: userID, Name: "Profile import", TokenHash: "import-hash", CreatedAt: time.Now().UTC(),
		Scopes: []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite},
	}
	store.apiTokens[token.ID] = token
	return AuthToken{Token: token, User: store.users[userID]}
}

func batchImport(t *testing.T, svc *App, auth AuthToken, input string) domain.BatchWriteResult {
	t.Helper()
	raw, err := svc.BatchUpsertProfileEntries(t.Context(), auth, []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	var result domain.BatchWriteResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func restoreTo(t *testing.T, svc *App, store *fakeStore, userID, revisionID string) {
	t.Helper()
	revs := store.revisionsFor(userID)
	res, err := svc.RestoreProfile(t.Context(), userID, revisionID, RestoreInput{CurrentRevisionID: revs[len(revs)-1].ID, Mode: RestoreModeRestoreOnly})
	if err != nil || !res.Restored {
		t.Fatalf("restore = %+v, %v", res, err)
	}
}

func decodedSnapshot(t *testing.T, rev domain.ProfileRevision) domain.SnapshotContent {
	t.Helper()
	snap, err := domain.DecodeProfileSnapshot([]byte(rev.SnapshotJSON), rev.SnapshotSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// profile-write.v1 section 4.2: restoring past an import leaves only the section it created.
func TestRestoreUndoesAOneCallImport(t *testing.T) {
	svc, store, userID := newMember(t)
	auth := importToken(store, userID)
	work := sectionID(t, svc, userID, "work")
	skills := sectionID(t, svc, userID, "skills")
	sectionsBefore := map[string]domain.ProfileSection{}
	for id, s := range store.profileSections {
		sectionsBefore[id] = s
	}
	input := `{"schema_version":1,
		"basics":{"expected_version":0,"name":"Jordan Example","title":"Data Engineer","email":"jordan@example.com","phone":"","location":{},"links":[],"summary_variants":[],"custom":{}},
		"sections":[{"ref":"talks","title":"Conference Talks"}],
		"entries":[
			{"section_id":"` + work + `","data":` + workData + `},
			{"section_id":"` + skills + `","data":{"name":"Go"}},
			{"section_ref":"talks","data":{"title":"Pipelines on a Budget"}},
			{"section_ref":"talks","data":{"title":"Testing Data Loads"}}]}`

	imported := batchImport(t, svc, auth, input)

	revs := store.revisionsFor(userID)
	if len(revs) != 2 || revs[0].CreatedBy != "system" || revs[0].ChangeSummary != "Starting profile" ||
		revs[1].CreatedBy != "agent" || revs[1].APITokenID == nil || *revs[1].APITokenID != auth.Token.ID {
		t.Fatalf("revisions = %+v, want the starting profile and one agent revision", revs)
	}
	doc := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: domain.NewID(), Version: 1, ContentJSON: `{"a":1}`, ContentSchemaVersion: 1,
		SourceProfileRevisionID: revs[1].ID, CreatedBy: "agent", CreatedAt: time.Unix(1, 0).UTC(),
	}
	docKey := documentVersionKey{documentID: doc.DocumentID, version: 1}
	store.revisions[docKey] = doc

	restoreTo(t, svc, store, userID, revs[0].ID)

	talks := imported.Sections[0].SectionID
	if s := store.profileSections[talks]; s.DeletedAt != nil || !s.IsHidden || s.Slug != "conference-talks" {
		t.Errorf("imported section = %+v, want live and hidden", s)
	}
	for _, e := range store.profileEntries {
		if e.DeletedAt == nil {
			t.Errorf("entry %s is still live in section %s", e.ID, e.SectionID)
		}
	}
	for id, s := range sectionsBefore {
		if !reflect.DeepEqual(store.profileSections[id], s) {
			t.Errorf("section %s changed: %+v -> %+v", s.Slug, s, store.profileSections[id])
		}
	}
	revs = store.revisionsFor(userID)
	after := decodedSnapshot(t, revs[len(revs)-1])
	after.Sections = slices.DeleteFunc(after.Sections, func(s domain.SnapshotSection) bool { return s.ID == talks })
	if starting := decodedSnapshot(t, revs[0]); !reflect.DeepEqual(after, starting) {
		t.Errorf("restored snapshot = %+v, want the starting profile %+v", after, starting)
	}
	if !reflect.DeepEqual(store.revisions[docKey], doc) || len(store.revisions) != 1 {
		t.Errorf("saved documents changed: %+v", store.revisions)
	}

	again := batchImport(t, svc, auth, `{"schema_version":1,"sections":[{"ref":"talks","title":"Conference Talks"}]}`)
	if got := again.Sections[0]; got.Slug != "conference-talks-2" || got.SectionID == talks {
		t.Errorf("repeat import section = %+v, want a new section with slug conference-talks-2", got)
	}
}

func TestRestoreReturnsADeletedSectionWithItsIDsAndHidesItsReplacement(t *testing.T) {
	svc, store, userID := newMember(t)
	ctx := t.Context()
	session := memberSession(store, userID)
	withTalk := func(title string) (domain.ProfileSection, domain.ProfileEntry) {
		t.Helper()
		section, err := svc.CreateProfileSection(ctx, session, "Talks")
		if err != nil {
			t.Fatal(err)
		}
		entry, err := svc.CreateProfileEntry(ctx, session, section.ID, json.RawMessage(`{"title":"`+title+`"}`), domain.DisplayFlags{})
		if err != nil {
			t.Fatal(err)
		}
		return section, entry
	}
	original, originalEntry := withTalk("Pipelines on a Budget")
	revs := store.revisionsFor(userID)
	target := revs[len(revs)-1].ID
	if err := svc.DeleteProfileEntry(ctx, session, originalEntry.ID, originalEntry.Version); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProfileSection(ctx, session, original.ID, original.Version); err != nil {
		t.Fatal(err)
	}
	replacement, replacementEntry := withTalk("Testing Data Loads")
	if replacement.Slug != "talks-2" {
		t.Fatalf("replacement slug = %s, want talks-2", replacement.Slug)
	}

	restoreTo(t, svc, store, userID, target)

	if s := store.profileSections[original.ID]; s.DeletedAt != nil || s.IsHidden || s.Slug != "talks" || s.Title != "Talks" {
		t.Errorf("original section = %+v, want it back as talks", s)
	}
	if e := store.profileEntries[originalEntry.ID]; e.DeletedAt != nil || e.SectionID != original.ID {
		t.Errorf("original entry = %+v, want it live in its section", e)
	}
	if s := store.profileSections[replacement.ID]; s.DeletedAt != nil || !s.IsHidden || s.Slug != "talks-2" {
		t.Errorf("replacement section = %+v, want live and hidden", s)
	}
	if e := store.profileEntries[replacementEntry.ID]; e.DeletedAt == nil {
		t.Error("the replacement's entry is still live")
	}
}

// profile-write.v1 section 3.2: the section cap applies only to creating.
func TestRestorePastTheSectionCapLeavesOtherWritesWorking(t *testing.T) {
	svc, store, userID := newMember(t)
	ctx := t.Context()
	session := memberSession(store, userID)
	liveSections := func() []domain.ProfileSection {
		t.Helper()
		sections, err := store.ListProfileSections(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		return sections
	}
	var last domain.ProfileSection
	for len(liveSections()) < domain.MaxLiveSections {
		var err error
		if last, err = svc.CreateProfileSection(ctx, session, "Extra"); err != nil {
			t.Fatal(err)
		}
	}
	revs := store.revisionsFor(userID)
	target := revs[len(revs)-1].ID
	if err := svc.DeleteProfileSection(ctx, session, last.ID, last.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateProfileSection(ctx, session, "Replacement"); err != nil {
		t.Fatal(err)
	}

	restoreTo(t, svc, store, userID, target)

	sections := liveSections()
	if len(sections) != domain.MaxLiveSections+1 {
		t.Fatalf("live sections = %d, want %d", len(sections), domain.MaxLiveSections+1)
	}
	restored := store.profileSections[last.ID]
	if _, err := svc.UpdateProfileSection(ctx, session, restored.ID, SectionUpdate{ExpectedVersion: restored.Version, Title: "Renamed"}); err != nil {
		t.Errorf("rename: %v", err)
	}
	sections = liveSections()
	sections[0], sections[1] = sections[1], sections[0]
	order := make([]string, len(sections))
	moved := make([]domain.MovedRow, len(sections))
	for i, s := range sections {
		order[i], moved[i] = s.ID, domain.MovedRow{ID: s.ID, ExpectedVersion: s.Version}
	}
	if _, err := svc.ReorderProfileSections(ctx, session, order, moved); err != nil {
		t.Errorf("reorder: %v", err)
	}
	if got := liveSections(); got[0].ID != order[0] || got[1].ID != order[1] {
		t.Error("the reorder was not stored")
	}
	if _, err := svc.CreateProfileEntry(ctx, session, restored.ID, json.RawMessage(`{"title":"Still Writable"}`), domain.DisplayFlags{}); err != nil {
		t.Errorf("new entry: %v", err)
	}
	_, err := svc.CreateProfileSection(ctx, session, "One Too Many")
	wantCode(t, err, "invalid_input", "title")
}
