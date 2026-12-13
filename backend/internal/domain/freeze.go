package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ContentSchemaVersion is the resume-content contract version FreezeResume writes.
const ContentSchemaVersion = 1

// ContentDocument is the head metadata frozen into a revision.
type ContentDocument struct {
	Title   string `json:"title"`
	Company string `json:"company"`
	Role    string `json:"role"`
}

// ResumeContent is a frozen resume: resolved text, not references (resume-content.v1).
type ResumeContent struct {
	SchemaVersion int              `json:"content_schema_version"`
	Document      ContentDocument  `json:"document"`
	Basics        ContentBasics    `json:"basics"`
	Sections      []ContentSection `json:"sections"`
}

// ContentBasics is the frozen header of a resume.
type ContentBasics struct {
	Name             string         `json:"name"`
	Headline         string         `json:"headline"`
	Email            string         `json:"email"`
	Phone            string         `json:"phone"`
	Location         Location       `json:"location"`
	Links            []Link         `json:"links"`
	Custom           map[string]any `json:"custom"`
	SummaryVariantID string         `json:"summary_variant_id,omitempty"`
	Summary          string         `json:"summary,omitempty"`
}

// ContentSection is a frozen section and its entries in print order.
type ContentSection struct {
	SectionID string         `json:"section_id"`
	Slug      string         `json:"slug"`
	Title     string         `json:"title"`
	EntryType EntryType      `json:"entry_type"`
	Entries   []ContentEntry `json:"entries"`
}

// ContentEntry is a frozen profile entry.
type ContentEntry struct {
	EntryID      string         `json:"entry_id"`
	EntryVersion int            `json:"entry_version"`
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	Data         map[string]any `json:"data"`
}

// CanonicalJSON returns the RFC 8785 bytes stored in document_revisions.content_json.
func (c ResumeContent) CanonicalJSON() ([]byte, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("encoding resume content: %w", err)
	}
	var generic any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return nil, fmt.Errorf("decoding resume content: %w", err)
	}
	var b strings.Builder
	if err := writeCanonical(&b, generic); err != nil {
		return nil, fmt.Errorf("encoding resume content: %w", err)
	}
	return []byte(b.String()), nil
}

// resolver looks selected IDs up in one member's live profile and records the unknown ones.
type resolver struct {
	sections map[string]ProfileSection
	entries  map[string]ProfileEntry
	missing  []Detail
}

func (r *resolver) miss(field, id string) {
	r.missing = append(r.missing, Detail{Field: field, Message: id + " not found"})
}

// FreezeResume resolves a selection against the member's live profile (save_resume.v1 section 2.7,
// step 8) and copies the selected text (resume-content.v1 section 2).
func FreezeResume(profile Profile, sel ResumeSelection, doc ContentDocument) (ResumeContent, error) {
	r := resolver{sections: map[string]ProfileSection{}, entries: map[string]ProfileEntry{}}
	for _, s := range profile.Sections {
		if s.DeletedAt != nil {
			continue
		}
		r.sections[strings.ToLower(s.ID)] = s
		for _, e := range s.Entries {
			if e.DeletedAt == nil {
				r.entries[strings.ToLower(e.ID)] = e
			}
		}
	}

	var variant SummaryVariant
	if id := sel.SummaryVariantID; id != "" {
		i := slices.IndexFunc(profile.Basics.SummaryVariants, func(v SummaryVariant) bool { return strings.EqualFold(v.ID, id) })
		if i < 0 {
			r.miss("content.summary_variant_id", id)
		} else {
			variant = profile.Basics.SummaryVariants[i]
		}
	}
	for i, s := range sel.Sections {
		if _, ok := r.sections[strings.ToLower(s.SectionID)]; !ok {
			r.miss(fmt.Sprintf("content.sections[%d].section_id", i), s.SectionID)
		}
		for j, e := range s.Entries {
			if _, ok := r.entries[strings.ToLower(e.EntryID)]; !ok {
				r.miss(fmt.Sprintf("content.sections[%d].entries[%d].entry_id", i, j), e.EntryID)
			}
		}
	}
	highlights := r.resolveHighlights(sel)
	if len(r.missing) > 0 {
		return ResumeContent{}, fmt.Errorf("resolving the selection: %w %w", ErrNotFound,
			&Error{Code: "not_found", Message: "Some IDs were not found", Details: r.missing})
	}
	if err := r.checkPlacement(sel); err != nil {
		return ResumeContent{}, err
	}

	content := ResumeContent{
		SchemaVersion: ContentSchemaVersion,
		Document:      doc,
		Basics:        freezeBasics(profile.Basics, variant),
		Sections:      make([]ContentSection, 0, len(sel.Sections)),
	}
	for i, s := range sel.Sections {
		section := r.sections[strings.ToLower(s.SectionID)]
		frozen := ContentSection{
			SectionID: section.ID, Slug: section.Slug, Title: section.Title, EntryType: section.EntryType,
			Entries: make([]ContentEntry, 0, len(s.Entries)),
		}
		for j, e := range s.Entries {
			entry, err := freezeEntry(r.entries[strings.ToLower(e.EntryID)], e.HighlightIDs != nil, highlights[entryPosition{i, j}])
			if err != nil {
				return ResumeContent{}, err
			}
			frozen.Entries = append(frozen.Entries, entry)
		}
		content.Sections = append(content.Sections, frozen)
	}
	return content, nil
}

