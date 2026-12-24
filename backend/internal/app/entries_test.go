package app

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// sectionID returns the member's live section with the given slug.
func sectionID(t *testing.T, svc *App, userID, slug string) string {
	t.Helper()
	p, err := svc.GetProfile(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Sections {
		if s.Slug == slug {
			return s.ID
		}
	}
	t.Fatalf("no %s section", slug)
	return ""
}

func highlightsOf(t *testing.T, e domain.ProfileEntry) []map[string]any {
	t.Helper()
	raw, _ := e.Data["highlights"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, h := range raw {
		m, ok := h.(map[string]any)
		if !ok {
			t.Fatalf("highlight %#v is not an object", h)
		}
		out = append(out, m)
	}
	return out
}

func wantCode(t *testing.T, err error, code, field string) {
	t.Helper()
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	if field != "" && (len(de.Details) == 0 || de.Details[0].Field != field) {
		t.Errorf("details = %+v, want field %s", de.Details, field)
	}
}

const workData = `{"name":"Example Robotics","position":"Data Engineer","employment_type":"full_time","startDate":"2022-03",
	"highlights":[{"text":"Cut nightly batch time."},{"text":"Mentored two engineers."}]}`

func TestCreateEntryAssignsIDsVersionAndRevisions(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")

	first, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || first.Version != 1 || first.SortOrder != 0 || first.EntryType != domain.EntryTypeWork ||
		first.SectionID != work || first.DisplayStyle != "full" || first.UpdatedAt.IsZero() {
		t.Errorf("created entry = %+v", first)
	}
	hl := highlightsOf(t, first)
	if len(hl) != 2 || hl[0]["id"] == "" || hl[1]["id"] == "" || hl[0]["id"] == hl[1]["id"] {
		t.Errorf("highlights = %#v, want two distinct new IDs", hl)
	}
	revs := store.revisionsFor(userID)
	if len(revs) != 2 || revs[0].Version != 1 || revs[0].CreatedBy != "system" || revs[0].ChangeSummary != "Starting profile" ||
		strings.Contains(revs[0].SnapshotJSON, "Example Robotics") ||
		revs[1].Version != 2 || revs[1].CreatedBy != "user" || revs[1].ChangeSummary != "" ||
		!strings.Contains(revs[1].SnapshotJSON, "Example Robotics") {
		t.Errorf("revisions = %+v, want the starting profile then the entry", revs)
	}

	second, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(`{"name":"B","position":"C","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if second.SortOrder != 1 {
		t.Errorf("second sort order = %d, want 1", second.SortOrder)
	}
	p, _ := svc.GetProfile(ctx, userID)
	if got := len(p.Sections[0].Entries); got != 2 {
		t.Errorf("work entries = %d, want 2", got)
	}
	if got := len(store.revisionsFor(userID)); got != 3 {
		t.Errorf("revisions = %d, want 3", got)
	}
}

func TestCreateEntryRejectsAndWritesNothing(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	other, _, otherID := newMemberNamed(t, svc, store, "othermember")
	otherWork := sectionID(t, other, otherID, "work")

	cases := []struct {
		name    string
		section string
		data    string
		check   func(t *testing.T, err error)
	}{
		{"foreign section", otherWork, workData, func(t *testing.T, err error) {
			if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("err = %v, want ErrNotFound", err)
			}
		}},
		{"unknown section", domain.NewID(), workData, func(t *testing.T, err error) {
			if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("err = %v, want ErrNotFound", err)
			}
		}},
		{"unknown key", work, `{"name":"A","position":"B","startDate":"2020","salary":"x"}`, func(t *testing.T, err error) {
			wantCode(t, err, "unsupported_field", "data.salary")
		}},
		{"invalid date", work, `{"name":"A","position":"B","startDate":"2023-02-30"}`, func(t *testing.T, err error) {
			wantCode(t, err, "invalid_input", "data.startDate")
		}},
		{"invalid enum", work, `{"name":"A","position":"B","startDate":"2020","employment_type":"gig"}`, func(t *testing.T, err error) {
			wantCode(t, err, "invalid_input", "data.employment_type")
		}},
		{"supplied highlight id", work, `{"name":"A","position":"B","startDate":"2020","highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"x"}]}`, func(t *testing.T, err error) {
			wantCode(t, err, "invalid_input", "data.highlights.id")
		}},
		{"not an object", work, `["A"]`, func(t *testing.T, err error) {
			wantCode(t, err, "invalid_input", "data")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), tc.section, json.RawMessage(tc.data), domain.DisplayFlags{})
			tc.check(t, err)
			p, _ := svc.GetProfile(ctx, userID)
			for _, s := range p.Sections {
				if len(s.Entries) != 0 {
					t.Errorf("section %s has %d entries after a rejected create", s.Slug, len(s.Entries))
				}
			}
			if got := len(store.revisionsFor(userID)); got != 0 {
				t.Errorf("revisions = %d, want 0", got)
			}
		})
	}
}

