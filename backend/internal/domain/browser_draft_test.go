package domain_test

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	sectionWork      = "01960a3e-8000-7a00-8000-000000000101"
	sectionEducation = "01960a3e-8000-7a00-8000-000000000102"
	entryRobotics    = "01960a3e-9000-7b00-8000-000000000201"
	entryAnalytics   = "01960a3e-9000-7b00-8000-000000000203"
	variantPlain     = "01960a3e-b000-7d00-8000-000000000401"
	variantPlatform  = "01960a3e-b000-7d00-8000-000000000402"
	hl4              = "01960a3e-a000-7c00-8000-000000000304"
	unknownID        = "01960a3e-9000-7b00-8000-0000000009ff"
)

// The entries of the create fixture, by position.
const (
	work      = 0
	skills    = 1
	robotics  = 0
	analytics = 1
)

var browserMeta = domain.ContentDocument{Title: "Acme Corp - Senior Data Engineer", Company: "Acme Corp", Role: "Senior Data Engineer"}

func storedContent(t *testing.T, name string) *domain.ResumeContent {
	t.Helper()
	var c domain.ResumeContent
	if err := json.Unmarshal(fixture(t, "resume-content.v1/"+name+".json"), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

// carried builds the draft that changes nothing about base.
func carried(base *domain.ResumeContent) domain.BrowserDraftContent {
	d := domain.BrowserDraftContent{Basics: domain.BrowserDraftBasics{SummaryVariantID: base.Basics.SummaryVariantID}}
	if o := base.Basics.Overrides; o != nil {
		d.Basics.HeadlineOverride, d.Basics.SummaryOverride = o.Headline, o.Summary
	}
	for _, s := range base.Sections {
		section := domain.BrowserDraftSection{SectionID: s.SectionID}
		if s.Overrides != nil {
			section.TitleOverride = s.Overrides.Title
		}
		for _, e := range s.Entries {
			entry := domain.BrowserDraftEntry{EntrySelection: domain.EntrySelection{EntryID: e.EntryID}}
			if o := e.Overrides; o != nil {
				entry.DisplayStyle, entry.IsFeatured = o.DisplayStyle, o.IsFeatured
				entry.FieldOverrides, entry.HighlightOverrides = o.Fields, o.Highlights
			}
			section.Entries = append(section.Entries, entry)
		}
		d.Sections = append(d.Sections, section)
	}
	return d
}

func liveEntry(t *testing.T, p domain.Profile, id string) *domain.ProfileEntry {
	t.Helper()
	for i := range p.Sections {
		for j := range p.Sections[i].Entries {
			if p.Sections[i].Entries[j].ID == id {
				return &p.Sections[i].Entries[j]
			}
		}
	}
	t.Fatalf("no entry %s", id)
	return nil
}

func liveSection(t *testing.T, p domain.Profile, id string) *domain.ProfileSection {
	t.Helper()
	for i := range p.Sections {
		if p.Sections[i].ID == id {
			return &p.Sections[i]
		}
	}
	t.Fatalf("no section %s", id)
	return nil
}

// The expect helpers return what an editor that had just loaded p would send.
func expectContact(p domain.Profile) *domain.ExpectedContact {
	b := p.Basics
	return &domain.ExpectedContact{Name: b.Name, Email: b.Email, Phone: b.Phone, Location: b.Location, Links: b.Links, Custom: b.Custom}
}

func expectIntroduction(p domain.Profile, variantID string) *domain.ExpectedIntroduction {
	out := &domain.ExpectedIntroduction{Headline: p.Basics.Title}
	for _, v := range p.Basics.SummaryVariants {
		if v.ID == variantID {
			out.Summary = v.Summary
			if v.Headline != "" {
				out.Headline = v.Headline
			}
		}
	}
	return out
}

func expectEntry(t *testing.T, p domain.Profile, id string) *domain.ExpectedEntry {
	t.Helper()
	e := liveEntry(t, p, id)
	return &domain.ExpectedEntry{DisplayStyle: e.DisplayStyle, IsFeatured: e.IsFeatured, Data: e.Data}
}

func refreshEntry(t *testing.T, p domain.Profile, d *domain.BrowserDraftContent, section, entry int) {
	t.Helper()
	e := &d.Sections[section].Entries[entry]
	e.Refresh, e.Expected = true, expectEntry(t, p, e.EntryID)
}

func refreshAll(t *testing.T, p domain.Profile, d *domain.BrowserDraftContent) {
	t.Helper()
	d.Basics.RefreshContact, d.Basics.ExpectedContact = true, expectContact(p)
	d.Basics.RefreshIntroduction, d.Basics.ExpectedIntroduction = true, expectIntroduction(p, d.Basics.SummaryVariantID)
	for i := range d.Sections {
		d.Sections[i].RefreshTitle = true
		d.Sections[i].ExpectedSectionTitle = new(liveSection(t, p, d.Sections[i].SectionID).Title)
		for j := range d.Sections[i].Entries {
			refreshEntry(t, p, d, i, j)
		}
	}
}

// editedProfile changes entry 0201 after the create fixture was saved.
func editedProfile(t *testing.T) domain.Profile {
	t.Helper()
	p := fixtureProfile(t)
	e := liveEntry(t, p, entryRobotics)
	e.Data["position"] = "Staff Data Engineer"
	e.Data["highlights"].([]any)[0].(map[string]any)["text"] = "Cut nightly batch time to 10 minutes."
	e.Version = 8
	return p
}

func canonical(t *testing.T, c domain.ResumeContent) string {
	t.Helper()
	raw, err := c.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func resolve(t *testing.T, p domain.Profile, d domain.BrowserDraftContent, base *domain.ResumeContent) (domain.ResumeContent, bool) {
	t.Helper()
	content, anyCarried, err := domain.ResolveBrowserDraft(p, d, base, browserMeta)
	if err != nil {
		var coded *domain.Error
		if errors.As(err, &coded) {
			t.Fatalf("%v %+v", err, coded.Details)
		}
		t.Fatal(err)
	}
	return content, anyCarried
}

func resolveFails(t *testing.T, p domain.Profile, d domain.BrowserDraftContent, base *domain.ResumeContent,
	sentinel error, fields ...string) {
	t.Helper()
	_, _, err := domain.ResolveBrowserDraft(p, d, base, browserMeta)
	if !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want %v", err, sentinel)
	}
	var got []string
	for _, detail := range domainError(t, err).Details {
		got = append(got, detail.Field)
	}
	if !slices.Equal(got, fields) {
		t.Errorf("fields = %q, want %q", got, fields)
	}
}

func parsedDraft(t *testing.T, name string) domain.BrowserDraftContent {
	t.Helper()
	var request struct {
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(fixture(t, "browser_documents/"+name+".request.json"), &request); err != nil {
		t.Fatal(err)
	}
	draft, err := domain.ParseBrowserDraft(request.Content)
	if err != nil {
		t.Fatal(err)
	}
	return draft
}

func TestResolveBrowserDraftReorderOnlyKeepsCarriedTextByteForByte(t *testing.T) {
	base := storedContent(t, "create")
	before := canonical(t, *base)

	content, anyCarried := resolve(t, editedProfile(t), parsedDraft(t, "reorder-only"), base)

	want := jsontext.Value(fixture(t, "browser_documents/reorder-only.content.json"))
	if err := want.Canonicalize(); err != nil {
		t.Fatal(err)
	}
	if got := canonical(t, content); got != string(want) {
		t.Errorf("content = %s\nwant %s", got, want)
	}
	if !anyCarried {
		t.Error("anyCarried = false")
	}
	if canonical(t, *base) != before {
		t.Error("resolving changed the base content")
	}
}

func TestResolveBrowserDraftCarriesOverriddenContentAfterSourcesAreDeleted(t *testing.T) {
	base := storedContent(t, "override")
	p := fixtureProfile(t)
	for i := range p.Sections {
		p.Sections[i].DeletedAt = new(time.Now())
	}
	p.Basics = domain.ProfileBasics{Version: 9}

	content, anyCarried := resolve(t, p, carried(base), base)

	want := *base
	want.Document = browserMeta
	if got := canonical(t, content); got != canonical(t, want) {
		t.Errorf("content = %s\nwant %s", got, canonical(t, want))
	}
	if !anyCarried {
		t.Error("anyCarried = false")
	}
}

func TestResolveBrowserDraftCreateMatchesFreezeResume(t *testing.T) {
	p := fixtureProfile(t)
	sel := selection(t, fixture(t, "save_resume/override.json"))
	want, err := domain.FreezeResume(p, sel, browserMeta)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.BrowserDraftContent{Basics: domain.BrowserDraftBasics{
		SummaryVariantID: sel.SummaryVariantID, HeadlineOverride: sel.HeadlineOverride, SummaryOverride: sel.SummaryOverride,
	}}
	for _, s := range sel.Sections {
		section := domain.BrowserDraftSection{SectionID: s.SectionID, TitleOverride: s.TitleOverride}
		for _, e := range s.Entries {
			section.Entries = append(section.Entries, domain.BrowserDraftEntry{EntrySelection: e})
		}
		d.Sections = append(d.Sections, section)
	}
	refreshAll(t, p, &d)

	content, anyCarried := resolve(t, p, d, nil)

	if got := canonical(t, content); got != canonical(t, want) {
		t.Errorf("content = %s\nwant %s", got, canonical(t, want))
	}
	if anyCarried {
		t.Error("anyCarried = true")
	}
}

func TestResolveBrowserDraftRefreshTakesLiveTextAndKeepsOverrides(t *testing.T) {
	base := storedContent(t, "override")
	p := editedProfile(t)
	p.Basics.Phone = "+1 555 0199"
	p.Basics.Version = 4
	p.Basics.SummaryVariants[1].Summary = "New live summary."
	liveSection(t, p, sectionWork).Title = "Employment"
	liveSection(t, p, sectionWork).Version = 2
	d := carried(base)
	refreshAll(t, p, &d)

	content, anyCarried := resolve(t, p, d, base)

	if anyCarried {
		t.Error("anyCarried = true")
	}
	b := content.Basics
	if b.Phone != "+1 555 0199" || *b.BasicsVersion != 4 {
		t.Errorf("contact = %+v", b)
	}
	section := content.Sections[work]
	if *section.SectionVersion != 2 || section.Source == nil || section.Source.Title != "Employment" || section.Title != base.Sections[work].Title {
		t.Errorf("section = %+v source %+v", section, section.Source)
	}
	entry := section.Entries[0]
	if entry.EntryVersion != 8 || entry.Source.Fields["position"] != "Staff Data Engineer" ||
		entry.Data["position"] != base.Sections[work].Entries[0].Data["position"] {
		t.Errorf("entry = %+v source %+v", entry, entry.Source)
	}
}

func TestResolveBrowserDraftRefreshesOneUnitAtATime(t *testing.T) {
	base := storedContent(t, "create")
	p := editedProfile(t)
	d := carried(base)
	refreshEntry(t, p, &d, work, robotics)

	content, anyCarried := resolve(t, p, d, base)

	if !anyCarried {
		t.Error("anyCarried = false")
	}
	got := content.Sections[work].Entries[robotics]
	if got.EntryVersion != 8 || got.Data["position"] != "Staff Data Engineer" {
		t.Errorf("entry = %+v", got)
	}
	// Omitting highlight_ids on a refresh takes every live highlight, as save_resume does.
	if n := len(got.Data["highlights"].([]any)); n != 3 {
		t.Errorf("highlights = %d, want 3", n)
	}
	if !reflect.DeepEqual(content.Sections[work].Entries[analytics], base.Sections[work].Entries[analytics]) {
		t.Error("an unrefreshed entry changed")
	}
}

func TestResolveBrowserDraftCarriedHighlightSelection(t *testing.T) {
	base := storedContent(t, "create")
	ids := func(d func(*domain.BrowserDraftEntry)) []any {
		t.Helper()
		draft := carried(base)
		d(&draft.Sections[work].Entries[robotics])
		content, _ := resolve(t, editedProfile(t), draft, base)
		list, _ := content.Sections[work].Entries[robotics].Data["highlights"].([]any)
		var out []any
		for _, h := range list {
			out = append(out, h.(map[string]any)["id"])
		}
		return out
	}

	if got := ids(func(*domain.BrowserDraftEntry) {}); !reflect.DeepEqual(got, []any{hl3, hl1}) {
		t.Errorf("omitted = %v", got)
	}
	if got := ids(func(e *domain.BrowserDraftEntry) { e.HighlightIDs = []string{hl1, hl3} }); !reflect.DeepEqual(got, []any{hl1, hl3}) {
		t.Errorf("reordered = %v", got)
	}
	if got := ids(func(e *domain.BrowserDraftEntry) { e.HighlightIDs = []string{} }); got != nil {
		t.Errorf("none = %v", got)
	}
}

func TestResolveBrowserDraftDropsDeletedHighlightsOnRefresh(t *testing.T) {
	base := storedContent(t, "override")
	p := fixtureProfile(t)
	e := liveEntry(t, p, entryRobotics)
	list := e.Data["highlights"].([]any)
	e.Data["highlights"] = list[1:] // highlight 301, overridden in the base, is gone

	d := carried(base)
	refreshEntry(t, p, &d, work, robotics)
	d.Sections[work].Entries[robotics].HighlightIDs = []string{hl1, hl3}

	content, _ := resolve(t, p, d, base)

	got := content.Sections[work].Entries[robotics]
	highlights := got.Data["highlights"].([]any)
	if len(highlights) != 1 || highlights[0].(map[string]any)["id"] != hl3 {
		t.Errorf("highlights = %v", highlights)
	}
	if got.Overrides != nil && len(got.Overrides.Highlights) != 0 {
		t.Errorf("overrides = %+v", got.Overrides)
	}

	d.Sections[work].Entries[robotics].HighlightIDs = nil
	content, _ = resolve(t, p, d, base)
	if n := len(content.Sections[work].Entries[robotics].Data["highlights"].([]any)); n != 2 {
		t.Errorf("omitted selection = %d highlights, want 2", n)
	}
}

func TestResolveBrowserDraftProfileReorderDoesNotConflict(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	d := carried(base)
	refreshEntry(t, p, &d, work, analytics)
	e := liveEntry(t, p, entryAnalytics)
	e.Version, e.SortOrder = 3, 0

	content, _ := resolve(t, p, d, base)

	if got := content.Sections[work].Entries[analytics].EntryVersion; got != 3 {
		t.Errorf("entry_version = %d, want 3", got)
	}
}

// An entry moved to another section of the same type refreshes where the resume holds it.
func TestResolveBrowserDraftRefreshesAMovedEntryInPlace(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	liveEntry(t, p, entryAnalytics).SectionID = "01960a3e-8000-7a00-8000-0000000001ff"
	d := carried(base)
	refreshEntry(t, p, &d, work, analytics)

	content, _ := resolve(t, p, d, base)

	if got := content.Sections[work].Entries[analytics].EntryID; got != entryAnalytics {
		t.Errorf("entry = %s", got)
	}
}

func TestResolveBrowserDraftCollectsEverySourceConflict(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	d := carried(base)
	refreshAll(t, p, &d)

	p.Basics.Email = "new@example.com"
	p.Basics.SummaryVariants[1].Summary = "Changed."
	liveSection(t, p, sectionWork).Title = "Employment"
	liveEntry(t, p, entryAnalytics).Data = map[string]any{"name": "Changed"}
	liveSection(t, p, sectionSkills).DeletedAt = new(time.Now())

	resolveFails(t, p, d, base, domain.ErrConflict,
		"content.basics.contact", "content.basics.introduction", "content.sections[0].title",
		"content.sections[0].entries[1]", "content.sections[1].title", "content.sections[1].entries[0]")
}

func TestResolveBrowserDraftConflictsMatchTheContractExample(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	d := carried(base)
	d.Basics.RefreshContact, d.Basics.ExpectedContact = true, expectContact(p)
	refreshEntry(t, p, &d, work, analytics)
	p.Basics.Phone = ""
	liveEntry(t, p, entryAnalytics).DeletedAt = new(time.Now())

	_, _, err := domain.ResolveBrowserDraft(p, d, base, browserMeta)

	var want struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details []domain.Detail `json:"details"`
	}
	if err := json.Unmarshal(fixture(t, "browser_documents/source-conflict.error.json"), &want); err != nil {
		t.Fatal(err)
	}
	got := domainError(t, err)
	if got.Code != want.Code || got.Message != want.Message || !reflect.DeepEqual(got.Details, want.Details) {
		t.Errorf("error = %+v, want %+v", got, want)
	}
}

func TestResolveBrowserDraftConflictsOnRemovedSourcesProvenByTheBase(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	d := carried(base)
	refreshAll(t, p, &d)
	p.Basics.SummaryVariants = p.Basics.SummaryVariants[:1]
	p.Sections = nil

	resolveFails(t, p, d, base, domain.ErrConflict,
		"content.basics.introduction", "content.sections[0].title", "content.sections[0].entries[0]",
		"content.sections[0].entries[1]", "content.sections[1].title", "content.sections[1].entries[0]")
}

func TestResolveBrowserDraftExpectedCustomFieldsCompareCanonically(t *testing.T) {
	p := fixtureProfile(t)
	p.Basics.Custom = map[string]any{"rank": json.Number("1.0")}
	d := domain.BrowserDraftContent{}
	refreshAll(t, p, &d)
	d.Basics.ExpectedContact.Custom = map[string]any{"rank": float64(1)}
	d.Basics.ExpectedContact.Links = nil
	p.Basics.Links = []domain.Link{}

	resolve(t, p, d, nil)
}

func TestResolveBrowserDraftUnknownIDs(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	d := carried(base)
	d.Basics.SummaryVariantID = unknownID
	d.Basics.RefreshIntroduction, d.Basics.ExpectedIntroduction = true, &domain.ExpectedIntroduction{}
	d.Sections[work].Entries[analytics].HighlightIDs = []string{hl4, unknownID}
	refreshEntry(t, p, &d, work, analytics)
	stray := domain.BrowserDraftEntry{
		EntrySelection: domain.EntrySelection{EntryID: unknownID}, Refresh: true, Expected: &domain.ExpectedEntry{},
	}
	d.Sections = append(d.Sections, domain.BrowserDraftSection{
		SectionID: unknownID, RefreshTitle: true, ExpectedSectionTitle: new("x"), Entries: []domain.BrowserDraftEntry{stray},
	})
	// An unknown ID wins over a source conflict.
	d.Basics.RefreshContact, d.Basics.ExpectedContact = true, &domain.ExpectedContact{}

	resolveFails(t, p, d, base, domain.ErrNotFound,
		"content.basics.summary_variant_id", "content.sections[0].entries[1].highlight_ids[1]",
		"content.sections[2].section_id", "content.sections[2].entries[0].entry_id")
}

func TestResolveBrowserDraftPlacement(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)

	moved := carried(base)
	moved.Sections[skills].Entries = append(moved.Sections[skills].Entries, moved.Sections[work].Entries[analytics])
	moved.Sections[work].Entries = moved.Sections[work].Entries[:1]
	resolveFails(t, p, moved, base, domain.ErrInvalidInput, "content.sections[1].entries[1].entry_id")

	// The same rule applies when the target section is new to the resume.
	intoNew := carried(base)
	intoNew.Sections = append(intoNew.Sections, domain.BrowserDraftSection{
		SectionID: sectionEducation, RefreshTitle: true, ExpectedSectionTitle: new("Education"),
		Entries: []domain.BrowserDraftEntry{intoNew.Sections[work].Entries[analytics]},
	})
	intoNew.Sections[work].Entries = intoNew.Sections[work].Entries[:1]
	resolveFails(t, p, intoNew, base, domain.ErrInvalidInput, "content.sections[2].entries[0].entry_id")

	added := carried(base)
	added.Sections[work].Entries = added.Sections[work].Entries[:1]
	other := domain.BrowserDraftEntry{EntrySelection: domain.EntrySelection{EntryID: entryAnalytics}}
	empty := &domain.ResumeContent{Basics: base.Basics, Sections: []domain.ContentSection{base.Sections[work], base.Sections[skills]}}
	empty.Sections[work].Entries = empty.Sections[work].Entries[:1]
	added.Sections[skills].Entries = append(added.Sections[skills].Entries, other)
	refreshEntry(t, p, &added, skills, 1)
	resolveFails(t, p, added, empty, domain.ErrInvalidInput, "content.sections[1].entries[1].entry_id")
}

func TestResolveBrowserDraftRequiresRefreshFlagsAndExpectations(t *testing.T) {
	p := fixtureProfile(t)
	base := storedContent(t, "override")
	entry := func(d *domain.BrowserDraftContent) *domain.BrowserDraftEntry {
		return &d.Sections[work].Entries[robotics]
	}
	const (
		path  = "content.sections[0].entries[0]."
		intro = "content.basics.refresh_introduction"
	)
	tests := []struct {
		name  string
		edit  func(*domain.BrowserDraftContent)
		field string
	}{
		{"variant changed", func(d *domain.BrowserDraftContent) { d.Basics.SummaryVariantID = variantPlain }, intro},
		{"variant removed", func(d *domain.BrowserDraftContent) { d.Basics.SummaryVariantID = "" }, intro},
		{"headline override cleared", func(d *domain.BrowserDraftContent) { d.Basics.HeadlineOverride = nil }, intro},
		{"contact expectation", func(d *domain.BrowserDraftContent) { d.Basics.RefreshContact = true }, "content.basics.expected_contact"},
		{"introduction expectation", func(d *domain.BrowserDraftContent) { d.Basics.RefreshIntroduction = true },
			"content.basics.expected_introduction"},
		{"title override cleared", func(d *domain.BrowserDraftContent) { d.Sections[work].TitleOverride = "" },
			"content.sections[0].refresh_title"},
		{"title expectation", func(d *domain.BrowserDraftContent) { d.Sections[work].RefreshTitle = true },
			"content.sections[0].expected_section_title"},
		{"new section", func(d *domain.BrowserDraftContent) {
			d.Sections = append(d.Sections, domain.BrowserDraftSection{SectionID: sectionEducation})
		}, "content.sections[1].refresh_title"},
		{"new entry", func(d *domain.BrowserDraftContent) { entry(d).EntryID = unknownID }, path + "refresh"},
		{"new highlight", func(d *domain.BrowserDraftContent) { entry(d).HighlightIDs = []string{hl1, hl2} }, path + "refresh"},
		{"display style cleared", func(d *domain.BrowserDraftContent) { d.Sections[work].Entries[analytics].DisplayStyle = "" },
			"content.sections[0].entries[1].refresh"},
		{"field override cleared", func(d *domain.BrowserDraftContent) { entry(d).FieldOverrides = nil }, path + "refresh"},
		{"highlight override cleared", func(d *domain.BrowserDraftContent) { entry(d).HighlightOverrides = nil }, path + "refresh"},
		{"entry expectation", func(d *domain.BrowserDraftContent) { entry(d).Refresh = true }, path + "expected_entry"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := carried(base)
			tt.edit(&d)
			resolveFails(t, p, d, base, domain.ErrInvalidInput, tt.field)
		})
	}

	t.Run("featured cleared", func(t *testing.T) {
		featured := storedContent(t, "create")
		featured.Sections[skills].Entries[0].Overrides = &domain.EntryOverrides{IsFeatured: new(true)}
		featured.Sections[skills].Entries[0].Source = &domain.EntryOverrides{IsFeatured: new(false)}
		d := carried(featured)
		d.Sections[skills].Entries[0].IsFeatured = nil
		resolveFails(t, p, d, featured, domain.ErrInvalidInput, "content.sections[1].entries[0].refresh")
	})
	t.Run("summary override cleared", func(t *testing.T) {
		summarized := storedContent(t, "create")
		summarized.Basics.Overrides = &domain.BasicsText{Summary: new("x")}
		summarized.Basics.Source = &domain.BasicsText{Summary: new("y")}
		d := carried(summarized)
		d.Basics.SummaryOverride = nil
		resolveFails(t, p, d, summarized, domain.ErrInvalidInput, intro)
	})
	t.Run("create", func(t *testing.T) {
		d := domain.BrowserDraftContent{}
		resolveFails(t, p, d, nil, domain.ErrInvalidInput, "content.basics.refresh_contact")
		d.Basics.RefreshContact, d.Basics.ExpectedContact = true, expectContact(p)
		resolveFails(t, p, d, nil, domain.ErrInvalidInput, intro)
	})
}

