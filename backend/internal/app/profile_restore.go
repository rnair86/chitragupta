package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	// RestoreModeRestoreOnly puts the live profile back to a target revision without merging anything.
	RestoreModeRestoreOnly = "restore_only"
	// RestoreModeRestoreAndMerge restores a target revision while merging paired entries, conflict choices, and kept newer entries.
	RestoreModeRestoreAndMerge = "restore_and_merge"

	// ConflictKeepRestored selects the target revision's entry content.
	ConflictKeepRestored = "restored"
	// ConflictKeepCurrent selects the live current entry's content.
	ConflictKeepCurrent = "current"
)

// MergeSectionPair pairs a target revision section with a newer live section of the same entry_type.
type MergeSectionPair struct {
	RestoredSectionID string
	CurrentSectionID  string
}

// MergeEntryPair pairs a non-live target revision entry with a newer live entry, keeping CurrentEntryID active.
type MergeEntryPair struct {
	RestoredEntryID string
	CurrentEntryID  string
}

// MergeConflictResolution picks which side's content wins for a conflicting or manually paired entry.
type MergeConflictResolution struct {
	EntryID string
	Keep    string
}

// RestoreMergeInput specifies section/entry pairings, conflict choices, and kept newer entries for restore_and_merge.
type RestoreMergeInput struct {
	SectionPairs        []MergeSectionPair
	EntryPairs          []MergeEntryPair
	ConflictResolutions []MergeConflictResolution
	KeepCurrentEntryIDs []string
}

// RestoreInput is a restore request. Merge must be nil for restore_only and non-nil for restore_and_merge.
type RestoreInput struct {
	CurrentRevisionID string
	Mode              string
	Merge             *RestoreMergeInput
}

// RestoreResult is the member's latest revision after a restore. Restored is false when the
// restore changed nothing the snapshot records, so no revision was appended.
type RestoreResult struct {
	Restored bool
	Revision RevisionSummary
}

// RestoreProfile makes the member's live profile match a target revision (rest-routes 8.4)
// in either restore_only or restore_and_merge mode, and appends one revision when the result
// differs from the latest. Everything happens in one transaction; revisions are never edited.
func (a *App) RestoreProfile(ctx context.Context, userID, revisionID string, in RestoreInput) (RestoreResult, error) {
	// Shape checks need no stored state, so they run before the transaction opens; the
	// preview-staleness and merge-validation checks then run inside the transaction.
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
		if err := a.applyRestore(ctx, tx, userID, target, in); err != nil {
			return err
		}
		if _, err := a.appendRevisionIfChanged(ctx, tx, userID, browserWriter, nil, fmt.Sprintf("Restored from v%d", stored.Version)); err != nil {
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
		// A no-op restore returns the existing latest revision, which may already carry checkpoints.
		summaries, err := withCheckpoints(ctx, tx, userID, newest)
		if err != nil {
			return err
		}
		result = RestoreResult{Restored: after.ID != latest.ID, Revision: summaries[0]}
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
	case in.Mode == "":
		return invalidRestore("mode", "is required")
	case in.Mode != RestoreModeRestoreOnly && in.Mode != RestoreModeRestoreAndMerge:
		return invalidRestore("mode", "must be restore_only or restore_and_merge")
	case in.Mode == RestoreModeRestoreOnly && in.Merge != nil:
		return invalidRestore("merge", "must be omitted or null for restore_only")
	case in.Mode == RestoreModeRestoreAndMerge && in.Merge == nil:
		return invalidRestore("merge", "is required for restore_and_merge")
	}
	return nil
}

type targetSnapshotIndex struct {
	content      domain.SnapshotContent
	sections     map[string]domain.SnapshotSection
	entries      map[string]domain.SnapshotEntry
	entrySection map[string]string
	entryIDs     []string
}