func TestUpdateEntryKeepsHighlightIDs(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	created, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	hl := highlightsOf(t, created)
	keep := hl[1]["id"].(string)

	body := `{"name":"Example Robotics","position":"Senior Data Engineer","startDate":"2022-03",
		"highlights":[{"id":"` + keep + `","text":"Mentored three engineers."},{"text":"Moved jobs to Go."}]}`
	updated, err := svc.UpdateProfileEntry(ctx, memberSession(store, userID), created.ID, 1, json.RawMessage(body), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Data["position"] != "Senior Data Engineer" || updated.ID != created.ID {
		t.Errorf("updated = %+v", updated)
	}
	if _, ok := updated.Data["employment_type"]; ok {
		t.Errorf("employment_type left out of the update was kept")
	}
	got := highlightsOf(t, updated)
	if len(got) != 2 || got[0]["id"] != keep || got[0]["text"] != "Mentored three engineers." {
		t.Errorf("highlights = %#v, want the kept ID first", got)
	}
	if id, _ := got[1]["id"].(string); id == "" || id == keep || id == hl[0]["id"] {
		t.Errorf("new highlight id = %q, want a fresh ID", id)
	}
	stored, _ := store.ProfileEntryByID(ctx, userID, created.ID)
	if stored.Version != 2 || stored.Data["position"] != "Senior Data Engineer" {
		t.Errorf("stored = %+v", stored)
	}
	if n := len(store.revisionsFor(userID)); n != 3 {
		t.Errorf("revisions = %d, want 3", n)
	}
}

func TestUpdateEntryIdenticalKeepsVersionAndAddsNoRevision(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	created, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(created.Data)
	if err != nil {
		t.Fatal(err)
	}
	same, err := svc.UpdateProfileEntry(ctx, memberSession(store, userID), created.ID, 1, data, domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if same.Version != 1 {
		t.Errorf("version = %d, want 1", same.Version)
	}
	if n := len(store.revisionsFor(userID)); n != 2 {
		t.Errorf("revisions = %d, want 2", n)
	}
}

func TestUpdateEntryRejectsAndWritesNothing(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	created, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(`{"name":"B","position":"C","startDate":"2020","highlights":[{"text":"x"}]}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	siblingHighlight := highlightsOf(t, sibling)[0]["id"].(string)
	other, _, otherID := newMemberNamed(t, svc, store, "othermember")
	foreign, err := other.CreateProfileEntry(ctx, memberSession(store, otherID), sectionID(t, other, otherID, "work"), json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	revisionsBefore := len(store.revisionsFor(userID))

	valid := `{"name":"A","position":"B","startDate":"2020"}`
	cases := []struct {
		name     string
		entryID  string
		expected int
		data     string
		check    func(t *testing.T, err error)
	}{
		{"stale version", created.ID, 7, valid, func(t *testing.T, err error) {
			if !errors.Is(err, domain.ErrConflict) {
				t.Fatalf("err = %v, want ErrConflict", err)
			}
			wantCode(t, err, "conflict", "expected_version")
		}},
		{"another member's entry", foreign.ID, 1, valid, func(t *testing.T, err error) {
			if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("err = %v, want ErrNotFound", err)
			}
		}},
		{"unknown entry", domain.NewID(), 1, valid, func(t *testing.T, err error) {
			if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("err = %v, want ErrNotFound", err)
			}
		}},
		{"unknown key", created.ID, 1, `{"name":"A","position":"B","startDate":"2020","rank":1}`, func(t *testing.T, err error) {
			wantCode(t, err, "unsupported_field", "data.rank")
		}},
		{"highlight of another entry", created.ID, 1, `{"name":"A","position":"B","startDate":"2020","highlights":[{"id":"` + siblingHighlight + `","text":"x"}]}`, func(t *testing.T, err error) {
			wantCode(t, err, "invalid_input", "data.highlights.id")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.UpdateProfileEntry(ctx, memberSession(store, userID), tc.entryID, tc.expected, json.RawMessage(tc.data), domain.DisplayFlags{})
			tc.check(t, err)
			stored, _ := store.ProfileEntryByID(ctx, userID, created.ID)
			if stored.Version != 1 || stored.Data["position"] != "Data Engineer" {
				t.Errorf("stored entry changed: %+v", stored)
			}
			if n := len(store.revisionsFor(userID)); n != revisionsBefore {
				t.Errorf("revisions = %d, want %d", n, revisionsBefore)
			}
		})
	}
}

func TestDeleteEntrySoftDeletesAndKeepsRevisions(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	created, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	before := store.revisionsFor(userID)

	if err := svc.DeleteProfileEntry(ctx, memberSession(store, userID), created.ID, 2); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale delete err = %v, want ErrConflict", err)
	}
	if err := svc.DeleteProfileEntry(ctx, memberSession(store, userID), created.ID, 1); err != nil {
		t.Fatal(err)
	}
	p, _ := svc.GetProfile(ctx, userID)
	if n := len(p.Sections[0].Entries); n != 0 {
		t.Errorf("work entries after delete = %d, want 0", n)
	}
	row := store.profileEntries[created.ID]
	if row.DeletedAt == nil || row.Version != 2 {
		t.Errorf("deleted row = %+v, want deleted_at set and version 2", row)
	}
	after := store.revisionsFor(userID)
	if len(after) != len(before)+1 {
		t.Fatalf("revisions = %d, want %d", len(after), len(before)+1)
	}
	for i, r := range before {
		if after[i] != r {
			t.Errorf("revision %d changed: %+v -> %+v", i, r, after[i])
		}
	}
	if err := svc.DeleteProfileEntry(ctx, memberSession(store, userID), created.ID, 2); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second delete err = %v, want ErrNotFound", err)
	}
}

func TestDeleteEntryOfAnotherMemberIsNotFound(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	other, _, otherID := newMemberNamed(t, svc, store, "othermember")
	foreign, err := other.CreateProfileEntry(ctx, memberSession(store, otherID), sectionID(t, other, otherID, "work"), json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProfileEntry(ctx, memberSession(store, userID), foreign.ID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if store.profileEntries[foreign.ID].DeletedAt != nil {
		t.Error("another member's entry was deleted")
	}
}

// newMemberNamed adds a second member to the same store and app.
func newMemberNamed(t *testing.T, svc *App, store *fakeStore, username string) (*App, *fakeStore, string) {
	t.Helper()
	user, err := svc.CreateMember(t.Context(), username, "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	activateMember(store, user.ID)
	return svc, store, user.ID
}

func TestEntryFailureAfterTheStartingRevisionStoresNeitherRevision(t *testing.T) {
	ctx := t.Context()
	_, store, userID := newMember(t)
	failing := &failingSecondRevision{fakeStore: store}
	svc := New(failing, &fakeHasher{})
	work := sectionID(t, svc, userID, "work")

	if _, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), work, json.RawMessage(workData), domain.DisplayFlags{}); err == nil {
		t.Fatal("create succeeded although the second revision append failed")
	}
	if n := len(store.revisionsFor(userID)); n != 0 {
		t.Errorf("revisions = %d, want 0", n)
	}
	if len(store.profileEntries) != 0 {
		t.Errorf("entries = %d, want 0", len(store.profileEntries))
	}
}

func TestBrowserEntryWritesStayAttributedToTheUser(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	entry, err := svc.CreateProfileEntry(ctx, memberSession(store, userID), sectionID(t, svc, userID, "work"), json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := svc.UpdateProfileEntry(ctx, memberSession(store, userID), entry.ID, 1, json.RawMessage(`{"name":"B","position":"C","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProfileEntry(ctx, memberSession(store, userID), entry.ID, updated.Version); err != nil {
		t.Fatal(err)
	}

	revs := store.revisionsFor(userID)
	if len(revs) != 4 {
		t.Fatalf("revisions = %d, want the starting profile and one per write", len(revs))
	}
	for _, rev := range revs[1:] {
		if rev.CreatedBy != "user" || rev.APITokenID != nil {
			t.Errorf("v%d is created_by %q with token %v, want user with none", rev.Version, rev.CreatedBy, rev.APITokenID)
		}
	}
}

// The MCP create refuses any highlight id key; the browser create reads a blank one as absent (rest-routes 4.3).
func TestBrowserCreateTreatsABlankHighlightIDAsNew(t *testing.T) {
	svc, store, userID := newMember(t)
	entry, err := svc.CreateProfileEntry(t.Context(), memberSession(store, userID), sectionID(t, svc, userID, "work"), json.RawMessage(
		`{"name":"A","position":"B","startDate":"2020","highlights":[{"id":null,"text":"a"},{"id":"","text":"b"},{"id":"  ","text":"c"}]}`), domain.DisplayFlags{})

	if err != nil {
		t.Fatal(err)
	}
	for _, h := range highlightsOf(t, entry) {
		if h["id"] == "" {
			t.Errorf("highlight %v got no new ID", h)
		}
	}
}

func TestProfileEntryWritesRecheckTheSessionInsideTheTransaction(t *testing.T) {
	operations := []struct {
		name string
		run  func(svc *App, session domain.Session, work string, entry domain.ProfileEntry) error
	}{
		{"create", func(svc *App, session domain.Session, work string, _ domain.ProfileEntry) error {
			_, err := svc.CreateProfileEntry(t.Context(), session, work, json.RawMessage(`{"name":"Second","position":"Eng","startDate":"2020"}`), domain.DisplayFlags{})
			return err
		}},
		{"update", func(svc *App, session domain.Session, _ string, entry domain.ProfileEntry) error {
			_, err := svc.UpdateProfileEntry(t.Context(), session, entry.ID, entry.Version, json.RawMessage(`{"name":"Changed","position":"Changed","startDate":"2020"}`), domain.DisplayFlags{})
			return err
		}},
		{"delete", func(svc *App, session domain.Session, _ string, entry domain.ProfileEntry) error {
			return svc.DeleteProfileEntry(t.Context(), session, entry.ID, entry.Version)
		}},
	}
	for _, op := range operations {
		for _, tc := range sessionDenialCases() {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				svc, store, userID := newMember(t)
				session := memberSession(store, userID)
				work := sectionID(t, svc, userID, "work")
				entry, err := svc.CreateProfileEntry(ctx, session, work, json.RawMessage(workData), domain.DisplayFlags{})
				if err != nil {
					t.Fatal(err)
				}
				basicsBefore := maps.Clone(store.profileBasics)
				sectionsBefore := maps.Clone(store.profileSections)
				entriesBefore := maps.Clone(store.profileEntries)
				revisionsBefore := maps.Clone(store.profileRevisions)

				if tc.setClock != nil {
					tc.setClock(svc, session)
				}
				tc.mutate(store, userID, session)
				tc.want(t, op.run(svc, session, work, entry))

				if !reflect.DeepEqual(store.profileBasics, basicsBefore) ||
					!reflect.DeepEqual(store.profileSections, sectionsBefore) ||
					!reflect.DeepEqual(store.profileEntries, entriesBefore) ||
					!reflect.DeepEqual(store.profileRevisions, revisionsBefore) {
					t.Error("a refused entry write changed profile rows or revisions")
				}
			})
		}
	}
}

func TestCreateSeedProfileEntryNeedsNoSession(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	work := sectionID(t, svc, userID, "work")
	entry, err := svc.CreateSeedProfileEntry(ctx, userID, work, json.RawMessage(workData))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Version != 1 || entry.SectionID != work || len(store.revisionsFor(userID)) != 2 {
		t.Errorf("entry = %+v, revisions = %d", entry, len(store.revisionsFor(userID)))
	}
}

const skillData = `{"name":"Go"}`

func TestEntryWritesStoreDisplayFlagsAndKeepOmittedOnes(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	compact, yes := "compact", true

	cases := []struct {
		name, slug, data string
		flags            domain.DisplayFlags
		style            string
		featured         bool
		inSnapshot       string
	}{
		{"compact work", "work", workData, domain.DisplayFlags{DisplayStyle: &compact}, "compact", false, `"display_style":"compact"`},
		{"featured skill", "skills", skillData, domain.DisplayFlags{IsFeatured: &yes}, "full", true, `"is_featured":true`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			created, err := svc.CreateProfileEntry(ctx, session, sectionID(t, svc, userID, tc.slug), json.RawMessage(tc.data), tc.flags)
			if err != nil {
				t.Fatal(err)
			}
			if created.DisplayStyle != tc.style || created.IsFeatured != tc.featured {
				t.Errorf("created = %+v", created)
			}
			revs := store.revisionsFor(userID)
			if !strings.Contains(revs[len(revs)-1].SnapshotJSON, tc.inSnapshot) {
				t.Errorf("newest revision lacks %s: %s", tc.inSnapshot, revs[len(revs)-1].SnapshotJSON)
			}

			data, err := json.Marshal(created.Data)
			if err != nil {
				t.Fatal(err)
			}
			for _, flags := range []domain.DisplayFlags{{}, tc.flags} {
				same, err := svc.UpdateProfileEntry(ctx, session, created.ID, 1, data, flags)
				if err != nil {
					t.Fatal(err)
				}
				if same.Version != 1 || same.DisplayStyle != tc.style || same.IsFeatured != tc.featured {
					t.Errorf("unchanged update = %+v", same)
				}
			}
			if got := len(store.revisionsFor(userID)); got != len(revs) {
				t.Errorf("unchanged update added revisions: %d, want %d", got, len(revs))
			}
		})
	}
}