// An override is checked against the carried values, without reading the deleted source.
func TestResolveBrowserDraftValidatesOverridesOnCarriedEntries(t *testing.T) {
	base := storedContent(t, "create")
	d := carried(base)
	d.Sections[work].Entries[analytics].FieldOverrides = map[string]string{"name": ""}

	resolveFails(t, domain.Profile{}, d, base, domain.ErrInvalidInput, "content.sections[0].entries[1].field_overrides.name")
}

func TestResolveBrowserDraftRejectsAnOverrideOfAnUnselectedHighlightOnRefresh(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	d := carried(base)
	refreshEntry(t, p, &d, work, robotics)
	d.Sections[work].Entries[robotics].HighlightIDs = []string{hl3}
	d.Sections[work].Entries[robotics].HighlightOverrides = []domain.HighlightOverride{{ID: hl1, Text: "x"}}

	resolveFails(t, p, d, base, domain.ErrInvalidInput, "content.sections[0].entries[0].highlight_overrides[0].id")
}

func TestParseBrowserDraftReadsEveryField(t *testing.T) {
	raw := `{
		"basics": {"refresh_contact": true, "refresh_introduction": true, "summary_variant_id": "` + variantPlatform + `",
			"headline_override": " H ", "summary_override": "",
			"expected_contact": {"name": "N", "email": "e", "phone": "p", "location": {"city": "C"},
				"links": [{"label": "L", "url": "U"}], "custom": {"n": 1}},
			"expected_introduction": {"headline": "H", "summary": "S"}},
		"sections": [{"section_id": "` + sectionWork + `", "refresh_title": true, "expected_section_title": "Work",
			"title_override": " T ", "entries": [{"entry_id": "` + entryRobotics + `", "refresh": true,
			"highlight_ids": ["` + hl1 + `"], "display_style": "compact", "is_featured": true,
			"field_overrides": {"position": "P"}, "highlight_overrides": [{"id": "` + hl1 + `", "text": "X"}],
			"expected_entry": {"display_style": "full", "is_featured": false, "data": {"name": "N"}}}]}]}`

	got, err := domain.ParseBrowserDraft([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}

	want := domain.BrowserDraftContent{
		Basics: domain.BrowserDraftBasics{
			RefreshContact: true, RefreshIntroduction: true, SummaryVariantID: variantPlatform,
			HeadlineOverride: new("H"), SummaryOverride: new(""),
			ExpectedContact: &domain.ExpectedContact{
				Name: "N", Email: "e", Phone: "p", Location: domain.Location{City: "C"},
				Links: []domain.Link{{Label: "L", URL: "U"}}, Custom: map[string]any{"n": json.Number("1")},
			},
			ExpectedIntroduction: &domain.ExpectedIntroduction{Headline: "H", Summary: "S"},
		},
		Sections: []domain.BrowserDraftSection{{
			SectionID: sectionWork, RefreshTitle: true, ExpectedSectionTitle: new("Work"), TitleOverride: "T",
			Entries: []domain.BrowserDraftEntry{{
				Refresh: true,
				EntrySelection: domain.EntrySelection{
					EntryID: entryRobotics, HighlightIDs: []string{hl1}, DisplayStyle: "compact", IsFeatured: new(true),
					FieldOverrides:     map[string]string{"position": "P"},
					HighlightOverrides: []domain.HighlightOverride{{ID: hl1, Text: "X"}},
				},
				Expected: &domain.ExpectedEntry{DisplayStyle: "full", Data: map[string]any{"name": "N"}},
			}},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("draft = %+v\nwant %+v", got, want)
	}
}

func TestParseBrowserDraftRejectsBadShapes(t *testing.T) {
	const (
		basics  = `"basics":{"refresh_contact":false,"refresh_introduction":false}`
		section = `"section_id":"` + sectionWork + `","refresh_title":false`
		entry   = `"entry_id":"` + entryRobotics + `","refresh":false`
	)
	withBasics := func(extra string) string {
		return `{"basics":{"refresh_contact":false,"refresh_introduction":false,` + extra + `},"sections":[]}`
	}
	withSections := func(list string) string { return `{` + basics + `,"sections":[` + list + `]}` }
	withSection := func(extra string) string { return withSections(`{` + section + `,"entries":[],` + extra + `}`) }
	withEntry := func(extra string) string {
		return withSections(`{` + section + `,"entries":[{` + entry + `,` + extra + `}]}`)
	}
	const e0 = "content.sections[0].entries[0]"
	tests := []struct{ name, raw, field string }{
		{"not JSON", `{`, "content"},
		{"not an object", `[]`, "content"},
		{"duplicate name", `{"sections":[],"sections":[]}`, "content"},
		{"unknown key", `{` + basics + `,"sections":[],"x":1}`, "content.x"},
		{"basics missing", `{"sections":[]}`, "content.basics"},
		{"basics type", `{"basics":1,"sections":[]}`, "content.basics"},
		{"unknown basics key", withBasics(`"x":1`), "content.basics.x"},
		{"refresh_contact missing", `{"basics":{"refresh_introduction":false},"sections":[]}`, "content.basics.refresh_contact"},
		{"refresh_introduction type", `{"basics":{"refresh_contact":false,"refresh_introduction":1},"sections":[]}`,
			"content.basics.refresh_introduction"},
		{"variant", withBasics(`"summary_variant_id":"x"`), "content.basics.summary_variant_id"},
		{"headline", withBasics(`"headline_override":1`), "content.basics.headline_override"},
		{"summary", withBasics(`"summary_override":1`), "content.basics.summary_override"},
		{"contact type", withBasics(`"expected_contact":1`), "content.basics.expected_contact"},
		{"contact key", withBasics(`"expected_contact":{"title":"x"}`), "content.basics.expected_contact"},
		{"introduction headline", withBasics(`"expected_introduction":{}`), "content.basics.expected_introduction"},
		{"sections missing", `{` + basics + `}`, "content.sections"},
		{"section type", withSections(`1`), "content.sections[0]"},
		{"unknown section key", withSection(`"x":1`), "content.sections[0].x"},
		{"section id", withSections(`{"refresh_title":false,"entries":[]}`), "content.sections[0].section_id"},
		{"section repeated", withSections(`{` + section + `,"entries":[]},{` + section + `,"entries":[]}`),
			"content.sections[1].section_id"},
		{"refresh_title", withSections(`{"section_id":"` + sectionWork + `","entries":[]}`), "content.sections[0].refresh_title"},
		{"expected title", withSection(`"expected_section_title":1`), "content.sections[0].expected_section_title"},
		{"title type", withSection(`"title_override":1`), "content.sections[0].title_override"},
		{"title empty", withSection(`"title_override":" "`), "content.sections[0].title_override"},
		{"entries missing", withSections(`{` + section + `}`), "content.sections[0].entries"},
		{"entry type", withSections(`{` + section + `,"entries":[1]}`), e0},
		{"unknown entry key", withEntry(`"x":1`), e0 + ".x"},
		{"unknown highlight key", withEntry(`"highlight_overrides":[{"id":"` + hl1 + `","text":"a","x":1}]`),
			e0 + ".highlight_overrides[0].x"},
		{"entry id", withSections(`{` + section + `,"entries":[{"refresh":false}]}`), e0 + ".entry_id"},
		{"refresh", withSections(`{` + section + `,"entries":[{"entry_id":"` + entryRobotics + `"}]}`), e0 + ".refresh"},
		{"expected entry type", withEntry(`"expected_entry":1`), e0 + ".expected_entry"},
		{"expected entry parts", withEntry(`"expected_entry":{"display_style":"full","data":{}}`), e0 + ".expected_entry"},
		{"expected entry key", withEntry(`"expected_entry":{"display_style":"full","is_featured":false,"data":{},"x":1}`),
			e0 + ".expected_entry"},
		{"too many sections", withSections(strings.Repeat(`1,`, 50) + `1`), "content.sections"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.ParseBrowserDraft([]byte(tt.raw))
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("error = %v", err)
			}
			if got := domainError(t, err).Details[0].Field; got != tt.field {
				t.Errorf("field = %q, want %q", got, tt.field)
			}
		})
	}
}

// Stored content is decoded without UseNumber, so carried custom numbers arrive as float64.
func TestResolveBrowserDraftCarriesCustomNumbers(t *testing.T) {
	base := storedContent(t, "create")
	base.Sections[work].Entries[robotics].Data["custom"] = map[string]any{"team_size": float64(5), "ratio": 0.5}
	d := carried(base)

	content, _ := resolve(t, domain.Profile{}, d, base)

	if got := canonical(t, content); !strings.Contains(got, `"custom":{"ratio":0.5,"team_size":5}`) {
		t.Errorf("content = %s", got)
	}
}

func TestParseBrowserDraftRejectsNumbersItCannotCompare(t *testing.T) {
	for field, raw := range map[string]string{
		"content.basics.expected_contact": `{"basics":{"refresh_contact":true,"refresh_introduction":false,` +
			`"expected_contact":{"custom":{"n":1e999}}},"sections":[]}`,
		"content.sections[0].entries[0].expected_entry": `{"basics":{"refresh_contact":false,"refresh_introduction":false},` +
			`"sections":[{"section_id":"` + sectionWork + `","refresh_title":false,"entries":[{"entry_id":"` + entryRobotics +
			`","refresh":true,"expected_entry":{"display_style":"full","is_featured":false,"data":{"custom":{"n":1e999}}}}]}]}`,
	} {
		_, err := domain.ParseBrowserDraft([]byte(raw))
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("%s: error = %v", field, err)
		}
		if got := domainError(t, err).Details[0].Field; got != field {
			t.Errorf("field = %q, want %q", got, field)
		}
	}
}

