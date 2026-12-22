package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// CreateProfileEntry adds an entry to one of the member's live sections (rest-routes 4.4).
// The entry write and the revision append share one transaction.
func (a *App) CreateProfileEntry(ctx context.Context, userID, sectionID string, rawData json.RawMessage) (domain.ProfileEntry, error) {
	raw, err := decodeEntryData(rawData)
	if err != nil {
		return domain.ProfileEntry{}, err
	}
	var created domain.ProfileEntry
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		starting, err := a.startingSnapshot(ctx, tx, userID)
		if err != nil {
			return err
		}
		section, err := tx.ProfileSectionByID(ctx, userID, sectionID)
		if err != nil {
			return fmt.Errorf("reading section for a new entry: %w", err)
		}
		data, err := domain.ValidateEntryData(section.EntryType, raw)
		if err != nil {
			return err
		}
		if err := finishEntryData(section.EntryType, data, nil); err != nil {
			return err
		}
		if created, err = a.insertEntry(ctx, tx, section, data, "full", false); err != nil {
			return err
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, userID, browserWriter, starting, "")
		return err
	})
	if err != nil {
		return domain.ProfileEntry{}, err
	}
	return created, nil
}

// insertEntry stores validated data as a new entry at the end of section.
func (a *App) insertEntry(ctx context.Context, tx domain.Tx, section domain.ProfileSection, data map[string]any, displayStyle string, isFeatured bool) (domain.ProfileEntry, error) {
	sortOrder, err := tx.NextEntrySortOrder(ctx, section.UserID, section.ID)
	if err != nil {
		return domain.ProfileEntry{}, err
	}
	entry := domain.ProfileEntry{
		ID:           domain.NewID(),
		UserID:       section.UserID,
		SectionID:    section.ID,
		EntryType:    section.EntryType,
		Data:         data,
		DisplayStyle: displayStyle,
		IsFeatured:   isFeatured,
		SortOrder:    sortOrder,
		Version:      1,
		UpdatedAt:    a.now(),
	}
	if err := tx.CreateProfileEntry(ctx, entry); err != nil {
		return domain.ProfileEntry{}, fmt.Errorf("writing profile entry: %w", err)
	}
	return entry, nil
}

// UpdateProfileEntry replaces a live entry's data at expectedVersion (rest-routes 4.5).
func (a *App) UpdateProfileEntry(ctx context.Context, userID, entryID string, expectedVersion int, rawData json.RawMessage) (domain.ProfileEntry, error) {
	raw, err := decodeEntryData(rawData)
	if err != nil {
		return domain.ProfileEntry{}, err
	}
	var saved domain.ProfileEntry
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		starting, err := a.startingSnapshot(ctx, tx, userID)
		if err != nil {
			return err
		}
		current, err := tx.ProfileEntryByID(ctx, userID, entryID)
		if err != nil {
			return fmt.Errorf("reading profile entry to update: %w", err)
		}
		data, err := domain.ValidateEntryData(current.EntryType, raw)
		if err != nil {
			return err
		}
		if err := checkEntryVersion(expectedVersion, current.Version); err != nil {
			return err
		}
		if err := finishEntryData(current.EntryType, data, highlightIDs(current.Data)); err != nil {
			return err
		}
		saved = current
		// Equal data keeps the row and version; the revision check still runs (rest-routes 4.5).
		if !reflect.DeepEqual(current.Data, data) {
			saved.Data = data
			saved.Version = current.Version + 1
			saved.UpdatedAt = a.now()
			if err := tx.UpdateProfileEntry(ctx, saved); err != nil {
				return fmt.Errorf("writing profile entry: %w", err)
			}
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, userID, browserWriter, starting, "")
		return err
	})
	if err != nil {
		return domain.ProfileEntry{}, err
	}
	return saved, nil
}

// DeleteProfileEntry soft-deletes a live entry at expectedVersion (rest-routes 4.6).
func (a *App) DeleteProfileEntry(ctx context.Context, userID, entryID string, expectedVersion int) error {
	return a.store.InTx(ctx, func(tx domain.Tx) error {
		starting, err := a.startingSnapshot(ctx, tx, userID)
		if err != nil {
			return err
		}
		current, err := tx.ProfileEntryByID(ctx, userID, entryID)
		if err != nil {
			return fmt.Errorf("reading profile entry to delete: %w", err)
		}
		if err := checkEntryVersion(expectedVersion, current.Version); err != nil {
			return err
		}
		if err := tx.SoftDeleteProfileEntry(ctx, userID, entryID, current.Version+1, a.now()); err != nil {
			return fmt.Errorf("deleting profile entry: %w", err)
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, userID, browserWriter, starting, "")
		return err
	})
}

func checkEntryVersion(expected, stored int) error {
	if expected == stored {
		return nil
	}
	return fmt.Errorf("changing profile entry at version %d, stored %d: %w %w", expected, stored, domain.ErrConflict, &domain.Error{
		Code:    "conflict",
		Message: "This entry changed since you loaded it",
		Details: []domain.Detail{{Field: "expected_version", Message: "entry changed since you loaded it"}},
	})
}

// decodeEntryData decodes the request's data object keeping number tokens as written.
func decodeEntryData(raw json.RawMessage) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, domain.InvalidField("data", nil, "must be a JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, domain.InvalidField("data", nil, "must be a single JSON object")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, domain.InvalidField("data", nil, "must be a JSON object")
	}
	return m, nil
}

// finishEntryData takes validated data, gives new highlights fresh IDs, accepts a supplied
// highlight ID only when it is in existing (the entry's current highlights), and checks the result
// against the type's Go view.
func finishEntryData(entryType domain.EntryType, data map[string]any, existing map[string]bool) error {
	if hl, ok := data["highlights"].([]any); ok {
		for i, item := range hl {
			h := item.(map[string]any)
			id := h["id"].(string)
			switch {
			case id == "":
				h["id"] = domain.NewID()
			case !existing[id]:
				return domain.InvalidField("data.highlights.id", &i, "is not a highlight of this entry")
			}
		}
	}
	if _, err := domain.DecodeTypedView(entryType, data); err != nil {
		return fmt.Errorf("checking %s entry against its type: %w", entryType, err)
	}
	return nil
}

func highlightIDs(data map[string]any) map[string]bool {
	ids := map[string]bool{}
	hl, _ := data["highlights"].([]any)
	for _, item := range hl {
		if h, ok := item.(map[string]any); ok {
			if id, ok := h["id"].(string); ok {
				ids[id] = true
			}
		}
	}
	return ids
}
