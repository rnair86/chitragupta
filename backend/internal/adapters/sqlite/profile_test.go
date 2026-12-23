package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestMigration0004BackfillsDefaultSectionsForExistingMembersOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.db")

	allSteps, err := loadSteps()
	if err != nil {
		t.Fatal(err)
	}
	if len(allSteps) < 4 {
		t.Fatalf("expected at least 4 migration steps, got %d", len(allSteps))
	}

	// Open at schema 0002 (Phase 3) and create an admin and an existing member.
	oldStore, err := openWithSteps(ctx, path, testOptions, allSteps[:2])
	if err != nil {
		t.Fatalf("open at schema 0002: %v", err)
	}
	now := time.Now().UTC()
	adminID := domain.NewID()
	memberID := domain.NewID()
	err = oldStore.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, domain.User{
			ID: adminID, Username: "admin", PasswordHash: "hash", Role: domain.RoleAdmin, CreatedAt: now,
		}); err != nil {
			return err
		}
		return tx.CreateUser(ctx, domain.User{
			ID: memberID, Username: "legacy_member", PasswordHash: "hash", Role: domain.RoleUser, CreatedAt: now,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := oldStore.Close(); err != nil {
		t.Fatal(err)
	}

	// Upgrade to current schema (0003 + 0004).
	upgraded := openTest(t, path)

	for _, table := range []string{"profile_basics", "profile_sections", "profile_entries", "profile_revisions"} {
		var strict int
		if err := upgraded.writer.QueryRow(`SELECT strict FROM pragma_table_list(?)`, table).Scan(&strict); err != nil || strict != 1 {
			t.Errorf("table %s strict = %d, err = %v; want 1", table, strict, err)
		}
	}

	adminSections, err := upgraded.ListProfileSections(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	if len(adminSections) != 0 {
		t.Errorf("admin got %d sections, want 0", len(adminSections))
	}

	memberSections, err := upgraded.ListProfileSections(ctx, memberID)
	if err != nil {
		t.Fatal(err)
	}
	wantDefaults := domain.DefaultSections()
	if len(memberSections) != len(wantDefaults) {
		t.Fatalf("migrated member got %d sections, want %d", len(memberSections), len(wantDefaults))
	}
	for i, want := range wantDefaults {
		got := memberSections[i]
		if got.Slug != want.Slug || got.Title != want.Title || got.EntryType != want.EntryType || got.SortOrder != want.SortOrder {
			t.Errorf("section[%d] = %+v, want slug=%q title=%q type=%q order=%d",
				i, got, want.Slug, want.Title, want.EntryType, want.SortOrder)
		}
		if got.IsHidden || got.IsCustom {
			t.Errorf("section[%d] should be standard and visible: %+v", i, got)
		}
		parsed, err := uuid.Parse(got.ID)
		if err != nil || parsed[6]>>4 != 7 {
			t.Errorf("section[%d] ID %q is not a valid UUIDv7: %v", i, got.ID, err)
		}
	}

	if _, err := upgraded.ProfileBasicsByUser(ctx, memberID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ProfileBasicsByUser for migrated member = %v, want ErrNotFound", err)
	}
}

func TestProfileStoreIsolationAndSoftDeleteFiltering(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "profile.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)

	userA := domain.NewID()
	userB := domain.NewID()
	secA := domain.NewID()
	secADeleted := domain.NewID()
	secB := domain.NewID()
	entryALive := domain.NewID()
	entryADeleted := domain.NewID()
	entryBLive := domain.NewID()
	deletedAt := now

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, u := range []domain.User{
			{ID: userA, Username: "alice", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
			{ID: userB, Username: "bob", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
		} {
			if err := tx.CreateUser(ctx, u); err != nil {
				return err
			}
		}
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{
			UserID:   userA,
			Name:     "Alice Example",
			Title:    "Engineer",
			Email:    "alice@example.com",
			Location: domain.Location{City: "Austin", CountryCode: "US"},
			Links:    []domain.Link{{Label: "Site", URL: "https://example.com/alice"}},
			SummaryVariants: []domain.SummaryVariant{
				{ID: domain.NewID(), Name: "Default", Summary: "Builds systems."},
			},
			Custom:  map[string]any{"pronouns": "she/her"},
			Version: 1,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileSection(ctx, domain.ProfileSection{
			ID: secA, UserID: userA, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork, SortOrder: 0,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileSection(ctx, domain.ProfileSection{
			ID: secADeleted, UserID: userA, Slug: "old", Title: "Old", EntryType: domain.EntryTypeGeneric, SortOrder: 1, IsCustom: true, DeletedAt: &deletedAt,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileSection(ctx, domain.ProfileSection{
			ID: secB, UserID: userB, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork, SortOrder: 0,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: entryALive, UserID: userA, SectionID: secA, EntryType: domain.EntryTypeWork,
			Data:         map[string]any{"name": "Acme", "position": "Engineer", "startDate": "2022-01"},
			DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: entryADeleted, UserID: userA, SectionID: secA, EntryType: domain.EntryTypeWork,
			Data:         map[string]any{"name": "Deleted Co", "position": "Dev", "startDate": "2020-01"},
			DisplayStyle: "full", SortOrder: 1, Version: 2, DeletedAt: &deletedAt, UpdatedAt: now,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: entryBLive, UserID: userB, SectionID: secB, EntryType: domain.EntryTypeWork,
			Data:         map[string]any{"name": "Bob Co", "position": "Lead", "startDate": "2021-01"},
			DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return tx.CreateProfileRevision(ctx, domain.ProfileRevision{
			ID: domain.NewID(), UserID: userA, Version: 1,
			SnapshotJSON:          `{"basics":{},"sections":[],"snapshot_schema_version":1}`,
			SnapshotSchemaVersion: 1, ContentHash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", CreatedBy: "user", CreatedAt: now,
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	basicsA, err := store.ProfileBasicsByUser(ctx, userA)
	if err != nil {
		t.Fatal(err)
	}
	if basicsA.Name != "Alice Example" || basicsA.Version != 1 || basicsA.Location.City != "Austin" || len(basicsA.Links) != 1 {
		t.Errorf("basicsA = %+v", basicsA)
	}
	if _, err := store.ProfileBasicsByUser(ctx, userB); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("basicsB err = %v, want ErrNotFound", err)
	}

	sectionsA, err := store.ListProfileSections(ctx, userA)
	if err != nil {
		t.Fatal(err)
	}
	if len(sectionsA) != 1 || sectionsA[0].ID != secA {
		t.Errorf("sectionsA = %+v, want only %s", sectionsA, secA)
	}

	entriesA, err := store.ListProfileEntries(ctx, userA)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesA) != 1 || entriesA[0].ID != entryALive {
		t.Errorf("entriesA = %+v, want only %s", entriesA, entryALive)
	}

	entriesB, err := store.ListProfileEntries(ctx, userB)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesB) != 1 || entriesB[0].ID != entryBLive {
		t.Errorf("entriesB = %+v, want only %s", entriesB, entryBLive)
	}

	// Composite FK rejects cross-user section and mismatched entry_type.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: domain.NewID(), UserID: userA, SectionID: secB, EntryType: domain.EntryTypeWork,
			Data: map[string]any{"name": "Cross User"}, DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		})
	})
	if err == nil {
		t.Errorf("expected foreign key error for cross-user section_id")
	}
	err = store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: domain.NewID(), UserID: userA, SectionID: secA, EntryType: domain.EntryTypeSkill,
			Data: map[string]any{"name": "Wrong Type"}, DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		})
	})
	if err == nil {
		t.Errorf("expected foreign key error for mismatched entry_type")
	}
	// content_hash CHECK rejects non-SHA-256 hex.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateProfileRevision(ctx, domain.ProfileRevision{
			ID: domain.NewID(), UserID: userA, Version: 2,
			SnapshotJSON:          `{"basics":{},"sections":[],"snapshot_schema_version":1}`,
			SnapshotSchemaVersion: 1, ContentHash: "not-a-sha256", CreatedBy: "user", CreatedAt: now,
		})
	})
	if err == nil {
		t.Errorf("expected CHECK constraint error for invalid content_hash")
	}
}

