package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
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

// BasicsText is the headline and summary of a resume as overridden, or as the profile had them.
type BasicsText struct {
	Headline *string `json:"headline,omitempty"`
	Summary  *string `json:"summary,omitempty"`
}

// SectionText is a section title as overridden, or as the profile had it.
type SectionText struct {
	Title string `json:"title"`
}

// EntryOverrides holds the overridden values of an entry, or the profile values they replaced.
type EntryOverrides struct {
	DisplayStyle string              `json:"display_style,omitempty"`
	IsFeatured   *bool               `json:"is_featured,omitempty"`
	Fields       map[string]string   `json:"fields,omitempty"`
	Highlights   []HighlightOverride `json:"highlights,omitempty"`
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
	BasicsVersion    *int           `json:"basics_version,omitempty"`
	Overrides        *BasicsText    `json:"overrides,omitempty"`
	Source           *BasicsText    `json:"source,omitempty"`
}

// ContentSection is a frozen section and its entries in print order.
type ContentSection struct {
	SectionID      string         `json:"section_id"`
	SectionVersion *int           `json:"section_version,omitempty"`
	Slug           string         `json:"slug"`
	Title          string         `json:"title"`
	EntryType      EntryType      `json:"entry_type"`
	Overrides      *SectionText   `json:"overrides,omitempty"`
	Source         *SectionText   `json:"source,omitempty"`
	Entries        []ContentEntry `json:"entries"`
}

// ContentEntry is a frozen profile entry.
type ContentEntry struct {
	EntryID      string          `json:"entry_id"`
	EntryVersion int             `json:"entry_version"`
	DisplayStyle string          `json:"display_style"`
	IsFeatured   bool            `json:"is_featured"`
	Overrides    *EntryOverrides `json:"overrides,omitempty"`
	Source       *EntryOverrides `json:"source,omitempty"`
	Data         map[string]any  `json:"data"`
}

// CanonicalJSON returns the RFC 8785 bytes stored in document_revisions.content_json.
func (c ResumeContent) CanonicalJSON() ([]byte, error) {
	out, err := canonicalJSON(c)
	if err != nil {
		return nil, fmt.Errorf("encoding resume content: %w", err)
	}
	return out, nil
}

