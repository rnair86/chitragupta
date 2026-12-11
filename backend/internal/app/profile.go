package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// GetProfile returns the authenticated member's Master Profile (basics plus live sections and live entries).
// When the member has not saved basics yet, it returns an empty ProfileBasics with Version == 0.
func (a *App) GetProfile(ctx context.Context, userID string) (domain.Profile, error) {
	basics, err := a.store.ProfileBasicsByUser(ctx, userID)
	if errors.Is(err, domain.ErrNotFound) {
		basics = domain.EmptyProfileBasics(userID)
	} else if err != nil {
		return domain.Profile{}, fmt.Errorf("reading profile basics: %w", err)
	}

	sections, err := a.store.ListProfileSections(ctx, userID)
	if err != nil {
		return domain.Profile{}, fmt.Errorf("listing profile sections: %w", err)
	}

	entries, err := a.store.ListProfileEntries(ctx, userID)
	if err != nil {
		return domain.Profile{}, fmt.Errorf("listing profile entries: %w", err)
	}

	sectionIndex := make(map[string]int, len(sections))
	for i := range sections {
		if sections[i].Entries == nil {
			sections[i].Entries = []domain.ProfileEntry{}
		}
		sectionIndex[sections[i].ID] = i
	}
	for _, entry := range entries {
		if idx, ok := sectionIndex[entry.SectionID]; ok {
			sections[idx].Entries = append(sections[idx].Entries, entry)
		}
	}

	return domain.Profile{
		Basics:   basics,
		Sections: sections,
	}, nil
}