func TestProfileEntryReadsAndWritesAreOwnerScoped(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "entries.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	deletedAt := now

	userA, userB := domain.NewID(), domain.NewID()
	secA, secADeleted, secB := domain.NewID(), domain.NewID(), domain.NewID()
	entryA, entryADeleted := domain.NewID(), domain.NewID()

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, u := range []domain.User{
			{ID: userA, Username: "alice", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
			{ID: userB, Username: "bob", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
		} {
			if err := tx.CreateUser(ctx, u); err != nil {
				return err
			}
		}
		for _, s := range []domain.ProfileSection{
			{ID: secA, UserID: userA, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork},
			{ID: secADeleted, UserID: userA, Slug: "old", Title: "Old", EntryType: domain.EntryTypeGeneric, IsCustom: true, DeletedAt: &deletedAt},
			{ID: secB, UserID: userB, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork},
		} {
			if err := tx.CreateProfileSection(ctx, s); err != nil {
				return err
			}
		}
		for _, e := range []domain.ProfileEntry{
			{ID: entryA, UserID: userA, SectionID: secA, EntryType: domain.EntryTypeWork, SortOrder: 3, Version: 1, UpdatedAt: now,
				Data: map[string]any{"name": "Acme", "position": "Engineer", "startDate": "2022-01", "custom": map[string]any{"ratio": json.Number("1.0")}}},
			{ID: entryADeleted, UserID: userA, SectionID: secA, EntryType: domain.EntryTypeWork, SortOrder: 9, Version: 2, UpdatedAt: now, DeletedAt: &deletedAt,
				Data: map[string]any{"name": "Gone", "position": "Dev", "startDate": "2020"}},
		} {
			if err := tx.CreateProfileEntry(ctx, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("section by id", func(t *testing.T) {
		sec, err := store.ProfileSectionByID(ctx, userA, secA)
		if err != nil || sec.ID != secA || sec.EntryType != domain.EntryTypeWork {
			t.Fatalf("ProfileSectionByID = %+v, %v", sec, err)
		}
		for name, args := range map[string][2]string{"foreign": {userB, secA}, "deleted": {userA, secADeleted}, "unknown": {userA, domain.NewID()}} {
			if _, err := store.ProfileSectionByID(ctx, args[0], args[1]); !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("%s section err = %v, want ErrNotFound", name, err)
			}
		}
	})

	t.Run("entry by id keeps number tokens", func(t *testing.T) {
		e, err := store.ProfileEntryByID(ctx, userA, entryA)
		if err != nil {
			t.Fatal(err)
		}
		if e.SectionID != secA || e.Version != 1 || e.SortOrder != 3 {
			t.Errorf("entry = %+v", e)
		}
		custom, _ := e.Data["custom"].(map[string]any)
		if custom["ratio"] != json.Number("1.0") {
			t.Errorf("custom.ratio = %#v, want json.Number(\"1.0\")", custom["ratio"])
		}
		for name, args := range map[string][2]string{"foreign": {userB, entryA}, "deleted": {userA, entryADeleted}, "unknown": {userA, domain.NewID()}} {
			if _, err := store.ProfileEntryByID(ctx, args[0], args[1]); !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("%s entry err = %v, want ErrNotFound", name, err)
			}
		}
		listed, err := store.ListProfileEntries(ctx, userA)
		if err != nil || len(listed) != 1 {
			t.Fatalf("ListProfileEntries = %+v, %v", listed, err)
		}
		if c, _ := listed[0].Data["custom"].(map[string]any); c["ratio"] != json.Number("1.0") {
			t.Errorf("listed custom.ratio = %#v, want json.Number(\"1.0\")", c["ratio"])
		}
	})

	t.Run("next sort order counts live entries only", func(t *testing.T) {
		n, err := store.NextEntrySortOrder(ctx, userA, secA)
		if err != nil || n != 4 {
			t.Errorf("NextEntrySortOrder(secA) = %d, %v; want 4", n, err)
		}
		n, err = store.NextEntrySortOrder(ctx, userB, secB)
		if err != nil || n != 0 {
			t.Errorf("NextEntrySortOrder(empty) = %d, %v; want 0", n, err)
		}
	})

	t.Run("update", func(t *testing.T) {
		later := now.Add(time.Minute)
		next := domain.ProfileEntry{ID: entryA, UserID: userA, Version: 2, UpdatedAt: later, DisplayStyle: "compact", IsFeatured: true,
			Data: map[string]any{"name": "Acme", "position": "Lead", "startDate": "2022-01"}}
		if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateProfileEntry(ctx, next) }); err != nil {
			t.Fatal(err)
		}
		got, err := store.ProfileEntryByID(ctx, userA, entryA)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 || got.Data["position"] != "Lead" || !got.UpdatedAt.Equal(later) || got.SortOrder != 3 || got.DisplayStyle != "compact" || !got.IsFeatured {
			t.Errorf("after update = %+v", got)
		}
		foreign := next
		foreign.UserID = userB
		if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateProfileEntry(ctx, foreign) }); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("foreign update err = %v, want ErrNotFound", err)
		}
		gone := next
		gone.ID = entryADeleted
		if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateProfileEntry(ctx, gone) }); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("deleted update err = %v, want ErrNotFound", err)
		}
	})

	t.Run("soft delete", func(t *testing.T) {
		del := func(user string) error {
			return store.InTx(ctx, func(tx domain.Tx) error { return tx.SoftDeleteProfileEntry(ctx, user, entryA, 3, now) })
		}
		if err := del(userB); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("foreign delete err = %v, want ErrNotFound", err)
		}
		if err := del(userA); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ProfileEntryByID(ctx, userA, entryA); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("deleted entry still readable: %v", err)
		}
		var version int
		var deleted sql.NullInt64
		if err := store.readers.QueryRowContext(ctx, `SELECT version, deleted_at FROM profile_entries WHERE id = ?`, entryA).Scan(&version, &deleted); err != nil {
			t.Fatal(err)
		}
		if version != 3 || !deleted.Valid {
			t.Errorf("row after delete: version %d, deleted_at %v", version, deleted)
		}
		if err := del(userA); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("second delete err = %v, want ErrNotFound", err)
		}
	})
}