type entryPosition struct{ section, entry int }

// resolveHighlights returns the selected highlights of every entry that sent highlight_ids.
func (r *resolver) resolveHighlights(sel ResumeSelection) map[entryPosition][]any {
	out := map[entryPosition][]any{}
	for i, s := range sel.Sections {
		for j, e := range s.Entries {
			entry, ok := r.entries[strings.ToLower(e.EntryID)]
			if !ok || e.HighlightIDs == nil || !hasHighlightsField(entry.EntryType) {
				continue
			}
			current := map[string]any{}
			list, _ := entry.Data["highlights"].([]any)
			for _, h := range list {
				if m, ok := h.(map[string]any); ok {
					if id, ok := m["id"].(string); ok {
						current[strings.ToLower(id)] = m
					}
				}
			}
			selected := make([]any, 0, len(e.HighlightIDs))
			for k, id := range e.HighlightIDs {
				h, ok := current[strings.ToLower(id)]
				if !ok {
					r.miss(fmt.Sprintf("content.sections[%d].entries[%d].highlight_ids[%d]", i, j, k), id)
					continue
				}
				selected = append(selected, h)
			}
			out[entryPosition{i, j}] = selected
		}
	}
	return out
}

// checkPlacement runs the checks that need the resolved entries' types and sections.
func (r *resolver) checkPlacement(sel ResumeSelection) error {
	for i, s := range sel.Sections {
		for j, e := range s.Entries {
			entry := r.entries[strings.ToLower(e.EntryID)]
			path := fmt.Sprintf("content.sections[%d].entries[%d]", i, j)
			if !strings.EqualFold(entry.SectionID, s.SectionID) {
				return InvalidField(path+".entry_id", nil, "is not in this section")
			}
			if e.HighlightIDs != nil && !hasHighlightsField(entry.EntryType) {
				return InvalidField(path+".highlight_ids", nil, "is not allowed for this entry type")
			}
		}
	}
	return nil
}

func hasHighlightsField(entryType EntryType) bool {
	def, _ := FieldDefinitionFor(entryType)
	return slices.ContainsFunc(def.Fields, func(f FieldDef) bool { return f.Kind == FieldKindHighlights })
}

func freezeBasics(b ProfileBasics, variant SummaryVariant) ContentBasics {
	out := ContentBasics{
		Name: b.Name, Headline: b.Title, Email: b.Email, Phone: b.Phone, Location: b.Location,
		Links: b.Links, Custom: b.Custom,
		SummaryVariantID: variant.ID, Summary: variant.Summary,
	}
	if variant.Headline != "" {
		out.Headline = variant.Headline
	}
	if out.Links == nil {
		out.Links = []Link{}
	}
	if out.Custom == nil {
		out.Custom = map[string]any{}
	}
	return out
}

// freezeEntry copies one entry, keeping only the selected highlights when the caller chose them.
func freezeEntry(entry ProfileEntry, chose bool, highlights []any) (ContentEntry, error) {
	data := maps.Clone(entry.Data)
	if data == nil {
		data = map[string]any{}
	}
	if chose {
		data["highlights"] = highlights
	}
	data, _ = pruneObject(data).(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	// The input was already validated, so a failure here is a server fault and must not read as
	// invalid_input (resume-content.v1 section 6).
	if _, err := ValidateEntryData(entry.EntryType, data); err != nil {
		return ContentEntry{}, fmt.Errorf("frozen data of entry %s is not valid: %v", entry.ID, err)
	}
	return ContentEntry{
		EntryID: entry.ID, EntryVersion: entry.Version, DisplayStyle: entry.DisplayStyle,
		IsFeatured: entry.IsFeatured, Data: data,
	}, nil
}