// canonicalJSON returns the RFC 8785 form of anything encoding/json can marshal.
func canonicalJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var generic any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	var b strings.Builder
	if err := writeCanonical(&b, generic); err != nil {
		return nil, err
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
// step 8), copies the selected text and applies the overrides (resume-content.v1 section 2).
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
	fields, err := r.checkPlacement(sel)
	if err != nil {
		return ResumeContent{}, err
	}

	content := ResumeContent{
		SchemaVersion: ContentSchemaVersion,
		Document:      doc,
		Basics:        freezeBasics(profile.Basics, variant, sel),
		Sections:      make([]ContentSection, 0, len(sel.Sections)),
	}
	for i, s := range sel.Sections {
		section := r.sections[strings.ToLower(s.SectionID)]
		frozen := ContentSection{
			SectionID: section.ID, SectionVersion: new(section.Version), Slug: section.Slug, Title: section.Title,
			EntryType: section.EntryType, Entries: make([]ContentEntry, 0, len(s.Entries)),
		}
		if s.TitleOverride != "" {
			frozen.Title = s.TitleOverride
			frozen.Overrides, frozen.Source = &SectionText{Title: s.TitleOverride}, &SectionText{Title: section.Title}
		}
		for j, e := range s.Entries {
			at := entryPosition{i, j}
			entry, err := freezeEntry(r.entries[strings.ToLower(e.EntryID)], e, highlights[at], fields[at])
			if err != nil {
				return ResumeContent{}, err
			}
			frozen.Entries = append(frozen.Entries, entry)
		}
		content.Sections = append(content.Sections, frozen)
	}
	if err := checkOverridePairing(content); err != nil {
		return ResumeContent{}, err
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

// checkPlacement runs the checks that need the resolved entries' types and sections, and returns
// each entry's field overrides normalized by their kind rules.
func (r *resolver) checkPlacement(sel ResumeSelection) (map[entryPosition]map[string]string, error) {
	const notAllowed = "is not allowed for this entry type"
	fields := map[entryPosition]map[string]string{}
	for i, s := range sel.Sections {
		for j, e := range s.Entries {
			entry := r.entries[strings.ToLower(e.EntryID)]
			path := fmt.Sprintf("content.sections[%d].entries[%d]", i, j)
			if !strings.EqualFold(entry.SectionID, s.SectionID) {
				return nil, InvalidField(path+".entry_id", nil, "is not in this section")
			}
			if !hasHighlightsField(entry.EntryType) {
				if e.HighlightIDs != nil {
					return nil, InvalidField(path+".highlight_ids", nil, notAllowed)
				}
				if e.HighlightOverrides != nil {
					return nil, InvalidField(path+".highlight_overrides", nil, notAllowed)
				}
			}
			if e.DisplayStyle != "" && !allowsDisplayStyle(entry.EntryType) {
				return nil, InvalidField(path+".display_style", nil, notAllowed)
			}
			if e.IsFeatured != nil && !allowsIsFeatured(entry.EntryType) {
				return nil, InvalidField(path+".is_featured", nil, notAllowed)
			}
			normalized, err := checkFieldOverrides(path, entry.EntryType, e.FieldOverrides)
			if err != nil {
				return nil, err
			}
			fields[entryPosition{i, j}] = normalized
			if err := checkHighlightOverrides(path, entry, e); err != nil {
				return nil, err
			}
		}
	}
	return fields, nil
}

// checkFieldOverrides returns the values to freeze, where "" removes an optional field.
func checkFieldOverrides(path string, entryType EntryType, overrides map[string]string) (map[string]string, error) {
	def, _ := FieldDefinitionFor(entryType)
	out := make(map[string]string, len(overrides))
	for _, key := range slices.Sorted(maps.Keys(overrides)) {
		fieldPath := fieldOverridePath(path, key)
		i := slices.IndexFunc(def.Fields, func(f FieldDef) bool { return f.Key == key })
		if i < 0 || def.Fields[i].Kind == FieldKindList || def.Fields[i].Kind == FieldKindHighlights {
			return nil, InvalidField(fieldPath, nil, "is not a field that can be overridden")
		}
		value, err := normalizeFieldValue(fieldPath, def.Fields[i], overrides[key])
		if err != nil {
			return nil, err
		}
		if value == nil && def.Fields[i].Required {
			return nil, InvalidField(fieldPath, nil, "is required")
		}
		out[key], _ = value.(string)
	}
	return out, nil
}

// checkHighlightOverrides requires every overridden highlight to be one the resume prints.
func checkHighlightOverrides(path string, entry ProfileEntry, e EntrySelection) error {
	selected := e.HighlightIDs
	if selected == nil {
		list, _ := entry.Data["highlights"].([]any)
		for _, h := range list {
			selected = append(selected, highlightID(h))
		}
	}
	for k, override := range e.HighlightOverrides {
		if !slices.ContainsFunc(selected, func(id string) bool { return strings.EqualFold(id, override.ID) }) {
			return InvalidField(fmt.Sprintf("%s.highlight_overrides[%d].id", path, k), nil, "must be a selected highlight of this entry")
		}
	}
	return nil
}

func highlightID(h any) string {
	m, _ := h.(map[string]any)
	id, _ := m["id"].(string)
	return id
}

// checkOverridePairing requires overrides and source to name the same keys and highlight IDs.
func checkOverridePairing(c ResumeContent) error {
	basics := func(t *BasicsText) [2]bool {
		v := cmp.Or(t, &BasicsText{})
		return [2]bool{v.Headline != nil, v.Summary != nil}
	}
	entry := func(o *EntryOverrides) string {
		v := cmp.Or(o, &EntryOverrides{})
		ids := make([]string, 0, len(v.Highlights))
		for _, h := range v.Highlights {
			ids = append(ids, h.ID)
		}
		return fmt.Sprintf("%t %t %q %q", v.DisplayStyle != "", v.IsFeatured != nil, slices.Sorted(maps.Keys(v.Fields)), ids)
	}
	paired := basics(c.Basics.Overrides) == basics(c.Basics.Source)
	for _, s := range c.Sections {
		paired = paired && (s.Overrides == nil) == (s.Source == nil)
		for _, e := range s.Entries {
			paired = paired && entry(e.Overrides) == entry(e.Source)
		}
	}
	if !paired {
		return errors.New("frozen overrides and source do not pair")
	}
	return nil
}

func hasHighlightsField(entryType EntryType) bool {
	def, _ := FieldDefinitionFor(entryType)
	return slices.ContainsFunc(def.Fields, func(f FieldDef) bool { return f.Kind == FieldKindHighlights })
}

func freezeBasics(b ProfileBasics, variant SummaryVariant, sel ResumeSelection) ContentBasics {
	out := ContentBasics{
		Name: b.Name, Headline: cmp.Or(variant.Headline, b.Title), Email: b.Email, Phone: b.Phone,
		Location: b.Location, Links: b.Links, Custom: b.Custom,
		SummaryVariantID: variant.ID, Summary: variant.Summary, BasicsVersion: new(b.Version),
	}
	var overrides, source BasicsText
	if sel.HeadlineOverride != nil {
		overrides.Headline, source.Headline = sel.HeadlineOverride, new(out.Headline)
		out.Headline = *sel.HeadlineOverride
	}
	if sel.SummaryOverride != nil {
		overrides.Summary, source.Summary = sel.SummaryOverride, new(out.Summary)
		out.Summary = *sel.SummaryOverride
	}
	if overrides != (BasicsText{}) {
		out.Overrides, out.Source = &overrides, &source
	}
	if out.Links == nil {
		out.Links = []Link{}
	}
	if out.Custom == nil {
		out.Custom = map[string]any{}
	}
	return out
}

// freezeEntry copies one entry, keeping only the selected highlights when the caller chose them,
// then applies the overrides over the copy and records what they replaced.
func freezeEntry(entry ProfileEntry, e EntrySelection, highlights []any, fields map[string]string) (ContentEntry, error) {
	data := maps.Clone(entry.Data)
	if data == nil {
		data = map[string]any{}
	}
	if e.HighlightIDs != nil {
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
	out := ContentEntry{
		EntryID: entry.ID, EntryVersion: entry.Version, DisplayStyle: entry.DisplayStyle,
		IsFeatured: entry.IsFeatured, Data: data,
	}
	var overrides, source EntryOverrides
	if e.DisplayStyle != "" {
		overrides.DisplayStyle, source.DisplayStyle = e.DisplayStyle, out.DisplayStyle
		out.DisplayStyle = e.DisplayStyle
	}
	if e.IsFeatured != nil {
		overrides.IsFeatured, source.IsFeatured = e.IsFeatured, new(out.IsFeatured)
		out.IsFeatured = *e.IsFeatured
	}
	if len(fields) > 0 {
		overrides.Fields, source.Fields = fields, make(map[string]string, len(fields))
		for key, value := range fields {
			source.Fields[key], _ = data[key].(string)
			if value == "" {
				delete(data, key)
			} else {
				data[key] = value
			}
		}
	}
	if len(e.HighlightOverrides) > 0 {
		list, _ := data["highlights"].([]any)
		list = slices.Clone(list)
		for _, override := range e.HighlightOverrides {
			i := slices.IndexFunc(list, func(h any) bool { return strings.EqualFold(highlightID(h), override.ID) })
			current, _ := list[i].(map[string]any)
			id := highlightID(current)
			was, _ := current["text"].(string)
			overrides.Highlights = append(overrides.Highlights, HighlightOverride{ID: id, Text: override.Text})
			source.Highlights = append(source.Highlights, HighlightOverride{ID: id, Text: was})
			list[i] = map[string]any{"id": id, "text": override.Text}
		}
		data["highlights"] = list
	}
	if source.DisplayStyle != "" || source.IsFeatured != nil || source.Fields != nil || source.Highlights != nil {
		out.Overrides, out.Source = &overrides, &source
	}
	return out, nil
}
