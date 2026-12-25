package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// BrowserDraftContent is the editor's draft of a resume (rest-routes.md section 10.3).
type BrowserDraftContent struct {
	Basics   BrowserDraftBasics
	Sections []BrowserDraftSection
}

// BrowserDraftBasics is the header of a draft. The Expected values are what the editor loaded from
// the profile; they are compared against it and never stored.
type BrowserDraftBasics struct {
	RefreshContact       bool
	ExpectedContact      *ExpectedContact
	SummaryVariantID     string
	RefreshIntroduction  bool
	ExpectedIntroduction *ExpectedIntroduction
	HeadlineOverride     *string
	SummaryOverride      *string
}

// BrowserDraftSection is one section of a draft. TitleOverride is "" when left out.
type BrowserDraftSection struct {
	SectionID            string
	RefreshTitle         bool
	ExpectedSectionTitle *string
	TitleOverride        string
	Entries              []BrowserDraftEntry
}

// BrowserDraftEntry is one entry of a draft.
type BrowserDraftEntry struct {
	EntrySelection
	Refresh  bool
	Expected *ExpectedEntry
}

// ExpectedContact is the profile contact block the editor loaded.
type ExpectedContact struct {
	Name     string         `json:"name"`
	Email    string         `json:"email"`
	Phone    string         `json:"phone"`
	Location Location       `json:"location"`
	Links    []Link         `json:"links"`
	Custom   map[string]any `json:"custom"`
}

// ExpectedIntroduction is the headline and summary the editor resolved for the selected variant.
type ExpectedIntroduction struct {
	Headline string `json:"headline"`
	Summary  string `json:"summary"`
}

// ExpectedEntry is the profile entry the editor loaded.
type ExpectedEntry struct {
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	Data         map[string]any `json:"data"`
}

// ParseBrowserDraft reads the content object of a browser write and reports the first shape error.
// The rules that need the base revision are checked by ResolveBrowserDraft.
func ParseBrowserDraft(raw []byte) (BrowserDraftContent, error) {
	var draft BrowserDraftContent
	var content map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&content) != nil || content == nil {
		return draft, InvalidField("content", nil, "must be an object")
	}
	if err := knownKeys(content, "content", "basics", "sections"); err != nil {
		return draft, err
	}
	var err error
	if draft.Basics, err = parseDraftBasics(content["basics"]); err != nil {
		return draft, err
	}
	sections, err := requiredList(content, "sections", "content.sections", maxResumeSections)
	if err != nil {
		return draft, err
	}
	seenSections, seenEntries := map[string]bool{}, map[string]bool{}
	for i, s := range sections {
		section, err := parseDraftSection(fmt.Sprintf("content.sections[%d]", i), s, seenSections, seenEntries)
		if err != nil {
			return draft, err
		}
		draft.Sections = append(draft.Sections, section)
	}
	return draft, nil
}

func parseDraftBasics(v any) (BrowserDraftBasics, error) {
	const path = "content.basics"
	var basics BrowserDraftBasics
	obj, ok := v.(map[string]any)
	if !ok {
		return basics, InvalidField(path, nil, "must be an object")
	}
	err := knownKeys(obj, path, "refresh_contact", "expected_contact", "summary_variant_id",
		"refresh_introduction", "expected_introduction", "headline_override", "summary_override")
	if err != nil {
		return basics, err
	}
	if basics.RefreshContact, err = requiredBool(obj, "refresh_contact", path); err != nil {
		return basics, err
	}
	if basics.RefreshIntroduction, err = requiredBool(obj, "refresh_introduction", path); err != nil {
		return basics, err
	}
	if v, present := obj["summary_variant_id"]; present {
		if basics.SummaryVariantID, err = uuidValue(path+".summary_variant_id", v); err != nil {
			return basics, err
		}
	}
	if basics.HeadlineOverride, err = optionalText(obj, "headline_override", path+".headline_override", maxDocumentLineLen, true); err != nil {
		return basics, err
	}
	if basics.SummaryOverride, err = optionalText(obj, "summary_override", path+".summary_override", maxEntryLongTextLen, false); err != nil {
		return basics, err
	}
	if v, present := obj["expected_contact"]; present {
		basics.ExpectedContact = new(ExpectedContact)
		if !strictObject(v, basics.ExpectedContact) {
			return basics, InvalidField(path+".expected_contact", nil, "must be the profile's contact fields")
		}
	}
	if v, present := obj["expected_introduction"]; present {
		var in struct {
			Headline *string `json:"headline"`
			Summary  string  `json:"summary"`
		}
		if !strictObject(v, &in) || in.Headline == nil {
			return basics, InvalidField(path+".expected_introduction", nil, "must be a headline and an optional summary")
		}
		basics.ExpectedIntroduction = &ExpectedIntroduction{Headline: *in.Headline, Summary: in.Summary}
	}
	return basics, nil
}

