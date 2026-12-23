package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// AddOrUpdateProfileEntry runs profile-write.v1 section 4.1 for one entry and returns the compact
// JSON of the result.
func (a *App) AddOrUpdateProfileEntry(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	if err := a.allowWrite(auth.User.ID); err != nil {
		return nil, err
	}
	response, err := a.writeEntryForToken(ctx, auth, args)
	if err != nil {
		var coded *domain.Error
		if errors.As(err, &coded) {
			coded.BracketIndexes()
		}
		return nil, fmt.Errorf("writing a profile entry: %w", err)
	}
	return response, nil
}

func (a *App) writeEntryForToken(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	req, err := domain.ParseEntryWrite(args)
	if err != nil {
		return nil, err
	}
	record := domain.IdempotencyRecord{Key: req.IdempotencyKey, Tool: domain.AddOrUpdateProfileEntryTool, RequestHash: req.RequestHash}
	asIs := func(_ int, err error) error { return err }
	return a.writeProfileForToken(ctx, auth, record, profileWrites{entries: []domain.EntryWrite{req.EntryWrite}}, asIs,
		func(revision *domain.WrittenRevision, written writtenProfile) any {
			return domain.EntryWriteResult{Revision: revision, Entry: written.entries[0]}
		})
}

// BatchUpsertProfileEntries runs profile-write.v1 section 4.1 over the basics, sections and entries of
// a batch and returns the compact JSON of the result. The whole call counts once against WRITE_RATE.
func (a *App) BatchUpsertProfileEntries(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	if err := a.allowWrite(auth.User.ID); err != nil {
		return nil, err
	}
	response, err := a.writeBatchForToken(ctx, auth, args)
	if err != nil {
		return nil, fmt.Errorf("writing profile entries: %w", err)
	}
	return response, nil
}

func (a *App) writeBatchForToken(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	var writes profileWrites
	req, err := domain.ParseBatchWrite(args, func(sent domain.BasicsWrite) error {
		basics, err := checkBasicsWrite(auth.User.ID, sent)
		writes.basics = basics
		return err
	})
	if err != nil {
		return nil, err
	}
	writes.sections, writes.entries = req.Sections, req.Entries
	record := domain.IdempotencyRecord{Key: req.IdempotencyKey, Tool: domain.BatchUpsertProfileEntriesTool, RequestHash: req.RequestHash}
	atItem := func(i int, err error) error { return domain.AtBatchIndex(err, "entries", i) }
	return a.writeProfileForToken(ctx, auth, record, writes, atItem,
		func(revision *domain.WrittenRevision, written writtenProfile) any {
			result := domain.BatchWriteResult{
				Revision: revision, Basics: written.basics, Sections: written.sections,
				Entries: make([]domain.BatchEntryResult, len(written.entries)),
			}
			for i, entry := range written.entries {
				result.Entries[i] = domain.BatchEntryResult{Index: i, EntryResult: entry}
			}
			return result
		})
}

// profileWrites is what one call asks to write. basics is nil when none were sent.
type profileWrites struct {
	basics   *basicsChange
	sections []domain.SectionWrite
	entries  []domain.EntryWrite
}

// writtenProfile reports each write of a call, in request order.
type writtenProfile struct {
	basics   *domain.BasicsResult
	sections []domain.SectionResult
	entries  []domain.EntryResult
}

// basicsChange is a batch's basics after the value rules, not yet merged with the stored variants.
type basicsChange struct {
	expectedVersion int
	next            domain.ProfileBasics
	sentVariants    []domain.SentVariant
}

