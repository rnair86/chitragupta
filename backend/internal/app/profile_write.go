package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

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
			bracketDetailIndexes(coded)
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
	var response []byte
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		now := a.now().UTC()
		token, err := a.verifyWriter(ctx, tx, auth, domain.ScopeProfileWrite, now)
		if err != nil {
			return err
		}
		record := domain.IdempotencyRecord{
			APITokenID: token.ID, Key: req.IdempotencyKey, Tool: domain.AddOrUpdateProfileEntryTool, RequestHash: req.RequestHash,
		}
		// The replay lookup comes before IDs and versions, which the first call may have moved.
		response, err = a.keyedWrite(ctx, tx, record, now, func() ([]byte, error) {
			return a.writeEntry(ctx, tx, token, req)
		})
		return err
	})
	return response, err
}

// writeEntry applies one create or update, appends its revision and returns the encoded result.
func (a *App) writeEntry(ctx context.Context, tx domain.Tx, token domain.APIToken, req domain.EntryWriteRequest) ([]byte, error) {
	starting, err := a.startingSnapshot(ctx, tx, token.UserID)
	if err != nil {
		return nil, err
	}
	write := a.createEntry
	if req.EntryID != "" {
		write = a.updateEntry
	}
	entry, outcome, err := write(ctx, tx, token.UserID, req)
	if err != nil {
		return nil, err
	}
	actor := writeActor{createdBy: domain.CreatedByAgent, apiTokenID: &token.ID}
	revision, err := a.appendRevisionIfChanged(ctx, tx, token.UserID, actor, starting, "")
	if err != nil {
		return nil, err
	}

	result := domain.EntryWriteResult{Entry: domain.EntryResult{
		EntryID: entry.ID, SectionID: entry.SectionID, Version: entry.Version,
		Outcome: outcome, HighlightIDs: orderedHighlightIDs(entry.Data),
	}}
	if revision != nil {
		result.Revision = &domain.WrittenRevision{ID: revision.ID, Version: revision.Version}
	}
	response, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("encoding the result: %w", err)
	}
	return response, nil
}

// createEntry adds an entry to the requested section and returns it with its outcome.
func (a *App) createEntry(ctx context.Context, tx domain.Tx, userID string, req domain.EntryWriteRequest) (domain.ProfileEntry, string, error) {
	var none domain.ProfileEntry
	section, err := tx.ProfileSectionByID(ctx, userID, req.SectionID)
	if errors.Is(err, domain.ErrNotFound) {
		return none, "", idsNotFound(domain.Detail{Field: "section_id", Message: req.SectionID + " not found"})
	}
	if err != nil {
		return none, "", fmt.Errorf("reading section for a new entry: %w", err)
	}
	data, err := domain.ValidateEntryData(section.EntryType, req.Data)
	if err != nil {
		return none, "", err
	}
	if err := checkEntryFlags(section.EntryType, req); err != nil {
		return none, "", err
	}
	// Read the raw request: validation turns a null or blank id into the same thing as no id.
	highlights, _ := req.Data["highlights"].([]any)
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
	displayStyle := req.DisplayStyle
	if displayStyle == "" {
		displayStyle = "full"
	}
	entry, err := a.insertEntry(ctx, tx, section, data, displayStyle, req.IsFeatured != nil && *req.IsFeatured)
	return entry, "created", err
}

// updateEntry resolves the entry and highlight IDs, then checks the version, then the data. The
// browser update validates data first, and replaces the highlight list where this one merges it.
func (a *App) updateEntry(ctx context.Context, tx domain.Tx, userID string, req domain.EntryWriteRequest) (domain.ProfileEntry, string, error) {
	var none domain.ProfileEntry
	current, err := tx.ProfileEntryByID(ctx, userID, req.EntryID)
	if errors.Is(err, domain.ErrNotFound) {
		return none, "", idsNotFound(domain.Detail{Field: "entry_id", Message: req.EntryID + " not found"})
	}
	if err != nil {
		return none, "", fmt.Errorf("reading profile entry to update: %w", err)
	}

	existing := highlightIDs(current.Data)
	var unknown []domain.Detail
	missing := func(field string, index int, id string) {
		if !existing[id] {
			unknown = append(unknown, domain.Detail{Field: field, Index: &index, Message: id + " not found"})
		}
	}
	for i, id := range req.RemoveHighlightIDs {
		missing("remove_highlight_ids", i, id)
	}
	for _, h := range req.SentHighlights {
		missing("data.highlights.id", h.Index, h.ID)
	}
	if len(unknown) > 0 {
		return none, "", idsNotFound(unknown...)
	}
	if req.ExpectedVersion != current.Version {
		return none, "", fmt.Errorf("entry is at version %d: %w %w", current.Version, domain.ErrConflict, &domain.Error{
			Code:    "conflict",
			Message: "Your profile changed since you loaded it",
			Details: []domain.Detail{{Field: "expected_version", Message: "entry changed since you loaded it"}},
		})
	}

	data, err := domain.ValidateEntryData(current.EntryType, req.Data)
	if err != nil {
		return none, "", err
	}
	if err := checkEntryFlags(current.EntryType, req); err != nil {
		return none, "", err
	}
	stored, _ := current.Data["highlights"].([]any)
	sent, _ := data["highlights"].([]any)
	merged := domain.MergeHighlights(stored, sent, req.RemoveHighlightIDs)
	if err := domain.CheckHighlightCount(merged); err != nil {
		return none, "", err
	}
	if len(merged) > 0 {
		data["highlights"] = merged
	} else {
		delete(data, "highlights")
	}
	if err := finishEntryData(current.EntryType, data, existing); err != nil {
		return none, "", err
	}

	next := current
	next.Data = data
	if req.DisplayStyle != "" {
		next.DisplayStyle = req.DisplayStyle
	}
	if req.IsFeatured != nil {
		next.IsFeatured = *req.IsFeatured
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
func checkEntryFlags(entryType domain.EntryType, req domain.EntryWriteRequest) error {
	const notAllowed = "is not allowed for this entry type"
	if req.DisplayStyle != "" && entryType != domain.EntryTypeWork && entryType != domain.EntryTypeVolunteer {
		return domain.InvalidField("display_style", nil, notAllowed)
	}
	if req.IsFeatured != nil && entryType != domain.EntryTypeSkill {
		return domain.InvalidField("is_featured", nil, notAllowed)
	}
	return nil
}

// idsNotFound lists IDs that name no live row of the member; unknown, deleted and foreign read alike.
func idsNotFound(details ...domain.Detail) error {
	return fmt.Errorf("resolving ids: %w %w", domain.ErrNotFound, &domain.Error{
		Code:    "not_found",
		Message: "Some IDs were not found",
		Details: details,
	})
}

// bracketDetailIndexes rewrites a coded error's list positions into the field path, as a single-item
// write reports them: data.highlights[1].text, with no index (profile-write.v1 section 6).
func bracketDetailIndexes(err *domain.Error) {
	for i, detail := range err.Details {
		if detail.Index == nil {
			continue
		}
		at := "[" + strconv.Itoa(*detail.Index) + "]"
		if rest, ok := strings.CutPrefix(detail.Field, "data.highlights"); ok {
			err.Details[i].Field = "data.highlights" + at + rest
		} else {
			err.Details[i].Field = detail.Field + at
		}
		err.Details[i].Index = nil
	}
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