func parseDraftSection(path string, v any, seenSections, seenEntries map[string]bool) (BrowserDraftSection, error) {
	var section BrowserDraftSection
	obj, ok := v.(map[string]any)
	if !ok {
		return section, InvalidField(path, nil, "must be an object")
	}
	err := knownKeys(obj, path, "section_id", "refresh_title", "expected_section_title", "title_override", "entries")
	if err != nil {
		return section, err
	}
	if section.SectionID, err = uniqueID(path+".section_id", obj["section_id"], seenSections); err != nil {
		return section, err
	}
	if section.RefreshTitle, err = requiredBool(obj, "refresh_title", path); err != nil {
		return section, err
	}
	if v, present := obj["expected_section_title"]; present {
		title, ok := v.(string)
		if !ok {
			return section, InvalidField(path+".expected_section_title", nil, "must be text")
		}
		section.ExpectedSectionTitle = &title
	}
	if section.TitleOverride, err = titleOverride(obj, path); err != nil {
		return section, err
	}
	entries, err := requiredList(obj, "entries", path+".entries", maxResumeEntries)
	if err != nil {
		return section, err
	}
	for j, e := range entries {
		entry, err := parseDraftEntry(fmt.Sprintf("%s.entries[%d]", path, j), e, seenEntries)
		if err != nil {
			return section, err
		}
		section.Entries = append(section.Entries, entry)
	}
	return section, nil
}

func parseDraftEntry(path string, v any, seenEntries map[string]bool) (BrowserDraftEntry, error) {
	var entry BrowserDraftEntry
	obj, ok := v.(map[string]any)
	if !ok {
		return entry, InvalidField(path, nil, "must be an object")
	}
	err := knownKeys(obj, path, "entry_id", "refresh", "expected_entry", "highlight_ids",
		"display_style", "is_featured", "field_overrides", "highlight_overrides")
	if err != nil {
		return entry, err
	}
	highlights, _ := obj["highlight_overrides"].([]any)
	for k, h := range highlights {
		if highlight, ok := h.(map[string]any); ok {
			if err := knownKeys(highlight, fmt.Sprintf("%s.highlight_overrides[%d]", path, k), "id", "text"); err != nil {
				return entry, err
			}
		}
	}
	if entry.EntrySelection, err = parseEntrySelection(path, obj, seenEntries); err != nil {
		return entry, err
	}
	if entry.Refresh, err = requiredBool(obj, "refresh", path); err != nil {
		return entry, err
	}
	if v, present := obj["expected_entry"]; present {
		var in struct {
			DisplayStyle *string        `json:"display_style"`
			IsFeatured   *bool          `json:"is_featured"`
			Data         map[string]any `json:"data"`
		}
		if !strictObject(v, &in) || in.DisplayStyle == nil || in.IsFeatured == nil || in.Data == nil {
			return entry, InvalidField(path+".expected_entry", nil, "must have display_style, is_featured and data")
		}
		entry.Expected = &ExpectedEntry{DisplayStyle: *in.DisplayStyle, IsFeatured: *in.IsFeatured, Data: in.Data}
	}
	return entry, nil
}

func knownKeys(obj map[string]any, path string, allowed ...string) error {
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		if !slices.Contains(allowed, key) {
			return InvalidField(path+"."+cmp.Or(key, `""`), nil, "Unknown field")
		}
	}
	return nil
}

func requiredBool(obj map[string]any, key, path string) (bool, error) {
	b, ok := obj[key].(bool)
	if !ok {
		return false, InvalidField(path+"."+key, nil, "must be true or false")
	}
	return b, nil
}