// checkBasicsWrite applies the rules of PUT /profile/basics to a batch's basics.
func checkBasicsWrite(userID string, sent domain.BasicsWrite) (*basicsChange, error) {
	custom, err := json.Marshal(sent.Custom)
	if err != nil {
		return nil, fmt.Errorf("encoding basics custom: %w", err)
	}
	next, err := normalizeBasics(userID, BasicsInput{
		Name: sent.Name, Title: sent.Title, Email: sent.Email, Phone: sent.Phone, Location: sent.Location,
		Links: sent.Links, SummaryVariants: sent.SummaryVariants, Custom: custom,
	})
	if err != nil {
		return nil, domain.AtBasics(err)
	}
	return &basicsChange{expectedVersion: sent.ExpectedVersion, next: next, sentVariants: sent.SentVariants}, nil
}

// writeProfileForToken is the write transaction of both profile write tools: it re-checks the token,
// answers a replay, or applies the writes, appends at most one agent revision and
// encodes what result builds. locate places an entry's error in the calling tool's input.
func (a *App) writeProfileForToken(ctx context.Context, auth AuthToken, record domain.IdempotencyRecord,
	writes profileWrites, locate func(int, error) error,
	result func(*domain.WrittenRevision, writtenProfile) any,
) ([]byte, error) {
	var response []byte
	err := a.store.InTx(ctx, func(tx domain.Tx) error {
		now := a.now().UTC()
		token, err := a.verifyWriter(ctx, tx, auth, domain.ScopeProfileWrite, now)
		if err != nil {
			return err
		}
		record.APITokenID = token.ID
		// The replay lookup comes before IDs and versions, which the first call may have moved.
		response, err = a.keyedWrite(ctx, tx, record, now, func() ([]byte, error) {
			starting, err := a.startingSnapshot(ctx, tx, token.UserID)
			if err != nil {
				return nil, err
			}
			written, err := a.applyWrites(ctx, tx, token.UserID, writes, locate)
			if err != nil {
				return nil, err
			}
			actor := writeActor{createdBy: domain.CreatedByAgent, apiTokenID: &token.ID}
			revision, err := a.appendRevisionIfChanged(ctx, tx, token.UserID, actor, starting, "")
			if err != nil {
				return nil, err
			}
			var appended *domain.WrittenRevision
			if revision != nil {
				appended = &domain.WrittenRevision{ID: revision.ID, Version: revision.Version}
			}
			encoded, err := json.Marshal(result(appended, written))
			if err != nil {
				return nil, fmt.Errorf("encoding the result: %w", err)
			}
			return encoded, nil
		})
		return err
	})
	return response, err
}

// entryTarget is the stored row a write applies to: the section of a create, the entry of an update.
type entryTarget struct {
	section domain.ProfileSection
	entry   domain.ProfileEntry
}