func indexTargetSnapshot(target domain.SnapshotContent) targetSnapshotIndex {
	idx := targetSnapshotIndex{
		content:      target,
		sections:     make(map[string]domain.SnapshotSection, len(target.Sections)),
		entries:      map[string]domain.SnapshotEntry{},
		entrySection: map[string]string{},
	}
	for _, s := range target.Sections {
		idx.sections[s.ID] = s
		for _, e := range s.Entries {
			idx.entries[e.ID] = e
			idx.entrySection[e.ID] = s.ID
			idx.entryIDs = append(idx.entryIDs, e.ID)
		}
	}
	return idx
}

type mergePlan struct {
	pairedCurrentToRestoredSec map[string]string
	pairedRestoredToCurrentEnt map[string]string
	pairedCurrentToRestoredEnt map[string]string
	keepEntriesBySection       map[string][]domain.ProfileEntry
	keepEntryDestSection       map[string]string
	conflictKeep               map[string]string
	assignedSortOrder          map[string]int
}

func newEmptyMergePlan() mergePlan {
	return mergePlan{
		pairedCurrentToRestoredSec: map[string]string{},
		pairedRestoredToCurrentEnt: map[string]string{},
		pairedCurrentToRestoredEnt: map[string]string{},
		keepEntriesBySection:       map[string][]domain.ProfileEntry{},
		keepEntryDestSection:       map[string]string{},
		conflictKeep:               map[string]string{},
		assignedSortOrder:          map[string]int{},
	}
}