// strictObject decodes a decoded JSON object into out, refusing unknown keys, wrong types and
// numbers that have no canonical form to compare with the profile.
func strictObject(v any, out any) bool {
	if _, ok := v.(map[string]any); !ok {
		return false
	}
	raw, err := canonicalJSON(v)
	if err != nil {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	return dec.Decode(out) == nil
}

type baseEntry struct {
	ContentEntry
	entryType EntryType
}

// baseIndex finds the units of the revision a draft carries text from. It is empty on create.
type baseIndex struct {
	sections map[string]ContentSection
	entries  map[string]baseEntry
}

func indexBase(base *ResumeContent) baseIndex {
	index := baseIndex{sections: map[string]ContentSection{}, entries: map[string]baseEntry{}}
	if base == nil {
		return index
	}
	for _, s := range base.Sections {
		index.sections[strings.ToLower(s.SectionID)] = s
		for _, e := range s.Entries {
			index.entries[strings.ToLower(e.EntryID)] = baseEntry{e, s.EntryType}
		}
	}
	return index
}

// checkRefreshRules requires a unit to be refreshed whenever the base cannot supply it, and every
// refreshed unit to say what the editor loaded (rest-routes.md section 10.3).
func checkRefreshRules(draft BrowserDraftContent, base *ResumeContent, index baseIndex) error {
	const mustRefresh, missing = "must be true", "is required"
	b := draft.Basics
	var header ContentBasics
	if base != nil {
		header = base.Basics
	}
	overrides := cmp.Or(header.Overrides, &BasicsText{})
	introductionChanged := !strings.EqualFold(b.SummaryVariantID, header.SummaryVariantID) ||
		(overrides.Headline != nil && b.HeadlineOverride == nil) ||
		(overrides.Summary != nil && b.SummaryOverride == nil)
	switch {
	case !b.RefreshContact && base == nil:
		return InvalidField("content.basics.refresh_contact", nil, mustRefresh)
	case b.RefreshContact && b.ExpectedContact == nil:
		return InvalidField("content.basics.expected_contact", nil, missing)
	case !b.RefreshIntroduction && (base == nil || introductionChanged):
		return InvalidField("content.basics.refresh_introduction", nil, mustRefresh)
	case b.RefreshIntroduction && b.ExpectedIntroduction == nil:
		return InvalidField("content.basics.expected_introduction", nil, missing)
	}

	for i, s := range draft.Sections {
		path := fmt.Sprintf("content.sections[%d]", i)
		carried, inBase := index.sections[strings.ToLower(s.SectionID)]
		if !s.RefreshTitle && (!inBase || (carried.Overrides != nil && s.TitleOverride == "")) {
			return InvalidField(path+".refresh_title", nil, mustRefresh)
		}
		if s.RefreshTitle && s.ExpectedSectionTitle == nil {
			return InvalidField(path+".expected_section_title", nil, missing)
		}
		for j, e := range s.Entries {
			entryPath := fmt.Sprintf("%s.entries[%d]", path, j)
			carried, inBase := index.entries[strings.ToLower(e.EntryID)]
			if !e.Refresh && (!inBase || needsRefresh(carried.ContentEntry, e.EntrySelection)) {
				return InvalidField(entryPath+".refresh", nil, mustRefresh)
			}
			if e.Refresh && e.Expected == nil {
				return InvalidField(entryPath+".expected_entry", nil, missing)
			}
		}
	}
	return nil
}

// needsRefresh reports whether a carried entry adds a highlight or clears an override. Leaving an
// overridden highlight off the resume clears nothing, because no live text is needed.
func needsRefresh(carried ContentEntry, e EntrySelection) bool {
	held := highlightSet(carried.Data)
	if slices.ContainsFunc(e.HighlightIDs, func(id string) bool { return !held[strings.ToLower(id)] }) {
		return true
	}
	o := carried.Overrides
	if o == nil {
		return false
	}
	if (o.DisplayStyle != "" && e.DisplayStyle == "") || (o.IsFeatured != nil && e.IsFeatured == nil) {
		return true
	}
	for key := range o.Fields {
		if _, kept := e.FieldOverrides[key]; !kept {
			return true
		}
	}
	return slices.ContainsFunc(o.Highlights, func(was HighlightOverride) bool {
		selected := e.HighlightIDs == nil ||
			slices.ContainsFunc(e.HighlightIDs, func(id string) bool { return strings.EqualFold(id, was.ID) })
		return selected &&
			!slices.ContainsFunc(e.HighlightOverrides, func(h HighlightOverride) bool { return strings.EqualFold(h.ID, was.ID) })
	})
}

func highlightSet(data map[string]any) map[string]bool {
	list, _ := data["highlights"].([]any)
	out := make(map[string]bool, len(list))
	for _, h := range list {
		out[strings.ToLower(highlightID(h))] = true
	}
	return out
}

type liveProfileEntry struct {
	ProfileEntry
	deleted bool
}

// draftResolver gathers, for each unit of a draft, the pre-override values it freezes from: the
// base revision for a carried unit, the live profile for a new or refreshed one.
type draftResolver struct {
	profile Profile
	base    *ResumeContent
	index   baseIndex
	// Both maps include the member's soft-deleted rows, which conflict instead of being unknown.
	sections map[string]ProfileSection
	entries  map[string]liveProfileEntry

	source     Profile
	selection  ResumeSelection
	anyCarried bool

	missing   []Detail
	conflicts []Detail
	placement error
}

func newDraftResolver(profile Profile, base *ResumeContent) *draftResolver {
	r := &draftResolver{
		profile: profile, base: base, index: indexBase(base),
		sections: map[string]ProfileSection{}, entries: map[string]liveProfileEntry{},
	}
	for _, s := range profile.Sections {
		r.sections[strings.ToLower(s.ID)] = s
		for _, e := range s.Entries {
			r.entries[strings.ToLower(e.ID)] = liveProfileEntry{e, s.DeletedAt != nil || e.DeletedAt != nil}
		}
	}
	return r
}

// ResolveBrowserDraft freezes a draft against the base revision it was edited from (nil on create)
// and the member's profile, which must include their soft-deleted rows. anyCarried reports that
// some text came from the base, so the revision has no source_profile_revision_id
// (resume-content.v1 section 2.3).
func ResolveBrowserDraft(profile Profile, draft BrowserDraftContent, base *ResumeContent, doc ContentDocument) (ResumeContent, bool, error) {
	r := newDraftResolver(profile, base)
	if err := checkRefreshRules(draft, base, r.index); err != nil {
		return ResumeContent{}, false, err
	}

	basicsVersion, err := r.resolveBasics(draft.Basics)
	if err != nil {
		return ResumeContent{}, false, err
	}
	sectionVersions := make([]*int, len(draft.Sections))
	for i, s := range draft.Sections {
		if sectionVersions[i], err = r.resolveSection(i, s); err != nil {
			return ResumeContent{}, false, err
		}
	}

	switch {
	case len(r.missing) > 0:
		return ResumeContent{}, false, fmt.Errorf("resolving the draft: %w %w", ErrNotFound,
			&Error{Code: "not_found", Message: "Some IDs were not found", Details: r.missing})
	case r.placement != nil:
		return ResumeContent{}, false, r.placement
	case len(r.conflicts) > 0:
		return ResumeContent{}, false, fmt.Errorf("resolving the draft: %w %w", ErrConflict,
			&Error{Code: "conflict", Message: "Your profile changed since the editor loaded it", Details: r.conflicts})
	}

	content, err := FreezeResume(r.source, r.selection, doc)
	if err != nil {
		return ResumeContent{}, false, err
	}
	// FreezeResume stamps the versions of the profile it is given; carried units keep their own.
	content.Basics.BasicsVersion = basicsVersion
	for i := range content.Sections {
		content.Sections[i].SectionVersion = sectionVersions[i]
	}
	return content, r.anyCarried, nil
}

func (r *draftResolver) miss(field, id string) {
	r.missing = append(r.missing, Detail{Field: field, Message: id + " not found"})
}

func (r *draftResolver) conflict(field, message string) {
	r.conflicts = append(r.conflicts, Detail{Field: field, Message: message})
}

func (r *draftResolver) misplaced(path, message string) {
	if r.placement == nil {
		r.placement = InvalidField(path+".entry_id", nil, "%s", message)
	}
}

// resolveBasics sets the source header and returns the basics_version to freeze.
func (r *draftResolver) resolveBasics(d BrowserDraftBasics) (*int, error) {
	r.selection.HeadlineOverride, r.selection.SummaryOverride = d.HeadlineOverride, d.SummaryOverride
	var version *int
	if d.RefreshContact {
		live := r.profile.Basics
		same, err := sameContact(*d.ExpectedContact, live)
		if err != nil {
			return nil, err
		}
		if !same {
			r.conflict("content.basics.contact", "profile contact details changed since you loaded them")
		}
		r.source.Basics = ProfileBasics{
			Name: live.Name, Email: live.Email, Phone: live.Phone, Location: live.Location,
			Links: live.Links, Custom: live.Custom,
		}
		version = new(live.Version)
	} else {
		r.anyCarried = true
		b := r.base.Basics
		r.source.Basics = ProfileBasics{
			Name: b.Name, Email: b.Email, Phone: b.Phone, Location: b.Location, Links: b.Links, Custom: b.Custom,
		}
		version = b.BasicsVersion
	}
	r.resolveIntroduction(d)
	return version, nil
}

func (r *draftResolver) resolveIntroduction(d BrowserDraftBasics) {
	var id, headline, summary string
	if d.RefreshIntroduction {
		headline = r.profile.Basics.Title
		if d.SummaryVariantID != "" {
			i := slices.IndexFunc(r.profile.Basics.SummaryVariants,
				func(v SummaryVariant) bool { return strings.EqualFold(v.ID, d.SummaryVariantID) })
			switch {
			case i >= 0:
				v := r.profile.Basics.SummaryVariants[i]
				id, headline, summary = v.ID, cmp.Or(v.Headline, headline), v.Summary
			case r.base != nil && strings.EqualFold(r.base.Basics.SummaryVariantID, d.SummaryVariantID):
				r.conflict("content.basics.introduction", "profile introduction changed since you loaded it")
				return
			default:
				r.miss("content.basics.summary_variant_id", d.SummaryVariantID)
				return
			}
		}
		if (*d.ExpectedIntroduction != ExpectedIntroduction{Headline: headline, Summary: summary}) {
			r.conflict("content.basics.introduction", "profile introduction changed since you loaded it")
		}
	} else {
		r.anyCarried = true
		b := r.base.Basics
		was := cmp.Or(b.Source, &BasicsText{})
		id, headline, summary = b.SummaryVariantID, b.Headline, b.Summary
		if was.Headline != nil {
			headline = *was.Headline
		}
		if was.Summary != nil {
			summary = *was.Summary
		}
	}
	r.source.Basics.Title = headline
	if id != "" {
		r.source.Basics.SummaryVariants = []SummaryVariant{{ID: id, Headline: headline, Summary: summary}}
		r.selection.SummaryVariantID = id
	}
}

// resolveSection adds one section and its entries and returns the section_version to freeze.
func (r *draftResolver) resolveSection(i int, d BrowserDraftSection) (*int, error) {
	path := fmt.Sprintf("content.sections[%d]", i)
	carried, inBase := r.index.sections[strings.ToLower(d.SectionID)]
	source := ProfileSection{ID: carried.SectionID, Slug: carried.Slug, EntryType: carried.EntryType}
	var version *int
	if d.RefreshTitle {
		live, ok := r.sections[strings.ToLower(d.SectionID)]
		switch {
		case !ok && !inBase:
			r.miss(path+".section_id", d.SectionID)
		case !ok || live.DeletedAt != nil || live.Title != *d.ExpectedSectionTitle:
			r.conflict(path+".title", "profile section changed since you loaded it")
		}
		if ok {
			if !inBase {
				source = ProfileSection{ID: live.ID, Slug: live.Slug, EntryType: live.EntryType}
			}
			source.Title, version = live.Title, new(live.Version)
		}
	} else {
		r.anyCarried = true
		source.Title, version = carried.Title, carried.SectionVersion
		if carried.Source != nil {
			source.Title = carried.Source.Title
		}
	}

	selection := SectionSelection{SectionID: d.SectionID, TitleOverride: d.TitleOverride}
	for j, e := range d.Entries {
		entryPath := fmt.Sprintf("%s.entries[%d]", path, j)
		entry, chosen, err := r.resolveEntry(entryPath, d.SectionID, source.EntryType, e)
		if err != nil {
			return nil, err
		}
		// FreezeResume requires the entry to sit in the section that selects it.
		entry.SectionID = d.SectionID
		source.Entries = append(source.Entries, entry)
		selection.Entries = append(selection.Entries, chosen)
	}
	r.source.Sections = append(r.source.Sections, source)
	r.selection.Sections = append(r.selection.Sections, selection)
	return version, nil
}

// resolveEntry returns an entry's source values and the selection to freeze them with. sectionType
// is "" when the section is unknown.
func (r *draftResolver) resolveEntry(path, sectionID string, sectionType EntryType, d BrowserDraftEntry) (ProfileEntry, EntrySelection, error) {
	key := strings.ToLower(d.EntryID)
	carried, inBase := r.index.entries[key]
	if inBase && sectionType != "" && carried.entryType != sectionType {
		r.misplaced(path, "must stay in a section of the same type")
	}
	if !d.Refresh {
		r.anyCarried = true
		return carriedSource(carried), d.EntrySelection, nil
	}

	live, ok := r.entries[key]
	if !ok && !inBase {
		r.miss(path+".entry_id", d.EntryID)
		return ProfileEntry{}, d.EntrySelection, nil
	}
	if ok && !inBase && !strings.EqualFold(live.SectionID, sectionID) {
		r.misplaced(path, "is not in this section")
	}
	const changed = "profile entry changed since you loaded it"
	if !ok || live.deleted {
		r.conflict(path, changed)
		return ProfileEntry{}, d.EntrySelection, nil
	}
	same, err := sameEntry(*d.Expected, live.ProfileEntry)
	if err != nil {
		return ProfileEntry{}, d.EntrySelection, err
	}
	if !same {
		r.conflict(path, changed)
	}
	chosen, err := r.dropDeletedHighlights(path, live.ProfileEntry, highlightSet(carried.Data), d.EntrySelection)
	return live.ProfileEntry, chosen, err
}

// dropDeletedHighlights removes the carried highlights the live entry no longer has, and reports
// selected IDs that were never there.
func (r *draftResolver) dropDeletedHighlights(path string, live ProfileEntry, carried map[string]bool, e EntrySelection) (EntrySelection, error) {
	if !hasHighlightsField(live.EntryType) {
		return e, nil
	}
	current := highlightSet(live.Data)
	dropped := func(id string) bool { return carried[strings.ToLower(id)] && !current[strings.ToLower(id)] }
	if e.HighlightIDs != nil {
		kept := []string{}
		for k, id := range e.HighlightIDs {
			switch {
			case current[strings.ToLower(id)]:
				kept = append(kept, id)
			case !dropped(id):
				r.miss(fmt.Sprintf("%s.highlight_ids[%d]", path, k), id)
			}
		}
		e.HighlightIDs = kept
	}
	if e.HighlightOverrides != nil {
		e.HighlightOverrides = slices.DeleteFunc(slices.Clone(e.HighlightOverrides),
			func(h HighlightOverride) bool { return dropped(h.ID) })
	}
	return e, nil
}

// carriedSource rebuilds an entry's pre-override values from the base revision.
func carriedSource(carried baseEntry) ProfileEntry {
	out := ProfileEntry{
		ID: carried.EntryID, EntryType: carried.entryType, Version: carried.EntryVersion,
		DisplayStyle: carried.DisplayStyle, IsFeatured: carried.IsFeatured, Data: maps.Clone(carried.Data),
	}
	was := carried.Source
	if was == nil {
		return out
	}
	out.DisplayStyle = cmp.Or(was.DisplayStyle, out.DisplayStyle)
	if was.IsFeatured != nil {
		out.IsFeatured = *was.IsFeatured
	}
	for key, value := range was.Fields {
		if value == "" {
			delete(out.Data, key)
		} else {
			out.Data[key] = value
		}
	}
	if len(was.Highlights) > 0 {
		list, _ := out.Data["highlights"].([]any)
		list = slices.Clone(list)
		for _, h := range was.Highlights {
			i := slices.IndexFunc(list, func(item any) bool { return strings.EqualFold(highlightID(item), h.ID) })
			list[i] = map[string]any{"id": h.ID, "text": h.Text}
		}
		out.Data["highlights"] = list
	}
	return out
}

func sameContact(expected ExpectedContact, live ProfileBasics) (bool, error) {
	contact := func(c ExpectedContact) ExpectedContact {
		if c.Links == nil {
			c.Links = []Link{}
		}
		if c.Custom == nil {
			c.Custom = map[string]any{}
		}
		return c
	}
	return sameCanonical(contact(expected), contact(ExpectedContact{
		Name: live.Name, Email: live.Email, Phone: live.Phone, Location: live.Location,
		Links: live.Links, Custom: live.Custom,
	}))
}

func sameEntry(expected ExpectedEntry, live ProfileEntry) (bool, error) {
	return sameCanonical(expected, ExpectedEntry{DisplayStyle: live.DisplayStyle, IsFeatured: live.IsFeatured, Data: live.Data})
}

func sameCanonical(a, b any) (bool, error) {
	left, err := canonicalJSON(a)
	if err != nil {
		return false, fmt.Errorf("comparing with the profile: %w", err)
	}
	right, err := canonicalJSON(b)
	if err != nil {
		return false, fmt.Errorf("comparing with the profile: %w", err)
	}
	return bytes.Equal(left, right), nil
}
