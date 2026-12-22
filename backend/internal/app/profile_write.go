package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// AddOrUpdateProfileEntry runs profile-write.v1 section 4.1 for one entry and returns the compact
// JSON of the result. Only the create path is implemented.
func (a *App) AddOrUpdateProfileEntry(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	if err := a.allowWrite(auth.User.ID); err != nil {
		return nil, err
	}
	response, err := a.createEntryForToken(ctx, auth, args)
	if err != nil {
		var coded *domain.Error
		if errors.As(err, &coded) {
			bracketDetailIndexes(coded)
		}
		return nil, fmt.Errorf("writing a profile entry: %w", err)
	}
	return response, nil
}

func (a *App) createEntryForToken(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	req, err := domain.ParseEntryCreate(args)
	if err != nil {
		return nil, err
	}
	var response []byte
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		token, err := a.verifyWriter(ctx, tx, auth, domain.ScopeProfileWrite, a.now().UTC())
		if err != nil {
			return err
		}
		starting, err := a.startingSnapshot(ctx, tx, token.UserID)
		if err != nil {
			return err
		}
		section, err := tx.ProfileSectionByID(ctx, token.UserID, req.SectionID)
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("reading section for a new entry: %w %w", err, &domain.Error{
				Code:    "not_found",
				Message: "Some IDs were not found",
				Details: []domain.Detail{{Field: "section_id", Message: req.SectionID + " not found"}},
			})
		}
		if err != nil {
			return fmt.Errorf("reading section for a new entry: %w", err)
		}
		entry, err := a.addEntry(ctx, tx, section, req)
		if err != nil {
			return err
		}
		actor := writeActor{createdBy: domain.CreatedByAgent, apiTokenID: &token.ID}
		revision, err := a.appendRevisionIfChanged(ctx, tx, token.UserID, actor, starting, "")
		if err != nil {
			return err
		}

		result := domain.EntryWriteResult{Entry: domain.EntryResult{
			EntryID: entry.ID, SectionID: entry.SectionID, Version: entry.Version,
			Outcome: "created", HighlightIDs: orderedHighlightIDs(entry.Data),
		}}
		if revision != nil {
			result.Revision = &domain.WrittenRevision{ID: revision.ID, Version: revision.Version}
		}
		if response, err = json.Marshal(result); err != nil {
			return fmt.Errorf("encoding the result: %w", err)
		}
		return nil
	})
	return response, err
}

// addEntry applies the entry data step of section 4.1 and stores the new entry.
func (a *App) addEntry(ctx context.Context, tx domain.Tx, section domain.ProfileSection, req domain.EntryCreateRequest) (domain.ProfileEntry, error) {
	var none domain.ProfileEntry
	data, err := domain.ValidateEntryData(section.EntryType, req.Data)
	if err != nil {
		return none, err
	}
	const notAllowed = "is not allowed for this entry type"
	if req.DisplayStyle != "" && section.EntryType != domain.EntryTypeWork && section.EntryType != domain.EntryTypeVolunteer {
		return none, domain.InvalidField("display_style", nil, notAllowed)
	}
	if req.IsFeatured != nil && section.EntryType != domain.EntryTypeSkill {
		return none, domain.InvalidField("is_featured", nil, notAllowed)
	}
	// Read the raw request: validation turns a null or blank id into the same thing as no id.
	highlights, _ := req.Data["highlights"].([]any)
	for i, item := range highlights {
		if h, ok := item.(map[string]any); ok {
			if _, present := h["id"]; present {
				return none, domain.InvalidField("data.highlights.id", &i, "is not allowed when creating an entry")
			}
		}
	}
	if err := finishEntryData(section.EntryType, data, nil); err != nil {
		return none, err
	}
	displayStyle := req.DisplayStyle
	if displayStyle == "" {
		displayStyle = "full"
	}
	return a.insertEntry(ctx, tx, section, data, displayStyle, req.IsFeatured != nil && *req.IsFeatured)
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