// applyWrites resolves every ID, then checks every version, then validates and applies the basics, the
// sections and the entries, each list in request order. All bad IDs and all stale versions are listed,
// in that order; data stops at the first failure. The caller's transaction rolls back whatever was
// applied before a failure.
func (a *App) applyWrites(ctx context.Context, tx domain.Tx, userID string, change profileWrites,
	locate func(int, error) error,
) (writtenProfile, error) {
	var none writtenProfile
	sections, writes := change.sections, change.entries
	atSection := func(i int, err error) error { return domain.AtBatchIndex(err, "sections", i) }
	var unknown []domain.Detail
	var current domain.ProfileBasics
	if change.basics != nil {
		var err error
		if current, err = currentBasics(ctx, tx, userID); err != nil {
			return none, err
		}
		unknown = unknownVariants(current, change.basics.sentVariants)
	}
	renamed := make([]domain.ProfileSection, len(sections))
	for i, write := range sections {
		if write.SectionID == "" {
			continue
		}
		section, err := tx.ProfileSectionByID(ctx, userID, write.SectionID)
		if errors.Is(err, domain.ErrNotFound) {
			missing := domain.Detail{Field: "section_id", Message: write.SectionID + " not found"}
			unknown = append(unknown, locatedDetails(atSection, i, idsNotFound(missing))...)
			continue
		}
		if err != nil {
			return none, fmt.Errorf("reading section to rename: %w", err)
		}
		renamed[i] = section
	}
	targets := make([]entryTarget, len(writes))
	for i, write := range writes {
		target, missing, err := resolveEntry(ctx, tx, userID, write)
		if err != nil {
			return none, err
		}
		if len(missing) > 0 {
			unknown = append(unknown, locatedDetails(locate, i, idsNotFound(missing...))...)
		}
		targets[i] = target
	}
	if len(unknown) > 0 {
		return none, idsNotFound(unknown...)
	}

	var stale []domain.Detail
	if change.basics != nil && change.basics.expectedVersion != current.Version {
		stale = append(stale, domain.Detail{Field: "basics.expected_version", Message: "basics changed since you loaded them"})
	}
	for i, write := range sections {
		if write.SectionID != "" && write.ExpectedVersion != renamed[i].Version {
			detail := domain.Detail{Field: "expected_version", Message: "section changed since you loaded it"}
			stale = append(stale, locatedDetails(atSection, i, staleWrite(detail))...)
		}
	}
	for i, write := range writes {
		if write.EntryID != "" && write.ExpectedVersion != targets[i].entry.Version {
			detail := domain.Detail{Field: "expected_version", Message: "entry changed since you loaded it"}
			stale = append(stale, locatedDetails(locate, i, staleWrite(detail))...)
		}
	}
	if len(stale) > 0 {
		return none, staleWrite(stale...)
	}

	var written writtenProfile
	if change.basics != nil {
		var err error
		if written.basics, err = applyBasics(ctx, tx, current, change.basics.next); err != nil {
			return none, err
		}
	}

	sectionResults := make([]domain.SectionResult, len(sections))
	created := map[string]domain.ProfileSection{}
	for i, write := range sections {
		var section domain.ProfileSection
		var outcome string
		var err error
		if write.SectionID == "" {
			section, err = insertCustomSection(ctx, tx, userID, write.Title)
			created[write.Ref], outcome = section, "created"
		} else {
			section, outcome, err = renameSection(ctx, tx, renamed[i], write.Title)
		}
		if err != nil {
			return none, atSection(i, err)
		}
		sectionResults[i] = domain.SectionResult{
			Index: i, Ref: write.Ref, SectionID: section.ID, Slug: section.Slug, Version: section.Version, Outcome: outcome,
		}
	}

	results := make([]domain.EntryResult, len(writes))
	for i, write := range writes {
		apply := a.createEntry
		if write.EntryID != "" {
			apply = a.updateEntry
		}
		if write.SectionRef != "" {
			targets[i].section = created[write.SectionRef]
		}
		entry, outcome, err := apply(ctx, tx, targets[i], write)
		if err != nil {
			return none, locate(i, err)
		}
		results[i] = domain.EntryResult{
			EntryID: entry.ID, SectionID: entry.SectionID, Version: entry.Version,
			Outcome: outcome, HighlightIDs: orderedHighlightIDs(entry.Data),
		}
	}
	written.sections, written.entries = sectionResults, results
	return written, nil
}

// unknownVariants lists the sent variant IDs that are not the member's current variants.
func unknownVariants(current domain.ProfileBasics, sent []domain.SentVariant) []domain.Detail {
	var unknown []domain.Detail
	for _, v := range sent {
		if !slices.ContainsFunc(current.SummaryVariants, func(s domain.SummaryVariant) bool { return s.ID == v.ID }) {
			field := "basics.summary_variants[" + strconv.Itoa(v.Index) + "].id"
			unknown = append(unknown, domain.Detail{Field: field, Message: v.ID + " not found"})
		}
	}
	return unknown
}

