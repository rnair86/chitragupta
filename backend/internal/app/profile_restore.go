package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// RestoreModeRestoreOnly puts the live profile back to a target revision without merging anything.
const RestoreModeRestoreOnly = "restore_only"

// RestoreInput is a restore request. HasMerge reports a non-null merge object in the request.
type RestoreInput struct {
	CurrentRevisionID string
	Mode              string
	HasMerge          bool
}

// RestoreResult is the member's latest revision after a restore. Restored is false when the
// restore changed nothing the snapshot records, so no revision was appended.
type RestoreResult struct {
	Restored bool
	Revision RevisionSummary
}

// RestoreProfile makes the member's live profile match a target revision (rest-routes 8.4,
// restore_only) and appends one revision when the result differs from the latest. Everything
// happens in one transaction; revisions are never edited.
func (a *App) RestoreProfile(ctx context.Context, userID, revisionID string, in RestoreInput) (RestoreResult, error) {
	// Shape checks need no stored state, so they run before the transaction opens; the ticket's
	// ordered steps then run inside it, except that these can never depend on a lock.
	if err := validateRestoreInput(in); err != nil {
		return RestoreResult{}, err
	}
	var result RestoreResult
	err := a.store.InTx(ctx, func(tx domain.Tx) error {
		stored, err := tx.GetProfileRevision(ctx, userID, revisionID)
		if err != nil {
			return fmt.Errorf("reading restore target: %w", err)
		}
		target, err := domain.DecodeProfileSnapshot([]byte(stored.SnapshotJSON), stored.SnapshotSchemaVersion)
		if err != nil {
			return fmt.Errorf("decoding restore target %s: %w", stored.ID, err)
		}
		latest, err := tx.LatestProfileRevision(ctx, userID)
		if err != nil {
			return fmt.Errorf("reading the latest profile revision: %w", err)
		}
		if latest.ID != in.CurrentRevisionID {
			return fmt.Errorf("restoring with revision %s, latest is %s: %w %w", in.CurrentRevisionID, latest.ID, domain.ErrConflict, &domain.Error{
				Code:    "conflict",
				Message: "Your profile changed since this preview",
				Details: []domain.Detail{{Field: "current_revision_id", Message: "not the latest revision"}},
			})
		}
		if err := a.applyRestoreOnly(ctx, tx, userID, target); err != nil {
			return err
		}
		if err := a.appendRevisionIfChanged(ctx, tx, userID, nil, fmt.Sprintf("Restored from v%d", stored.Version)); err != nil {
			return err
		}
		after, err := tx.LatestProfileRevision(ctx, userID)
		if err != nil {
			return fmt.Errorf("reading the latest profile revision: %w", err)
		}
		// The summary list never reads snapshot_json, so this does not load another snapshot.
		newest, err := tx.ListProfileRevisions(ctx, userID, nil, 1)
		if err != nil || len(newest) != 1 || newest[0].ID != after.ID {
			return fmt.Errorf("reading the latest revision summary: %w", errors.Join(err, errNewestRevisionMismatch))
		}
		result = RestoreResult{
			Restored: after.ID != latest.ID,
			Revision: RevisionSummary{ProfileRevisionSummary: newest[0], Checkpoints: []RevisionCheckpoint{}},
		}
		return nil
	})
	if err != nil {
		return RestoreResult{}, err
	}
	return result, nil
}

var errNewestRevisionMismatch = errors.New("newest revision summary does not match the latest revision")

// isUUIDv7 reports whether s is a hyphenated UUID of version 7 with the RFC 4122 variant.
func isUUIDv7(s string) bool {
	return domain.IsUUID(s) && s[14] == '7' && strings.ContainsRune("89abAB", rune(s[19]))
}

func invalidRestore(field, message string) error {
	return fmt.Errorf("validating restore %s: %w %w", field, domain.ErrInvalidInput, &domain.Error{
		Code:    "invalid_input",
		Message: "Some fields are not valid",
		Details: []domain.Detail{{Field: field, Message: message}},
	})
}

func validateRestoreInput(in RestoreInput) error {
	switch {
	case in.CurrentRevisionID == "":
		return invalidRestore("current_revision_id", "is required")
	case !isUUIDv7(in.CurrentRevisionID):
		return invalidRestore("current_revision_id", "must be a UUIDv7")
	case in.Mode == "restore_and_merge":
		return invalidRestore("mode", "restore_and_merge is not available yet")
	case in.Mode != RestoreModeRestoreOnly:
		return invalidRestore("mode", "must be restore_only")
	case in.HasMerge:
		return invalidRestore("merge", "must be omitted or null for restore_only")
	}
	return nil
}