func TestFlagOnlyUpdateRaisesVersionAndAddsARevision(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	created, err := svc.CreateProfileEntry(ctx, session, sectionID(t, svc, userID, "skills"), json.RawMessage(skillData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	later := created.UpdatedAt.Add(time.Minute)
	svc.now = func() time.Time { return later }
	before := len(store.revisionsFor(userID))
	yes := true

	updated, err := svc.UpdateProfileEntry(ctx, session, created.ID, 1, json.RawMessage(skillData), domain.DisplayFlags{IsFeatured: &yes})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.ProfileEntryByID(ctx, userID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.IsFeatured || stored.Version != 2 || updated.Version != 2 || !stored.UpdatedAt.Equal(later) {
		t.Errorf("stored = %+v, updated = %+v", stored, updated)
	}
	if got := len(store.revisionsFor(userID)); got != before+1 {
		t.Errorf("revisions = %d, want %d", got, before+1)
	}
}

func TestEntryWritesRejectAFlagAndWriteNothing(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	work := sectionID(t, svc, userID, "work")
	bad, compact, yes := "short", "compact", true

	_, err := svc.CreateProfileEntry(ctx, session, work, json.RawMessage(workData), domain.DisplayFlags{IsFeatured: &yes})
	wantCode(t, err, "invalid_input", "is_featured")
	_, err = svc.CreateProfileEntry(ctx, session, sectionID(t, svc, userID, "skills"), json.RawMessage(skillData), domain.DisplayFlags{DisplayStyle: &compact})
	wantCode(t, err, "invalid_input", "display_style")
	if got := len(store.revisionsFor(userID)); got != 0 {
		t.Errorf("revisions after rejected creates = %d, want 0", got)
	}

	created, err := svc.CreateProfileEntry(ctx, session, work, json.RawMessage(workData), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	before := len(store.revisionsFor(userID))
	_, err = svc.UpdateProfileEntry(ctx, session, created.ID, 1, json.RawMessage(`{"name":"B","position":"C","startDate":"2020"}`), domain.DisplayFlags{DisplayStyle: &bad})
	wantCode(t, err, "invalid_input", "display_style")
	stored, err := store.ProfileEntryByID(ctx, userID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Version != 1 || stored.Data["name"] != "Example Robotics" || len(store.revisionsFor(userID)) != before {
		t.Errorf("rejected update wrote: %+v", stored)
	}
}