// applyBasics merges the sent variants into the stored ones and writes the basics when a stored value
// changes. The browser save replaces the variant list instead.
func applyBasics(ctx context.Context, tx domain.Tx, current, next domain.ProfileBasics) (*domain.BasicsResult, error) {
	next.SummaryVariants = domain.MergeVariants(current.SummaryVariants, next.SummaryVariants)
	if len(next.SummaryVariants) > maxVariants {
		return nil, domain.AtBasics(domain.InvalidField("summary_variants", nil, "must have at most %d items", maxVariants))
	}
	saved, err := storeBasics(ctx, tx, current, next)
	if err != nil {
		return nil, err
	}
	outcome := "updated"
	switch {
	case current.Version == 0:
		outcome = "created"
	case saved.Version == current.Version:
		outcome = "unchanged"
	}
	ids := []string{}
	for _, v := range saved.SummaryVariants {
		ids = append(ids, v.ID)
	}
	return &domain.BasicsResult{Outcome: outcome, Version: saved.Version, SummaryVariantIDs: ids}, nil
}

// renameSection writes a new title and version, or nothing when the title is already stored.
func renameSection(ctx context.Context, tx domain.Tx, section domain.ProfileSection, title string) (domain.ProfileSection, string, error) {
	if section.Title == title {
		return section, "unchanged", nil
	}
	section.Title = title
	section.Version++
	if err := tx.UpdateProfileSection(ctx, section); err != nil {
		return domain.ProfileSection{}, "", fmt.Errorf("writing profile section: %w", err)
	}
	return section, "updated", nil
}

// locatedDetails returns the details of a coded error as locate places them.
func locatedDetails(locate func(int, error) error, i int, err error) []domain.Detail {
	var coded *domain.Error
	errors.As(locate(i, err), &coded)
	return coded.Details
}

// resolveEntry reads the row a write applies to and lists the IDs it names that are not live rows of
// the member. The highlights of an unresolved entry are not looked at.
func resolveEntry(ctx context.Context, tx domain.Tx, userID string, write domain.EntryWrite) (entryTarget, []domain.Detail, error) {
	var target entryTarget
	// A section_ref names a section this call has yet to create.
	if write.SectionRef != "" {
		return target, nil, nil
	}
	if write.EntryID == "" {
		section, err := tx.ProfileSectionByID(ctx, userID, write.SectionID)
		if errors.Is(err, domain.ErrNotFound) {
			return target, []domain.Detail{{Field: "section_id", Message: write.SectionID + " not found"}}, nil
		}
		if err != nil {
			return target, nil, fmt.Errorf("reading section for a new entry: %w", err)
		}
		target.section = section
		return target, nil, nil
	}

	current, err := tx.ProfileEntryByID(ctx, userID, write.EntryID)
	if errors.Is(err, domain.ErrNotFound) {
		return target, []domain.Detail{{Field: "entry_id", Message: write.EntryID + " not found"}}, nil
	}
	if err != nil {
		return target, nil, fmt.Errorf("reading profile entry to update: %w", err)
	}
	target.entry = current

	existing := highlightIDs(current.Data)
	var unknown []domain.Detail
	missing := func(field string, index int, id string) {
		if !existing[id] {
			unknown = append(unknown, domain.Detail{Field: field, Index: &index, Message: id + " not found"})
		}
	}
	for i, id := range write.RemoveHighlightIDs {
		missing("remove_highlight_ids", i, id)
	}
	for _, h := range write.SentHighlights {
		missing("data.highlights.id", h.Index, h.ID)
	}
	return target, unknown, nil
}