func buildMergePlan(
	target targetSnapshotIndex,
	liveSections map[string]domain.ProfileSection,
	liveEntries map[string]domain.ProfileEntry,
	merge RestoreMergeInput,
) (mergePlan, error) {
	plan := newEmptyMergePlan()

	seenRestoredSec := make(map[string]bool, len(merge.SectionPairs))
	for i, p := range merge.SectionPairs {
		if p.RestoredSectionID == "" {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.restored_section_id", &i, "is required")
		}
		targetSec, ok := target.sections[p.RestoredSectionID]
		if !ok {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.restored_section_id", &i, "is not in the target revision")
		}
		if seenRestoredSec[p.RestoredSectionID] {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.restored_section_id", &i, "repeats an earlier section pair")
		}
		seenRestoredSec[p.RestoredSectionID] = true

		if p.CurrentSectionID == "" {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.current_section_id", &i, "is required")
		}
		curSec, ok := liveSections[p.CurrentSectionID]
		if !ok {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.current_section_id", &i, "is not a live section")
		}
		if _, inTarget := target.sections[p.CurrentSectionID]; inTarget {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.current_section_id", &i, "is already in the target revision")
		}
		if _, dup := plan.pairedCurrentToRestoredSec[p.CurrentSectionID]; dup {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.current_section_id", &i, "repeats an earlier section pair")
		}
		if curSec.EntryType != targetSec.EntryType {
			return mergePlan{}, domain.InvalidField("merge.section_pairs.current_section_id", &i, "must have the same entry_type as the restored section")
		}
		plan.pairedCurrentToRestoredSec[p.CurrentSectionID] = p.RestoredSectionID
	}

	for i, p := range merge.EntryPairs {
		if p.RestoredEntryID == "" {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.restored_entry_id", &i, "is required")
		}
		if _, ok := target.entries[p.RestoredEntryID]; !ok {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.restored_entry_id", &i, "is not in the target revision")
		}
		if _, isLive := liveEntries[p.RestoredEntryID]; isLive {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.restored_entry_id", &i, "is still live in the current profile")
		}
		if _, dup := plan.pairedRestoredToCurrentEnt[p.RestoredEntryID]; dup {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.restored_entry_id", &i, "repeats an earlier entry pair")
		}

		if p.CurrentEntryID == "" {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.current_entry_id", &i, "is required")
		}
		curEntry, isLive := liveEntries[p.CurrentEntryID]
		if !isLive {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.current_entry_id", &i, "is not a live entry")
		}
		if _, inTarget := target.entries[p.CurrentEntryID]; inTarget {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.current_entry_id", &i, "is already in the target revision")
		}
		if _, dup := plan.pairedCurrentToRestoredEnt[p.CurrentEntryID]; dup {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.current_entry_id", &i, "repeats an earlier entry pair")
		}

		restoredSecID := target.entrySection[p.RestoredEntryID]
		restoredSec := target.sections[restoredSecID]
		curSec, ok := liveSections[curEntry.SectionID]
		if !ok || curSec.EntryType != restoredSec.EntryType {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.current_entry_id", &i, "must have the same entry_type as the restored entry")
		}
		if curSec.ID != restoredSecID && plan.pairedCurrentToRestoredSec[curSec.ID] != restoredSecID {
			return mergePlan{}, domain.InvalidField("merge.entry_pairs.current_entry_id", &i, "must belong to the restored section or a paired section")
		}

		plan.pairedRestoredToCurrentEnt[p.RestoredEntryID] = p.CurrentEntryID
		plan.pairedCurrentToRestoredEnt[p.CurrentEntryID] = p.RestoredEntryID
	}

	for i, id := range merge.KeepCurrentEntryIDs {
		if id == "" {
			return mergePlan{}, domain.InvalidField("merge.keep_current_entry_ids", &i, "is required")
		}
		if _, dup := plan.keepEntryDestSection[id]; dup {
			return mergePlan{}, domain.InvalidField("merge.keep_current_entry_ids", &i, "repeats an earlier entry")
		}
		curEntry, isLive := liveEntries[id]
		if !isLive {
			return mergePlan{}, domain.InvalidField("merge.keep_current_entry_ids", &i, "is not a live entry")
		}
		if _, inTarget := target.entries[id]; inTarget {
			return mergePlan{}, domain.InvalidField("merge.keep_current_entry_ids", &i, "is already in the target revision")
		}
		if _, paired := plan.pairedCurrentToRestoredEnt[id]; paired {
			return mergePlan{}, domain.InvalidField("merge.keep_current_entry_ids", &i, "is already paired in entry_pairs")
		}
		destSecID := curEntry.SectionID
		if _, inTarget := target.sections[destSecID]; !inTarget {
			pairedSecID, isPaired := plan.pairedCurrentToRestoredSec[curEntry.SectionID]
			if !isPaired {
				return mergePlan{}, domain.InvalidField("merge.keep_current_entry_ids", &i, "belongs to a section that is not restored or paired")
			}
			destSecID = pairedSecID
		}
		plan.keepEntryDestSection[id] = destSecID
		plan.keepEntriesBySection[destSecID] = append(plan.keepEntriesBySection[destSecID], curEntry)
	}

	for secID, kept := range plan.keepEntriesBySection {
		slices.SortFunc(kept, func(a, b domain.ProfileEntry) int {
			return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
		})
		plan.keepEntriesBySection[secID] = kept
	}

	requiredConflicts := map[string]bool{}
	for id, want := range target.entries {
		cur, isLive := liveEntries[id]
		if !isLive {
			continue
		}
		same, err := sameEntryContent(cur, want.Data, want.DisplayStyle, want.IsFeatured)
		if err != nil {
			return mergePlan{}, err
		}
		if !same {
			requiredConflicts[id] = true
		}
	}
	for _, p := range merge.EntryPairs {
		requiredConflicts[p.CurrentEntryID] = true
	}

	for i, res := range merge.ConflictResolutions {
		if res.EntryID == "" {
			return mergePlan{}, domain.InvalidField("merge.conflict_resolutions", &i, "entry_id is required")
		}
		if res.Keep != ConflictKeepRestored && res.Keep != ConflictKeepCurrent {
			return mergePlan{}, domain.InvalidField("merge.conflict_resolutions.keep", &i, "must be restored or current")
		}
		if !requiredConflicts[res.EntryID] {
			return mergePlan{}, domain.InvalidField("merge.conflict_resolutions", &i, "is not a conflicting entry")
		}
		if _, dup := plan.conflictKeep[res.EntryID]; dup {
			return mergePlan{}, domain.InvalidField("merge.conflict_resolutions", &i, "repeats an earlier conflict resolution")
		}
		plan.conflictKeep[res.EntryID] = res.Keep
	}
	if len(plan.conflictKeep) != len(requiredConflicts) {
		return mergePlan{}, invalidRestore("merge.conflict_resolutions", "every conflict needs exactly one choice")
	}

	computeAssignedSortOrders(target, &plan)
	return plan, nil
}