// One carried unit is enough to leave source_profile_revision_id null.
func TestResolveBrowserDraftReportsEachKindOfCarriedUnit(t *testing.T) {
	base := storedContent(t, "create")
	p := fixtureProfile(t)
	for name, carry := range map[string]func(*domain.BrowserDraftContent){
		"contact":      func(d *domain.BrowserDraftContent) { d.Basics.RefreshContact = false },
		"introduction": func(d *domain.BrowserDraftContent) { d.Basics.RefreshIntroduction = false },
		"title":        func(d *domain.BrowserDraftContent) { d.Sections[work].RefreshTitle = false },
		"entry":        func(d *domain.BrowserDraftContent) { d.Sections[work].Entries[robotics].Refresh = false },
	} {
		t.Run(name, func(t *testing.T) {
			d := carried(base)
			refreshAll(t, p, &d)
			carry(&d)
			if _, anyCarried := resolve(t, p, d, base); !anyCarried {
				t.Error("anyCarried = false")
			}
		})
	}
}

// Deselecting an overridden highlight needs no live text, so it works after the source is deleted.
func TestResolveBrowserDraftDeselectsAnOverriddenHighlightOfADeletedEntry(t *testing.T) {
	base := storedContent(t, "override")
	p := fixtureProfile(t)
	liveEntry(t, p, entryRobotics).DeletedAt = new(time.Now())
	d := carried(base)
	e := &d.Sections[work].Entries[robotics]
	e.HighlightIDs, e.HighlightOverrides = []string{hl3}, nil

	content, anyCarried := resolve(t, p, d, base)

	got := content.Sections[work].Entries[robotics]
	highlights := got.Data["highlights"].([]any)
	if !anyCarried || len(highlights) != 1 || highlights[0].(map[string]any)["id"] != hl3 {
		t.Errorf("highlights = %v", highlights)
	}
	if len(got.Overrides.Highlights) != 0 || len(got.Source.Highlights) != 0 {
		t.Errorf("overrides = %+v source %+v", got.Overrides, got.Source)
	}

	e.HighlightIDs = []string{hl3, hl1}
	resolveFails(t, p, d, base, domain.ErrInvalidInput, "content.sections[0].entries[0].refresh")
}
