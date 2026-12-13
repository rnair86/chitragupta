package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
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
		next := domain.ProfileEntry{ID: entryA, UserID: userA, Version: 2, UpdatedAt: later,
			Data: map[string]any{"name": "Acme", "position": "Lead", "startDate": "2022-01"}}
		if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateProfileEntry(ctx, next) }); err != nil {
			t.Fatal(err)
		}
		got, err := store.ProfileEntryByID(ctx, userA, entryA)
		if err != nil {
			t.Fatal(err)
		}
		if got.Version != 2 || got.Data["position"] != "Lead" || !got.UpdatedAt.Equal(later) || got.SortOrder != 3 || got.DisplayStyle != "full" {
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