func TestMigration0008GivesExistingSectionsVersionOne(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	allSteps, err := loadSteps()
	if err != nil {
		t.Fatal(err)
	}
	if len(allSteps) < 8 {
		t.Fatalf("expected at least 8 migration steps, got %d", len(allSteps))
	}
	old, err := openWithSteps(ctx, path, testOptions, allSteps[:7])
	if err != nil {
		t.Fatalf("open at schema 0007: %v", err)
	}
	userID, sectionID := domain.NewID(), domain.NewID()
	// Schema 0007 predates the version column, so write the rows by SQL, which also
	// proves the upgrade keeps rows that exist before it.
	if _, err := old.writer.ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, 'legacy', 'h', 'user', 1)`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := old.writer.ExecContext(ctx, `INSERT INTO profile_sections (id, user_id, slug, title, entry_type) VALUES (?, ?, 'extra', 'Extra', 'generic')`, sectionID, userID); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded := openTest(t, path)
	sections := mustSections(t, upgraded, userID)
	if len(sections) == 0 {
		t.Fatal("the upgrade lost the section")
	}
	for _, s := range sections {
		if s.Version != 1 {
			t.Errorf("section %s version = %d after upgrade, want 1", s.Slug, s.Version)
		}
	}
	live, err := upgraded.ListProfileSections(ctx, userID)
	if err != nil || len(live) != 1 || live[0].Version != 1 {
		t.Fatalf("live sections after upgrade = %+v, %v, want one at version 1", live, err)
	}
	if byID, err := upgraded.ProfileSectionByID(ctx, userID, sectionID); err != nil || byID.Version != 1 {
		t.Errorf("section by ID after upgrade = %+v, %v, want version 1", byID, err)
	}
	// A restore write is visible to the live list, which the profile view is built from.
	err = upgraded.InTx(ctx, func(tx domain.Tx) error {
		return tx.UpdateProfileSectionForRestore(ctx, domain.ProfileSection{ID: sectionID, UserID: userID, Title: "Extra", Version: 2, IsHidden: true})
	})
	if err != nil {
		t.Fatal(err)
	}
	if live, err := upgraded.ListProfileSections(ctx, userID); err != nil || len(live) != 1 || live[0].Version != 2 || !live[0].IsHidden {
		t.Errorf("live sections after a restore write = %+v, %v, want version 2 and hidden", live, err)
	}
	if _, err := upgraded.writer.ExecContext(ctx, `UPDATE profile_sections SET version = 0 WHERE user_id = ?`, userID); err == nil {
		t.Error("version 0 was accepted, want the CHECK to refuse it")
	}
}

func mustSections(t *testing.T, s *Store, userID string) []domain.ProfileSection {
	t.Helper()
	out, err := s.ListAllProfileSectionsForUser(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRestoreStoreMethodsSeeSoftDeletedRowsAndStayInsideTheMember(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "restore.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	userA, userB := domain.NewID(), domain.NewID()
	secA, secADeleted, secB := domain.NewID(), domain.NewID(), domain.NewID()
	entryA, entryADeleted, entryB := domain.NewID(), domain.NewID(), domain.NewID()
	gone := now

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, u := range []domain.User{
			{ID: userA, Username: "alice", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
			{ID: userB, Username: "bob", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
		} {
			if err := tx.CreateUser(ctx, u); err != nil {
				return err
			}
		}
		for _, s := range []domain.ProfileSection{
			{ID: secA, UserID: userA, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork},
			{ID: secADeleted, UserID: userA, Slug: "old", Title: "Old", EntryType: domain.EntryTypeWork, SortOrder: 1, IsCustom: true, DeletedAt: &gone, Version: 3},
			{ID: secB, UserID: userB, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork},
		} {
			if err := tx.CreateProfileSection(ctx, s); err != nil {
				return err
			}
		}
		for _, e := range []domain.ProfileEntry{
			{ID: entryA, UserID: userA, SectionID: secA, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Acme"}, DisplayStyle: "full", Version: 1, UpdatedAt: now},
			{ID: entryADeleted, UserID: userA, SectionID: secA, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Old Co"}, DisplayStyle: "full", SortOrder: 1, Version: 2, DeletedAt: &gone, UpdatedAt: now},
			{ID: entryB, UserID: userB, SectionID: secB, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Bob Co"}, DisplayStyle: "full", Version: 1, UpdatedAt: now},
		} {
			if err := tx.CreateProfileEntry(ctx, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	sections, err := store.ListAllProfileSectionsForUser(ctx, userA)
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 2 || sections[0].Version != 1 || sections[1].ID != secADeleted || sections[1].DeletedAt == nil || sections[1].Version != 3 {
		t.Errorf("sections = %+v, want the live and the soft-deleted section with their versions", sections)
	}
	// Past one batch of IDs, and with another member's and an unknown ID mixed in.
	ids := []string{entryA, entryADeleted, entryB, domain.NewID()}
	for range 1200 {
		ids = append(ids, domain.NewID())
	}
	entries, err := store.ProfileEntriesByIDs(ctx, userA, ids)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(entries, func(a, b domain.ProfileEntry) int { return strings.Compare(a.ID, b.ID) })
	want := []string{entryA, entryADeleted}
	slices.Sort(want)
	if len(entries) != 2 || entries[0].ID != want[0] || entries[1].ID != want[1] {
		t.Fatalf("entries = %+v, want only alice's live and soft-deleted entries", entries)
	}
	for _, e := range entries {
		if (e.ID == entryADeleted) != (e.DeletedAt != nil) {
			t.Errorf("entry %s deleted_at = %v", e.ID, e.DeletedAt)
		}
	}
	if none, err := store.ProfileEntriesByIDs(ctx, userA, nil); err != nil || len(none) != 0 {
		t.Errorf("no IDs = %+v, %v, want nothing", none, err)
	}

	// Un-delete a section and an entry, move the entry, and change values.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.UpdateProfileSectionForRestore(ctx, domain.ProfileSection{
			ID: secADeleted, UserID: userA, Title: "Renamed", SortOrder: 5, IsHidden: true, Version: 4,
		}); err != nil {
			return err
		}
		return tx.UpdateProfileEntryForRestore(ctx, domain.ProfileEntry{
			ID: entryADeleted, UserID: userA, SectionID: secADeleted, Data: map[string]any{"name": "Back"}, DisplayStyle: "compact",
			IsFeatured: true, SortOrder: 9, Version: 3, UpdatedAt: now.Add(time.Second),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	section, err := store.ProfileSectionByID(ctx, userA, secADeleted)
	if err != nil {
		t.Fatalf("restored section is not live: %v", err)
	}
	if section.Title != "Renamed" || section.SortOrder != 5 || !section.IsHidden || section.Version != 4 || section.Slug != "old" || !section.IsCustom {
		t.Errorf("section = %+v", section)
	}
	entry, err := store.ProfileEntryByID(ctx, userA, entryADeleted)
	if err != nil {
		t.Fatalf("restored entry is not live: %v", err)
	}
	if entry.SectionID != secADeleted || entry.Data["name"] != "Back" || entry.DisplayStyle != "compact" || !entry.IsFeatured || entry.SortOrder != 9 || entry.Version != 3 || !entry.UpdatedAt.Equal(now.Add(time.Second)) {
		t.Errorf("entry = %+v", entry)
	}

	// Soft-delete again through the restore method.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		deleted := now.Add(2 * time.Second)
		return tx.UpdateProfileEntryForRestore(ctx, domain.ProfileEntry{
			ID: entryA, UserID: userA, SectionID: secA, Data: map[string]any{"name": "Acme"}, DisplayStyle: "full", Version: 2, DeletedAt: &deleted, UpdatedAt: deleted,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProfileEntryByID(ctx, userA, entryA); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("soft-deleted entry err = %v, want ErrNotFound", err)
	}

	// Another member's rows are out of reach, by ID and by listing.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.UpdateProfileSectionForRestore(ctx, domain.ProfileSection{ID: secB, UserID: userA, Title: "Hijack", Version: 2}); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("foreign section update = %v, want ErrNotFound", err)
		}
		if err := tx.UpdateProfileEntryForRestore(ctx, domain.ProfileEntry{ID: entryB, UserID: userA, SectionID: secA, Data: map[string]any{}, DisplayStyle: "full", Version: 2, UpdatedAt: now}); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("foreign entry update = %v, want ErrNotFound", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := store.ProfileEntryByID(ctx, userB, entryB); err != nil || b.Data["name"] != "Bob Co" || b.Version != 1 {
		t.Errorf("bob's entry = %+v, %v, want untouched", b, err)
	}
	if got, err := store.ProfileEntriesByIDs(ctx, userB, []string{entryA, entryB}); err != nil || len(got) != 1 || got[0].ID != entryB {
		t.Errorf("entries by ID for bob = %+v, %v, want only his own", got, err)
	}

	// Basics: written exactly as given, including the version.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		return tx.UpsertProfileBasicsForRestore(ctx, domain.ProfileBasics{UserID: userA, Name: "Restored", Links: []domain.Link{}, SummaryVariants: []domain.SummaryVariant{}, Custom: map[string]any{}, Version: 6})
	})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := store.ProfileBasicsByUser(ctx, userA); err != nil || b.Name != "Restored" || b.Version != 6 {
		t.Errorf("basics = %+v, %v", b, err)
	}
}

func TestProfileEntriesByIDsReadsEveryBatchAndStaysInsideTheMember(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "batches.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	gone := now
	alice, bob := domain.NewID(), domain.NewID()
	secA, secB := domain.NewID(), domain.NewID()
	live, deleted, third, bobsLive, bobsDeleted := domain.NewID(), domain.NewID(), domain.NewID(), domain.NewID(), domain.NewID()

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, u := range []domain.User{
			{ID: alice, Username: "alice", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
			{ID: bob, Username: "bob", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now},
		} {
			if err := tx.CreateUser(ctx, u); err != nil {
				return err
			}
		}
		for _, s := range []domain.ProfileSection{
			{ID: secA, UserID: alice, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork},
			{ID: secB, UserID: bob, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork},
		} {
			if err := tx.CreateProfileSection(ctx, s); err != nil {
				return err
			}
		}
		for _, e := range []domain.ProfileEntry{
			{ID: live, UserID: alice, SectionID: secA, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Live"}, DisplayStyle: "full", Version: 1, UpdatedAt: now},
			{ID: deleted, UserID: alice, SectionID: secA, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Gone"}, DisplayStyle: "full", Version: 2, DeletedAt: &gone, UpdatedAt: now},
			{ID: third, UserID: alice, SectionID: secA, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Third"}, DisplayStyle: "full", Version: 1, UpdatedAt: now},
			{ID: bobsLive, UserID: bob, SectionID: secB, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Bob"}, DisplayStyle: "full", Version: 1, UpdatedAt: now},
			{ID: bobsDeleted, UserID: bob, SectionID: secB, EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Bob Gone"}, DisplayStyle: "full", Version: 2, DeletedAt: &gone, UpdatedAt: now},
		} {
			if err := tx.CreateProfileEntry(ctx, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// padded builds a list of n IDs with the given IDs at the given positions and unknown IDs elsewhere.
	padded := func(n int, at map[int]string) []string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = domain.NewID()
		}
		for i, id := range at {
			ids[i] = id
		}
		return ids
	}
	idsOf := func(entries []domain.ProfileEntry) []string {
		out := make([]string, len(entries))
		for i, e := range entries {
			out[i] = e.ID
		}
		slices.Sort(out)
		return out
	}
	sorted := func(ids ...string) []string { slices.Sort(ids); return ids }

	tests := []struct {
		name string
		user string
		ids  []string
		want []string
	}{
		{"one deleted ID alone", alice, []string{deleted}, sorted(deleted)},
		{"one live ID alone", alice, []string{live}, sorted(live)},
		{"501 IDs, live first and deleted alone in the last batch", alice, padded(501, map[int]string{0: live, 500: deleted}), sorted(live, deleted)},
		{"501 IDs, only the last batch matches", alice, padded(501, map[int]string{500: deleted}), sorted(deleted)},
		{"500 IDs fill one batch exactly", alice, padded(500, map[int]string{0: live, 499: deleted}), sorted(live, deleted)},
		{"1001 IDs, a match in each of three batches", alice, padded(1001, map[int]string{0: live, 700: deleted, 1000: third}), sorted(live, deleted, third)},
		{"another member's ID alone", alice, []string{bobsDeleted}, []string{}},
		{"another member's IDs in the first and last batch", alice, padded(501, map[int]string{0: bobsLive, 500: bobsDeleted}), []string{}},
		{"bob reads only his own across batches", bob, padded(501, map[int]string{0: live, 250: bobsLive, 500: bobsDeleted}), sorted(bobsLive, bobsDeleted)},
	}
	for _, tc := range tests {
		got, err := store.ProfileEntriesByIDs(ctx, tc.user, tc.ids)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !slices.Equal(idsOf(got), tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, idsOf(got), tc.want)
		}
		for _, e := range got {
			if e.UserID != tc.user {
				t.Errorf("%s: returned %s's entry", tc.name, e.UserID)
			}
			if (e.ID == deleted || e.ID == bobsDeleted) != (e.DeletedAt != nil) {
				t.Errorf("%s: entry %s deleted_at = %v", tc.name, e.ID, e.DeletedAt)
			}
		}
	}
}

func TestUpdateProfileSectionWritesOnlyTitleHiddenAndVersionOfALiveRow(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "test.db"))
	owner, other := domain.NewID(), domain.NewID()
	for i, id := range []string{owner, other} {
		if _, err := store.writer.ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, ?, 'h', 'user', 1)`, id, fmt.Sprintf("u%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	deletedAt := time.UnixMilli(1000).UTC()
	live := domain.ProfileSection{ID: domain.NewID(), UserID: owner, Slug: "talks", Title: "Talks", EntryType: domain.EntryTypeGeneric, SortOrder: 3, IsCustom: true, Version: 1}
	gone := domain.ProfileSection{ID: domain.NewID(), UserID: owner, Slug: "gone", Title: "Gone", EntryType: domain.EntryTypeGeneric, IsCustom: true, Version: 1, DeletedAt: &deletedAt}
	err := store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateProfileSection(ctx, live); err != nil {
			return err
		}
		if err := tx.CreateProfileSection(ctx, gone); err != nil {
			return err
		}
		// Fields other than title, is_hidden and version are ignored.
		changed := live
		changed.Title, changed.IsHidden, changed.Version = "Conference Talks", true, 2
		changed.Slug, changed.SortOrder, changed.IsCustom, changed.DeletedAt = "other", 9, false, &deletedAt
		if err := tx.UpdateProfileSection(ctx, changed); err != nil {
			return err
		}
		foreign := live
		foreign.UserID, foreign.Title, foreign.Version = other, "Hijack", 9
		for name, section := range map[string]domain.ProfileSection{"deleted": gone, "another member's": foreign} {
			if err := tx.UpdateProfileSection(ctx, section); !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("%s section update = %v, want ErrNotFound", name, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ProfileSectionByID(ctx, owner, live.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := live
	want.Title, want.IsHidden, want.Version, want.Entries = "Conference Talks", true, 2, []domain.ProfileEntry{}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("section = %+v, want %+v", got, want)
	}

	del := func(userID string) error {
		return store.InTx(ctx, func(tx domain.Tx) error { return tx.SoftDeleteProfileSection(ctx, userID, live.ID, 3, deletedAt) })
	}
	if err := del(other); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign delete = %v, want ErrNotFound", err)
	}
	if err := del(owner); err != nil {
		t.Fatal(err)
	}
	if err := del(owner); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second delete = %v, want ErrNotFound", err)
	}
	all, err := store.ListAllProfileSectionsForUser(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	want.Version, want.DeletedAt = 3, &deletedAt
	if !slices.ContainsFunc(all, func(s domain.ProfileSection) bool { return reflect.DeepEqual(s, want) }) {
		t.Errorf("sections = %+v, want the deleted row kept as %+v", all, want)
	}
}

func TestProfilePositionWritesTouchOnlyALiveRowOfTheMember(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "test.db"))
	owner, other := domain.NewID(), domain.NewID()
	for i, id := range []string{owner, other} {
		if _, err := store.writer.ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, ?, 'h', 'user', 1)`, id, fmt.Sprintf("u%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	deletedAt, updatedAt := time.UnixMilli(1000).UTC(), time.UnixMilli(2000).UTC()
	section := domain.ProfileSection{ID: domain.NewID(), UserID: owner, Slug: "talks", Title: "Talks", EntryType: domain.EntryTypeGeneric, SortOrder: 3, IsCustom: true, Version: 1}
	goneSection := domain.ProfileSection{ID: domain.NewID(), UserID: owner, Slug: "gone", Title: "Gone", EntryType: domain.EntryTypeGeneric, IsCustom: true, Version: 1, DeletedAt: &deletedAt}
	entry := domain.ProfileEntry{ID: domain.NewID(), UserID: owner, SectionID: section.ID, EntryType: domain.EntryTypeGeneric, Data: map[string]any{"name": "A"}, DisplayStyle: "full", SortOrder: 3, Version: 1, UpdatedAt: deletedAt}
	goneEntry := entry
	goneEntry.ID, goneEntry.DeletedAt = domain.NewID(), &deletedAt

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, s := range []domain.ProfileSection{section, goneSection} {
			if err := tx.CreateProfileSection(ctx, s); err != nil {
				return err
			}
		}
		for _, e := range []domain.ProfileEntry{entry, goneEntry} {
			if err := tx.CreateProfileEntry(ctx, e); err != nil {
				return err
			}
		}
		if err := tx.SetProfileSectionPosition(ctx, owner, section.ID, 0, 2); err != nil {
			return err
		}
		if err := tx.SetProfileEntryPosition(ctx, owner, entry.ID, 0, 2, updatedAt); err != nil {
			return err
		}
		for name, c := range map[string]struct{ userID, sectionID, entryID string }{
			"deleted":          {owner, goneSection.ID, goneEntry.ID},
			"another member's": {other, section.ID, entry.ID},
		} {
			if err := tx.SetProfileSectionPosition(ctx, c.userID, c.sectionID, 7, 7); !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("%s section = %v, want ErrNotFound", name, err)
			}
			if err := tx.SetProfileEntryPosition(ctx, c.userID, c.entryID, 7, 7, updatedAt); !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("%s entry = %v, want ErrNotFound", name, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	gotSection, err := store.ProfileSectionByID(ctx, owner, section.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantSection := section
	wantSection.SortOrder, wantSection.Version, wantSection.Entries = 0, 2, []domain.ProfileEntry{}
	if !reflect.DeepEqual(gotSection, wantSection) {
		t.Errorf("section = %+v, want %+v", gotSection, wantSection)
	}
	gotEntry, err := store.ProfileEntryByID(ctx, owner, entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantEntry := entry
	wantEntry.SortOrder, wantEntry.Version, wantEntry.UpdatedAt = 0, 2, updatedAt
	if !reflect.DeepEqual(gotEntry, wantEntry) {
		t.Errorf("entry = %+v, want %+v", gotEntry, wantEntry)
	}
}

func TestProfilePositionWritesReportAStoreFailure(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "test.db"))
	cancelled, cancel := context.WithCancel(ctx)
	err := store.InTx(ctx, func(tx domain.Tx) error {
		cancel()
		if err := tx.SetProfileSectionPosition(cancelled, "u", "s", 0, 1); !errors.Is(err, context.Canceled) {
			t.Errorf("section = %v, want context.Canceled", err)
		}
		if err := tx.SetProfileEntryPosition(cancelled, "u", "e", 0, 1, time.UnixMilli(1)); !errors.Is(err, context.Canceled) {
			t.Errorf("entry = %v, want context.Canceled", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