// createEntry validates a new entry's data and adds it to the end of its section.
func (a *App) createEntry(ctx context.Context, tx domain.Tx, target entryTarget, write domain.EntryWrite) (domain.ProfileEntry, string, error) {
	var none domain.ProfileEntry
	section := target.section
	data, err := domain.ValidateEntryData(section.EntryType, write.Data)
	if err != nil {
		return none, "", err
	}
	if err := checkEntryFlags(section.EntryType, write); err != nil {
		return none, "", err
	}
	// Read the raw request: validation turns a null or blank id into the same thing as no id.
	highlights, _ := write.Data["highlights"].([]any)
	for i, item := range highlights {
		if h, ok := item.(map[string]any); ok {
			if _, present := h["id"]; present {
				return none, "", domain.InvalidField("data.highlights.id", &i, "is not allowed when creating an entry")
			}
		}
	}
	if err := finishEntryData(section.EntryType, data, nil); err != nil {
		return none, "", err
	}
	displayStyle := write.DisplayStyle
	if displayStyle == "" {
		displayStyle = "full"
	}
	entry, err := a.insertEntry(ctx, tx, section, data, displayStyle, write.IsFeatured != nil && *write.IsFeatured)
	return entry, "created", err
}

// updateEntry validates an update's data, merges its highlights into the stored ones and writes the
// entry when a stored value changes. The browser update replaces the highlight list instead.
func (a *App) updateEntry(ctx context.Context, tx domain.Tx, target entryTarget, write domain.EntryWrite) (domain.ProfileEntry, string, error) {
	var none domain.ProfileEntry
	current := target.entry
	data, err := domain.ValidateEntryData(current.EntryType, write.Data)
	if err != nil {
		return none, "", err
	}
	if err := checkEntryFlags(current.EntryType, write); err != nil {
		return none, "", err
	}
	stored, _ := current.Data["highlights"].([]any)
	sent, _ := data["highlights"].([]any)
	merged := domain.MergeHighlights(stored, sent, write.RemoveHighlightIDs)
	if err := domain.CheckHighlightCount(merged); err != nil {
		return none, "", err
	}
	if len(merged) > 0 {
		data["highlights"] = merged
	} else {
		delete(data, "highlights")
	}
	if err := finishEntryData(current.EntryType, data, highlightIDs(current.Data)); err != nil {
		return none, "", err
	}

	next := current
	next.Data = data
	if write.DisplayStyle != "" {
		next.DisplayStyle = write.DisplayStyle
	}
	if write.IsFeatured != nil {
		next.IsFeatured = *write.IsFeatured
	}
	if reflect.DeepEqual(next, current) {
		return current, "unchanged", nil
	}
	next.Version++
	next.UpdatedAt = a.now()
	if err := tx.UpdateProfileEntry(ctx, next); err != nil {
		return none, "", fmt.Errorf("writing profile entry: %w", err)
	}
	return next, "updated", nil
}

// checkEntryFlags refuses a display flag on an entry type that has no use for it.
func checkEntryFlags(entryType domain.EntryType, req domain.EntryWrite) error {
	const notAllowed = "is not allowed for this entry type"
	if req.DisplayStyle != "" && entryType != domain.EntryTypeWork && entryType != domain.EntryTypeVolunteer {
		return domain.InvalidField("display_style", nil, notAllowed)
	}
	if req.IsFeatured != nil && entryType != domain.EntryTypeSkill {
		return domain.InvalidField("is_featured", nil, notAllowed)
	}
	return nil
}

// staleWrite is the conflict of one or more stale expected_version values.
func staleWrite(details ...domain.Detail) error {
	return fmt.Errorf("checking versions: %w %w", domain.ErrConflict, &domain.Error{
		Code:    "conflict",
		Message: "Your profile changed since you loaded it",
		Details: details,
	})
}

// idsNotFound lists IDs that name no live row of the member; unknown, deleted and foreign read alike.
func idsNotFound(details ...domain.Detail) error {
	return fmt.Errorf("resolving ids: %w %w", domain.ErrNotFound, &domain.Error{
		Code:    "not_found",
		Message: "Some IDs were not found",
		Details: details,
	})
}

// orderedHighlightIDs returns the IDs in stored order, never nil.
func orderedHighlightIDs(data map[string]any) []string {
	ids := []string{}
	highlights, _ := data["highlights"].([]any)
	for _, item := range highlights {
		ids = append(ids, item.(map[string]any)["id"].(string))
	}
	return ids
}
