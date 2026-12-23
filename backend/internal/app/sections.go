package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// SectionUpdate is one explicit save of a section (rest-routes 9.2). It replaces both values.
type SectionUpdate struct {
	ExpectedVersion int
	Title           string
	IsHidden        bool
}

// CreateProfileSection adds a custom section after the member's last live one (rest-routes 9.1).
// The write and the revision append share one transaction, which first re-checks the session.
func (a *App) CreateProfileSection(ctx context.Context, session domain.Session, title string) (domain.ProfileSection, error) {
	title, err := domain.SectionTitle("title", nil, title)
	if err != nil {
		return domain.ProfileSection{}, err
	}
	var created domain.ProfileSection
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		user, err := a.checkSessionInTx(ctx, tx, session)
		if err != nil {
			return err
		}
		starting, err := a.startingSnapshot(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		created, err = insertCustomSection(ctx, tx, user.ID, title)
		if err != nil {
			return err
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, user.ID, browserWriter, starting, "")
		return err
	})
	if err != nil {
		return domain.ProfileSection{}, err
	}
	return created, nil
}

// insertCustomSection stores a validated title as a new section at the end of the member's
// profile, applying the creation cap and slug rules of profile-write.v1 section 3.2.
func insertCustomSection(ctx context.Context, tx domain.Tx, userID, title string) (domain.ProfileSection, error) {
	sections, err := tx.ListAllProfileSectionsForUser(ctx, userID)
	if err != nil {
		return domain.ProfileSection{}, fmt.Errorf("listing sections for a new section: %w", err)
	}
	used := make(map[string]bool, len(sections))
	live, sortOrder := 0, 0
	for _, s := range sections {
		used[s.Slug] = true
		if s.DeletedAt == nil {
			live++
			sortOrder = max(sortOrder, s.SortOrder+1)
		}
	}
	if live >= domain.MaxLiveSections {
		return domain.ProfileSection{}, domain.InvalidField("title", nil, "a profile holds at most %d sections", domain.MaxLiveSections)
	}
	section := domain.ProfileSection{
		ID:        domain.NewID(),
		UserID:    userID,
		Slug:      domain.SectionSlug(title, used),
		Title:     title,
		EntryType: domain.EntryTypeGeneric,
		SortOrder: sortOrder,
		IsCustom:  true,
		Version:   1,
		Entries:   []domain.ProfileEntry{},
	}
	if err := tx.CreateProfileSection(ctx, section); err != nil {
		return domain.ProfileSection{}, fmt.Errorf("writing profile section: %w", err)
	}
	return section, nil
}

// UpdateProfileSection renames, hides or shows a live section at in.ExpectedVersion and returns it
// with its live entries (rest-routes 9.2). The session is re-checked first inside the write
// transaction.
func (a *App) UpdateProfileSection(ctx context.Context, session domain.Session, sectionID string, in SectionUpdate) (domain.ProfileSection, error) {
	title, err := domain.SectionTitle("title", nil, in.Title)
	if err != nil {
		return domain.ProfileSection{}, err
	}
	var saved domain.ProfileSection
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		user, err := a.checkSessionInTx(ctx, tx, session)
		if err != nil {
			return err
		}
		starting, err := a.startingSnapshot(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		saved, err = tx.ProfileSectionByID(ctx, user.ID, sectionID)
		if err != nil {
			return fmt.Errorf("reading profile section to update: %w", err)
		}
		if err := checkSectionVersion(in.ExpectedVersion, saved.Version); err != nil {
			return err
		}
		// Equal values keep the row and version; the revision check still runs.
		if saved.Title != title || saved.IsHidden != in.IsHidden {
			saved.Title, saved.IsHidden = title, in.IsHidden
			saved.Version++
			if err := tx.UpdateProfileSection(ctx, saved); err != nil {
				return fmt.Errorf("writing profile section: %w", err)
			}
		}
		entries, err := tx.ListProfileEntries(ctx, user.ID)
		if err != nil {
			return fmt.Errorf("listing the section's entries: %w", err)
		}
		for _, e := range entries {
			if e.SectionID == saved.ID {
				saved.Entries = append(saved.Entries, e)
			}
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, user.ID, browserWriter, starting, "")
		return err
	})
	if err != nil {
		return domain.ProfileSection{}, err
	}
	return saved, nil
}

// DeleteProfileSection soft-deletes an empty custom section at expectedVersion (rest-routes 9.3).
// The session is re-checked first inside the write transaction.
func (a *App) DeleteProfileSection(ctx context.Context, session domain.Session, sectionID string, expectedVersion int) error {
	return a.store.InTx(ctx, func(tx domain.Tx) error {
		user, err := a.checkSessionInTx(ctx, tx, session)
		if err != nil {
			return err
		}
		starting, err := a.startingSnapshot(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		section, err := tx.ProfileSectionByID(ctx, user.ID, sectionID)
		if err != nil {
			return fmt.Errorf("reading profile section to delete: %w", err)
		}
		if !section.IsCustom {
			return domain.InvalidField("section_id", nil, "standard sections cannot be deleted")
		}
		if err := checkSectionVersion(expectedVersion, section.Version); err != nil {
			return err
		}
		entries, err := tx.ListProfileEntries(ctx, user.ID)
		if err != nil {
			return fmt.Errorf("listing the section's entries: %w", err)
		}
		if slices.ContainsFunc(entries, func(e domain.ProfileEntry) bool { return e.SectionID == section.ID }) {
			return fmt.Errorf("deleting profile section %s: %w %w", section.ID, domain.ErrConflict, &domain.Error{
				Code:    "conflict",
				Message: "This section still has entries",
				Details: []domain.Detail{{Field: "section_id", Message: "section still has entries"}},
			})
		}
		if err := tx.SoftDeleteProfileSection(ctx, user.ID, section.ID, section.Version+1, a.now()); err != nil {
			return fmt.Errorf("deleting profile section: %w", err)
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, user.ID, browserWriter, starting, "")
		return err
	})
}

func checkSectionVersion(expected, stored int) error {
	if expected == stored {
		return nil
	}
	return fmt.Errorf("changing profile section at version %d, stored %d: %w %w", expected, stored, domain.ErrConflict, &domain.Error{
		Code:    "conflict",
		Message: "This section changed since you loaded it",
		Details: []domain.Detail{{Field: "expected_version", Message: "section changed since you loaded it"}},
	})
}
