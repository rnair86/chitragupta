package app

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func liveSection(t *testing.T, svc *App, userID, sectionID string) domain.ProfileSection {
	t.Helper()
	p, err := svc.GetProfile(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Sections {
		if s.ID == sectionID {
			return s
		}
	}
	t.Fatalf("no live section %s", sectionID)
	return domain.ProfileSection{}
}

func TestCreateProfileSectionIsCustomVisibleAndLast(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)

	created, err := svc.CreateProfileSection(ctx, session, "  Conference Talks ")
	if err != nil {
		t.Fatal(err)
	}
	want := domain.ProfileSection{
		ID: created.ID, UserID: userID, Slug: "conference-talks", Title: "Conference Talks",
		EntryType: domain.EntryTypeGeneric, SortOrder: 10, IsCustom: true, Version: 1, Entries: []domain.ProfileEntry{},
	}
	if !reflect.DeepEqual(created, want) {
		t.Errorf("created = %+v, want %+v", created, want)
	}
	if got := liveSection(t, svc, userID, created.ID); !reflect.DeepEqual(got, want) {
		t.Errorf("stored = %+v, want %+v", got, want)
	}

	revs := store.revisionsFor(userID)
	if len(revs) != 2 || revs[0].CreatedBy != "system" || revs[0].ChangeSummary != "Starting profile" || revs[1].CreatedBy != "user" {
		t.Errorf("revisions = %+v, want Starting profile then one user revision", revs)
	}

	again, err := svc.CreateProfileSection(ctx, session, "Conference Talks")
	if err != nil {
		t.Fatal(err)
	}
	if again.Slug != "conference-talks-2" || again.SortOrder != 11 || again.Title != "Conference Talks" {
		t.Errorf("second section = %+v, want a duplicate title with a suffixed slug", again)
	}
	if n := len(store.revisionsFor(userID)); n != 3 {
		t.Errorf("revisions = %d, want 3", n)
	}
}

func TestCreateProfileSectionNeverReusesADeletedSlugAndIgnoresDeletedOrder(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	deletedAt := time.Unix(1, 0).UTC()
	if err := store.CreateProfileSection(ctx, domain.ProfileSection{
		ID: domain.NewID(), UserID: userID, Slug: "talks", Title: "Talks", EntryType: domain.EntryTypeGeneric,
		SortOrder: 99, IsCustom: true, DeletedAt: &deletedAt,
	}); err != nil {
		t.Fatal(err)
	}

	created, err := svc.CreateProfileSection(ctx, memberSession(store, userID), "Talks")
	if err != nil {
		t.Fatal(err)
	}
	if created.Slug != "talks-2" || created.SortOrder != 10 {
		t.Errorf("created slug %q at %d, want talks-2 at 10", created.Slug, created.SortOrder)
	}
}