// applyRestoreOnly writes every row whose stored value differs from the target snapshot, bumping
// its version by one. Equality is canonical (profile-snapshot.v1 section 2), never DeepEqual.
func (a *App) applyRestoreOnly(ctx context.Context, tx domain.Tx, userID string, target domain.SnapshotContent) error {
	now := a.now()

	if err := restoreBasics(ctx, tx, userID, target.Basics); err != nil {
		return err
	}

	targetSections := make(map[string]domain.SnapshotSection, len(target.Sections))
	targetEntries := map[string]domain.SnapshotEntry{}
	entrySection := map[string]string{}
	targetEntryIDs := []string{}
	for _, s := range target.Sections {
		targetSections[s.ID] = s
		for _, e := range s.Entries {
			targetEntries[e.ID] = e
			entrySection[e.ID] = s.ID
			targetEntryIDs = append(targetEntryIDs, e.ID)
		}
	}

	sections, err := tx.ListAllProfileSectionsForUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("listing profile sections for restore: %w", err)
	}
	// Read the live entries, then only the target's entries that are not live: a member's older
	// soft-deleted entries stay on disk, so a no-op restore costs no more than the live profile.
	entries, err := tx.ListProfileEntries(ctx, userID)
	if err != nil {
		return fmt.Errorf("listing profile entries for restore: %w", err)
	}
	live := make(map[string]bool, len(entries))
	for _, e := range entries {
		live[e.ID] = true
	}
	var missing []string
	for _, id := range targetEntryIDs {
		if !live[id] {
			missing = append(missing, id)
		}
	}
	deleted, err := tx.ProfileEntriesByIDs(ctx, userID, missing)
	if err != nil {
		return fmt.Errorf("reading the target's inactive entries: %w", err)
	}
	entries = append(entries, deleted...)

	seenSections := make(map[string]bool, len(sections))
	for _, cur := range sections {
		want, inTarget := targetSections[cur.ID]
		next := cur
		switch {
		case inTarget:
			seenSections[cur.ID] = true
			next.Title, next.SortOrder, next.IsHidden, next.DeletedAt = want.Title, want.SortOrder, want.IsHidden, nil
		case cur.DeletedAt == nil:
			next.IsHidden = true
		default:
			continue
		}
		if next.Title == cur.Title && next.SortOrder == cur.SortOrder && next.IsHidden == cur.IsHidden && (next.DeletedAt == nil) == (cur.DeletedAt == nil) {
			continue
		}
		next.Version = cur.Version + 1
		if err := tx.UpdateProfileSectionForRestore(ctx, next); err != nil {
			return fmt.Errorf("restoring profile section: %w", err)
		}
	}
	for id := range targetSections {
		if !seenSections[id] {
			return fmt.Errorf("restore target section %s no longer exists", id)
		}
	}

	seenEntries := make(map[string]bool, len(entries))
	for _, cur := range entries {
		want, inTarget := targetEntries[cur.ID]
		next := cur
		if inTarget {
			seenEntries[cur.ID] = true
			wantSection := entrySection[cur.ID]
			same, err := sameEntryContent(cur, want)
			if err != nil {
				return err
			}
			if cur.DeletedAt == nil && cur.SectionID == wantSection && cur.SortOrder == want.SortOrder && same {
				continue
			}
			next.SectionID, next.Data, next.DisplayStyle, next.IsFeatured, next.SortOrder, next.DeletedAt =
				wantSection, want.Data, want.DisplayStyle, want.IsFeatured, want.SortOrder, nil
		} else {
			if cur.DeletedAt != nil {
				continue
			}
			deleted := now
			next.DeletedAt = &deleted
		}
		next.Version = cur.Version + 1
		next.UpdatedAt = now
		if err := tx.UpdateProfileEntryForRestore(ctx, next); err != nil {
			return fmt.Errorf("restoring profile entry: %w", err)
		}
	}
	for id := range targetEntries {
		if !seenEntries[id] {
			return fmt.Errorf("restore target entry %s no longer exists", id)
		}
	}
	return nil
}

func sameEntryContent(cur domain.ProfileEntry, want domain.SnapshotEntry) (bool, error) {
	a, err := domain.CanonicalEntryContentJSON(cur.Data, cur.DisplayStyle, cur.IsFeatured)
	if err != nil {
		return false, err
	}
	b, err := domain.CanonicalEntryContentJSON(want.Data, want.DisplayStyle, want.IsFeatured)
	if err != nil {
		return false, err
	}
	return a == b, nil
}

// restoreBasics overwrites or clears the basics row to match the target. The row is never deleted,
// and a member with no row whose target is empty keeps having none.
func restoreBasics(ctx context.Context, tx domain.Tx, userID string, target domain.SnapshotBasics) error {
	current, err := tx.ProfileBasicsByUser(ctx, userID)
	if errors.Is(err, domain.ErrNotFound) {
		current = domain.EmptyProfileBasics(userID)
	} else if err != nil {
		return fmt.Errorf("reading profile basics: %w", err)
	}
	want := domain.ProfileBasics{
		UserID: userID, Name: target.Name, Title: target.Title, Email: target.Email, Phone: target.Phone,
		Location: target.Location, Links: target.Links, SummaryVariants: target.SummaryVariants, Custom: target.Custom,
	}
	currentJSON, err := domain.CanonicalBasicsJSON(current)
	if err != nil {
		return err
	}
	wantJSON, err := domain.CanonicalBasicsJSON(want)
	if err != nil {
		return err
	}
	if currentJSON == wantJSON {
		return nil
	}
	want.Version = current.Version + 1
	if err := tx.UpsertProfileBasicsForRestore(ctx, want); err != nil {
		return fmt.Errorf("restoring profile basics: %w", err)
	}
	return nil
}