func computeAssignedSortOrders(target targetSnapshotIndex, plan *mergePlan) {
	for _, sec := range target.content.Sections {
		kept := plan.keepEntriesBySection[sec.ID]
		if len(kept) == 0 {
			for _, e := range sec.Entries {
				survivingID := e.ID
				if pairedID, ok := plan.pairedRestoredToCurrentEnt[e.ID]; ok {
					survivingID = pairedID
				}
				plan.assignedSortOrder[survivingID] = e.SortOrder
			}
			continue
		}
		restored := slices.Clone(sec.Entries)
		slices.SortStableFunc(restored, func(a, b domain.SnapshotEntry) int {
			return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
		})
		order := 0
		for _, e := range restored {
			survivingID := e.ID
			if pairedID, ok := plan.pairedRestoredToCurrentEnt[e.ID]; ok {
				survivingID = pairedID
			}
			plan.assignedSortOrder[survivingID] = order
			order++
		}
		for _, k := range kept {
			plan.assignedSortOrder[k.ID] = order
			order++
		}
	}
}

// applyRestore validates any merge plan before writing, then writes every row whose stored value
// differs from the target (and merge choices), bumping its version by one. Equality is canonical
// (profile-snapshot.v1 section 2), never DeepEqual.
func (a *App) applyRestore(ctx context.Context, tx domain.Tx, userID string, target domain.SnapshotContent, in RestoreInput) error {
	targetIdx := indexTargetSnapshot(target)

	sections, err := tx.ListAllProfileSectionsForUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("listing profile sections for restore: %w", err)
	}
	liveSections := make(map[string]domain.ProfileSection, len(sections))
	for _, s := range sections {
		if s.DeletedAt == nil {
			liveSections[s.ID] = s
		}
	}

	// Read the live entries, then only the target's entries that are not live: a member's older
	// soft-deleted entries stay on disk, so a no-op restore costs no more than the live profile.
	entries, err := tx.ListProfileEntries(ctx, userID)
	if err != nil {
		return fmt.Errorf("listing profile entries for restore: %w", err)
	}
	liveEntries := make(map[string]domain.ProfileEntry, len(entries))
	for _, e := range entries {
		liveEntries[e.ID] = e
	}

	plan := newEmptyMergePlan()
	if in.Mode == RestoreModeRestoreAndMerge {
		plan, err = buildMergePlan(targetIdx, liveSections, liveEntries, *in.Merge)
		if err != nil {
			return err
		}
	} else {
		computeAssignedSortOrders(targetIdx, &plan)
	}

	if err := restoreBasics(ctx, tx, userID, target.Basics); err != nil {
		return err
	}

	var missing []string
	for _, id := range targetIdx.entryIDs {
		if _, ok := liveEntries[id]; !ok {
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
		want, inTarget := targetIdx.sections[cur.ID]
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
	for id := range targetIdx.sections {
		if !seenSections[id] {
			return fmt.Errorf("restore target section %s no longer exists", id)
		}
	}

	now := a.now()
	seenEntries := make(map[string]bool, len(entries))
	for _, cur := range entries {
		next, changed, seenID, err := resolveEntryRestore(cur, targetIdx, plan, now)
		if err != nil {
			return err
		}
		if seenID != "" {
			seenEntries[seenID] = true
		}
		if !changed {
			continue
		}
		next.Version = cur.Version + 1
		next.UpdatedAt = now
		if err := tx.UpdateProfileEntryForRestore(ctx, next); err != nil {
			return fmt.Errorf("restoring profile entry: %w", err)
		}
	}
	for id := range targetIdx.entries {
		if !seenEntries[id] {
			return fmt.Errorf("restore target entry %s no longer exists", id)
		}
	}
	return nil
}

func resolveEntryRestore(
	cur domain.ProfileEntry,
	target targetSnapshotIndex,
	plan mergePlan,
	now time.Time,
) (next domain.ProfileEntry, changed bool, seenTargetID string, err error) {
	next = cur
	if _, isPairedRestored := plan.pairedRestoredToCurrentEnt[cur.ID]; isPairedRestored {
		// Paired restored entries stay soft-deleted; current_entry_id takes over the restored slot.
		return next, false, cur.ID, nil
	}
	if restoredEntryID, isPairedCurrent := plan.pairedCurrentToRestoredEnt[cur.ID]; isPairedCurrent {
		want := target.entries[restoredEntryID]
		wantSection := target.entrySection[restoredEntryID]
		wantSortOrder := plan.assignedSortOrder[cur.ID]
		wantData, wantStyle, wantFeatured := chooseEntryContent(cur, want, plan.conflictKeep[cur.ID])
		return applyEntryState(cur, wantSection, wantSortOrder, wantData, wantStyle, wantFeatured, "")
	}
	if want, inTarget := target.entries[cur.ID]; inTarget {
		wantSection := target.entrySection[cur.ID]
		wantSortOrder := plan.assignedSortOrder[cur.ID]
		wantData, wantStyle, wantFeatured := chooseEntryContent(cur, want, plan.conflictKeep[cur.ID])
		return applyEntryState(cur, wantSection, wantSortOrder, wantData, wantStyle, wantFeatured, cur.ID)
	}
	if destSecID, isKept := plan.keepEntryDestSection[cur.ID]; isKept {
		wantSortOrder := plan.assignedSortOrder[cur.ID]
		if cur.DeletedAt == nil && cur.SectionID == destSecID && cur.SortOrder == wantSortOrder {
			return next, false, "", nil
		}
		next.SectionID, next.SortOrder, next.DeletedAt = destSecID, wantSortOrder, nil
		return next, true, "", nil
	}
	if cur.DeletedAt != nil {
		return next, false, "", nil
	}
	deleted := now
	next.DeletedAt = &deleted
	return next, true, "", nil
}

func chooseEntryContent(cur domain.ProfileEntry, want domain.SnapshotEntry, keep string) (map[string]any, string, bool) {
	if keep == ConflictKeepCurrent {
		return cur.Data, cur.DisplayStyle, cur.IsFeatured
	}
	return want.Data, want.DisplayStyle, want.IsFeatured
}

func applyEntryState(
	cur domain.ProfileEntry,
	wantSection string,
	wantSortOrder int,
	wantData map[string]any,
	wantStyle string,
	wantFeatured bool,
	seenTargetID string,
) (domain.ProfileEntry, bool, string, error) {
	same, err := sameEntryContent(cur, wantData, wantStyle, wantFeatured)
	if err != nil {
		return domain.ProfileEntry{}, false, "", err
	}
	if cur.DeletedAt == nil && cur.SectionID == wantSection && cur.SortOrder == wantSortOrder && same {
		return cur, false, seenTargetID, nil
	}
	next := cur
	next.SectionID, next.Data, next.DisplayStyle, next.IsFeatured, next.SortOrder, next.DeletedAt =
		wantSection, wantData, wantStyle, wantFeatured, wantSortOrder, nil
	return next, true, seenTargetID, nil
}

func sameEntryContent(cur domain.ProfileEntry, data map[string]any, displayStyle string, isFeatured bool) (bool, error) {
	a, err := domain.CanonicalEntryContentJSON(cur.Data, cur.DisplayStyle, cur.IsFeatured)
	if err != nil {
		return false, err
	}
	b, err := domain.CanonicalEntryContentJSON(data, displayStyle, isFeatured)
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
