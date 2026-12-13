package app

import (
	"testing"
	"time"
	"uuid"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestCreateMemberSeedsDefaultSectionsAndEmptyBasicsVersionZero(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	svc := New(store, &fakeHasher{})

	user, err := svc.CreateMember(ctx, "newmember", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}

	profile, err := svc.GetProfile(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Basics.Version != 0 || profile.Basics.Name != "" || len(profile.Basics.Links) != 0 || len(profile.Basics.SummaryVariants) != 0 {
		t.Errorf("unexpected initial basics: %+v", profile.Basics)
	}
	if profile.Basics.Custom == nil {
		t.Errorf("initial basics.Custom should be empty map, not nil")
	}

	want := domain.DefaultSections()
	if len(profile.Sections) != len(want) {
		t.Fatalf("sections len = %d, want %d", len(profile.Sections), len(want))
	}
	for i, w := range want {
		got := profile.Sections[i]
		if got.Slug != w.Slug || got.Title != w.Title || got.EntryType != w.EntryType || got.SortOrder != w.SortOrder {
			t.Errorf("section[%d] = %+v, want %+v", i, got, w)
		}
		if len(got.Entries) != 0 {
			t.Errorf("section[%d] entries = %d, want 0", i, len(got.Entries))
		}
		parsed, err := uuid.Parse(got.ID)
		if err != nil || parsed[6]>>4 != 7 {
			t.Errorf("section[%d] ID %q is not UUIDv7: %v", i, got.ID, err)
		}
	}
}

func TestGetProfileIsolatesMembersAndNestsLiveEntries(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	svc := New(store, &fakeHasher{})
	now := time.Now().UTC()

	alice, err := svc.CreateMember(ctx, "alice", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := svc.CreateMember(ctx, "bob", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}

	aliceProfile0, err := svc.GetProfile(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	bobProfile0, err := svc.GetProfile(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}

	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{
			UserID: alice.ID, Name: "Alice", Title: "Staff Engineer", Version: 1,
		}); err != nil {
			return err
		}
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{
			UserID: bob.ID, Name: "Bob", Title: "Designer", Version: 2,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: domain.NewID(), UserID: alice.ID, SectionID: aliceProfile0.Sections[0].ID,
			EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Alice Corp"},
			DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: domain.NewID(), UserID: bob.ID, SectionID: bobProfile0.Sections[0].ID,
			EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Bob Corp"},
			DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	aliceProfile, err := svc.GetProfile(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if aliceProfile.Basics.Name != "Alice" || aliceProfile.Basics.Version != 1 {
		t.Errorf("alice basics = %+v", aliceProfile.Basics)
	}
	if len(aliceProfile.Sections[0].Entries) != 1 || aliceProfile.Sections[0].Entries[0].Data["name"] != "Alice Corp" {
		t.Errorf("alice work entries = %+v", aliceProfile.Sections[0].Entries)
	}

	bobProfile, err := svc.GetProfile(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bobProfile.Basics.Name != "Bob" || bobProfile.Basics.Version != 2 {
		t.Errorf("bob basics = %+v", bobProfile.Basics)
	}
	if len(bobProfile.Sections[0].Entries) != 1 || bobProfile.Sections[0].Entries[0].Data["name"] != "Bob Corp" {
		t.Errorf("bob work entries = %+v", bobProfile.Sections[0].Entries)
	}
}