func TestProfileSectionCapAppliesOnlyToCreating(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	// Ten standard sections plus 40 custom ones reach the cap.
	var last domain.ProfileSection
	for i := range 40 {
		var err error
		if last, err = svc.CreateProfileSection(ctx, session, fmt.Sprintf("Extra %d", i)); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	before := maps.Clone(store.profileSections)
	revisions := len(store.revisionsFor(userID))

	_, err := svc.CreateProfileSection(ctx, session, "One too many")
	wantCode(t, err, "invalid_input", "title")
	if !reflect.DeepEqual(store.profileSections, before) || len(store.revisionsFor(userID)) != revisions {
		t.Error("a refused create changed sections or revisions")
	}

	if _, err := svc.UpdateProfileSection(ctx, session, last.ID, SectionUpdate{ExpectedVersion: 1, Title: "Renamed", IsHidden: true}); err != nil {
		t.Errorf("rename and hide at the cap: %v", err)
	}

	// A deleted section does not count.
	gone := store.profileSections[last.ID]
	deletedAt := time.Unix(1, 0).UTC()
	gone.DeletedAt = &deletedAt
	store.profileSections[last.ID] = gone
	if _, err := svc.CreateProfileSection(ctx, session, "Replacement"); err != nil {
		t.Errorf("create with 49 live sections: %v", err)
	}
}

func TestUpdateProfileSectionRenamesAndHides(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	work := sectionID(t, svc, userID, "work")
	entry, err := svc.CreateProfileEntry(ctx, session, work, []byte(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	before := liveSection(t, svc, userID, work)
	revisions := len(store.revisionsFor(userID))

	saved, err := svc.UpdateProfileSection(ctx, session, work, SectionUpdate{ExpectedVersion: 1, Title: " Experience ", IsHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	want := before
	want.Title, want.IsHidden, want.Version = "Experience", true, 2
	if !reflect.DeepEqual(saved, want) || len(saved.Entries) != 1 || saved.Entries[0].ID != entry.ID {
		t.Errorf("saved = %+v, want %+v", saved, want)
	}
	if got := liveSection(t, svc, userID, work); !reflect.DeepEqual(got, want) {
		t.Errorf("stored = %+v, want %+v", got, want)
	}
	if revs := store.revisionsFor(userID); len(revs) != revisions+1 || revs[len(revs)-1].CreatedBy != "user" {
		t.Errorf("revisions = %d, want one more user revision", len(revs))
	}

	// An equal request, even from the same version, writes nothing.
	same, err := svc.UpdateProfileSection(ctx, session, work, SectionUpdate{ExpectedVersion: 2, Title: "Experience", IsHidden: true})
	if err != nil {
		t.Fatal(err)
	}
	if same.Version != 2 || len(store.revisionsFor(userID)) != revisions+1 {
		t.Errorf("equal request: version %d, revisions %d", same.Version, len(store.revisionsFor(userID)))
	}

	shown, err := svc.UpdateProfileSection(ctx, session, work, SectionUpdate{ExpectedVersion: 2, Title: "Experience"})
	if err != nil {
		t.Fatal(err)
	}
	if shown.IsHidden || shown.Version != 3 || shown.Slug != "work" {
		t.Errorf("shown = %+v", shown)
	}
}

func TestUpdateProfileSectionRejectsAndWritesNothing(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	_, _, otherID := newMemberNamed(t, svc, store, "other")
	work := sectionID(t, svc, userID, "work")
	foreign := sectionID(t, svc, otherID, "work")
	deleted := sectionID(t, svc, userID, "awards")
	row := store.profileSections[deleted]
	deletedAt := time.Unix(1, 0).UTC()
	row.DeletedAt = &deletedAt
	store.profileSections[deleted] = row
	before := maps.Clone(store.profileSections)
	change := SectionUpdate{ExpectedVersion: 1, Title: "Changed"}

	for name, id := range map[string]string{"unknown": domain.NewID(), "malformed": "nope", "deleted": deleted, "another member's": foreign} {
		if _, err := svc.UpdateProfileSection(ctx, session, id, change); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s section: %v, want ErrNotFound", name, err)
		}
	}
	for _, stale := range []SectionUpdate{
		{ExpectedVersion: 2, Title: "Changed"},
		// A stale version conflicts even when the request equals the stored values.
		{ExpectedVersion: 2, Title: "Work"},
	} {
		_, err := svc.UpdateProfileSection(ctx, session, work, stale)
		if !errors.Is(err, domain.ErrConflict) {
			t.Errorf("stale %+v: %v, want ErrConflict", stale, err)
		}
		wantCode(t, err, "conflict", "expected_version")
	}
	_, err := svc.UpdateProfileSection(ctx, session, work, SectionUpdate{ExpectedVersion: 1, Title: " "})
	wantCode(t, err, "invalid_input", "title")
	_, err = svc.CreateProfileSection(ctx, session, "two\nlines")
	wantCode(t, err, "invalid_input", "title")

	if !reflect.DeepEqual(store.profileSections, before) || len(store.revisionsFor(userID)) != 0 {
		t.Error("a refused section write changed sections or revisions")
	}
}

func TestDeleteProfileSectionKeepsTheRowAndReservesTheSlug(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	created, err := svc.CreateProfileSection(ctx, session, "Talks")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := svc.CreateProfileEntry(ctx, session, created.ID, []byte(`{"title":"A"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProfileEntry(ctx, session, entry.ID, 1); err != nil {
		t.Fatal(err)
	}
	revisions := len(store.revisionsFor(userID))

	if err := svc.DeleteProfileSection(ctx, session, created.ID, 1); err != nil {
		t.Fatal(err)
	}
	row := store.profileSections[created.ID]
	if row.DeletedAt == nil || row.Version != 2 {
		t.Errorf("row after delete = %+v, want deleted_at set at version 2", row)
	}
	p, err := svc.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(p.Sections, func(s domain.ProfileSection) bool { return s.ID == created.ID }) {
		t.Error("the deleted section is still in the profile")
	}
	revs := store.revisionsFor(userID)
	if len(revs) != revisions+1 || revs[len(revs)-1].CreatedBy != "user" {
		t.Errorf("revisions = %+v, want one more user revision", revs)
	}
	if err := svc.DeleteProfileSection(ctx, session, created.ID, 2); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second delete = %v, want ErrNotFound", err)
	}

	again, err := svc.CreateProfileSection(ctx, session, "Talks")
	if err != nil {
		t.Fatal(err)
	}
	if again.Slug != "talks-2" {
		t.Errorf("slug = %q, want talks-2", again.Slug)
	}
}

func TestDeleteProfileSectionChecksInOrderAndWritesNothing(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	_, _, otherID := newMemberNamed(t, svc, store, "other")
	foreign := sectionID(t, svc, otherID, "work")
	work := sectionID(t, svc, userID, "work")
	full, err := svc.CreateProfileSection(ctx, session, "Talks")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateProfileEntry(ctx, session, full.ID, []byte(`{"title":"A"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateProfileEntry(ctx, session, work, []byte(workData), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	before := maps.Clone(store.profileSections)
	revisions := len(store.revisionsFor(userID))

	for name, id := range map[string]string{"unknown": domain.NewID(), "malformed": "nope", "another member's": foreign} {
		if err := svc.DeleteProfileSection(ctx, session, id, 1); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s section: %v, want ErrNotFound", name, err)
		}
	}
	// A standard section is refused ahead of its stale version and its entries.
	wantCode(t, svc.DeleteProfileSection(ctx, session, work, 9), "invalid_input", "section_id")
	// A stale version is refused ahead of the entries.
	err = svc.DeleteProfileSection(ctx, session, full.ID, 2)
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("stale: %v, want ErrConflict", err)
	}
	wantCode(t, err, "conflict", "expected_version")
	err = svc.DeleteProfileSection(ctx, session, full.ID, 1)
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("with entries: %v, want ErrConflict", err)
	}
	wantCode(t, err, "conflict", "section_id")

	if !reflect.DeepEqual(store.profileSections, before) || len(store.revisionsFor(userID)) != revisions {
		t.Error("a refused delete changed sections or revisions")
	}
}

func TestProfileSectionWritesRecheckTheSessionInsideTheTransaction(t *testing.T) {
	operations := []struct {
		name string
		run  func(svc *App, session domain.Session, work string) error
	}{
		{"create", func(svc *App, session domain.Session, _ string) error {
			_, err := svc.CreateProfileSection(t.Context(), session, "Talks")
			return err
		}},
		{"update", func(svc *App, session domain.Session, work string) error {
			_, err := svc.UpdateProfileSection(t.Context(), session, work, SectionUpdate{ExpectedVersion: 1, Title: "Changed"})
			return err
		}},
		// The session is checked before the target is looked up.
		{"update of an unknown section", func(svc *App, session domain.Session, _ string) error {
			_, err := svc.UpdateProfileSection(t.Context(), session, domain.NewID(), SectionUpdate{ExpectedVersion: 1, Title: "Changed"})
			return err
		}},
		{"delete of an unknown section", func(svc *App, session domain.Session, _ string) error {
			return svc.DeleteProfileSection(t.Context(), session, domain.NewID(), 1)
		}},
	}
	for _, op := range operations {
		for _, tc := range sessionDenialCases() {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				svc, store, userID := newMember(t)
				session := memberSession(store, userID)
				work := sectionID(t, svc, userID, "work")
				sectionsBefore := maps.Clone(store.profileSections)

				if tc.setClock != nil {
					tc.setClock(svc, session)
				}
				tc.mutate(store, userID, session)
				tc.want(t, op.run(svc, session, work))

				if !reflect.DeepEqual(store.profileSections, sectionsBefore) || len(store.revisionsFor(userID)) != 0 {
					t.Error("a refused section write changed sections or revisions")
				}
			})
		}
	}
}
