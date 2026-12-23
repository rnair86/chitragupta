package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func sectionPositions(t *testing.T, svc *App, userID string) []domain.Position {
	t.Helper()
	p, err := svc.GetProfile(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Position
	for _, s := range p.Sections {
		out = append(out, domain.Position{ID: s.ID, SortOrder: s.SortOrder, Version: s.Version})
	}
	return out
}

func orderOf(rows []domain.Position) []string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids
}

func movedAt(rows []domain.Position, indexes ...int) []domain.MovedRow {
	moved := make([]domain.MovedRow, len(indexes))
	for i, at := range indexes {
		moved[i] = domain.MovedRow{ID: rows[at].ID, ExpectedVersion: rows[at].Version}
	}
	return moved
}

func swapped(ids []string, i, j int) []string {
	out := slices.Clone(ids)
	out[i], out[j] = out[j], out[i]
	return out
}

// entriesAt gives the member's work section three entries stored at the given sort_order values.
func entriesAt(t *testing.T, svc *App, store *fakeStore, userID string, sortOrders ...int) (string, []domain.Position) {
	t.Helper()
	work := sectionID(t, svc, userID, "work")
	session := memberSession(store, userID)
	rows := make([]domain.Position, len(sortOrders))
	for i, sortOrder := range sortOrders {
		entry, err := svc.CreateProfileEntry(t.Context(), session, work, json.RawMessage(fmt.Sprintf(`{"name":"Employer %d","position":"Engineer","startDate":"2020"}`, i)), domain.DisplayFlags{})

		if err != nil {
			t.Fatal(err)
		}
		row := store.profileEntries[entry.ID]
		row.SortOrder = sortOrder
		store.profileEntries[entry.ID] = row
		rows[i] = domain.Position{ID: entry.ID, SortOrder: sortOrder, Version: 1}
	}
	return work, rows
}

func TestReorderProfileSectionsSwapsTwoAndRecordsOneRevision(t *testing.T) {
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	before := sectionPositions(t, svc, userID)
	// A hidden section is part of the scope.
	hidden := store.profileSections[before[2].ID]
	hidden.IsHidden = true
	store.profileSections[before[2].ID] = hidden

	items, err := svc.ReorderProfileSections(t.Context(), session, swapped(orderOf(before), 0, 1), movedAt(before, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Clone(before)
	want[0] = domain.Position{ID: before[1].ID, SortOrder: 0, Version: 2}
	want[1] = domain.Position{ID: before[0].ID, SortOrder: 1, Version: 2}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items = %+v, want %+v", items, want)
	}
	if got := sectionPositions(t, svc, userID); !reflect.DeepEqual(got, want) {
		t.Errorf("stored = %+v, want %+v", got, want)
	}
	revs := store.revisionsFor(userID)
	if len(revs) != 2 || revs[0].ChangeSummary != "Starting profile" || revs[1].CreatedBy != "user" {
		t.Errorf("revisions = %+v, want Starting profile then one user revision", revs)
	}
}

func TestReorderProfileEntriesRenumbersAGap(t *testing.T) {
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	work, before := entriesAt(t, svc, store, userID, 0, 1, 3)
	revisions := len(store.revisionsFor(userID))
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	svc.now = func() time.Time { return now }
	session.ExpiresAt = now.Add(time.Hour)
	store.sessions[session.ID] = session
	order := swapped(orderOf(before), 0, 1)

	_, err := svc.ReorderProfileEntries(t.Context(), session, work, order, movedAt(before, 1, 0))
	wantCode(t, err, "conflict", "order")

	items, err := svc.ReorderProfileEntries(t.Context(), session, work, order, movedAt(before, 1, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Position{{ID: before[1].ID, SortOrder: 0, Version: 2}, {ID: before[0].ID, SortOrder: 1, Version: 2}, {ID: before[2].ID, SortOrder: 2, Version: 2}}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items = %+v, want %+v", items, want)
	}
	for _, row := range want {
		got := store.profileEntries[row.ID]
		if got.SortOrder != row.SortOrder || got.Version != row.Version || !got.UpdatedAt.Equal(now) {
			t.Errorf("stored entry = %+v, want %+v updated at %v", got, row, now)
		}
	}
	if n := len(store.revisionsFor(userID)); n != revisions+1 {
		t.Errorf("revisions = %d, want %d", n, revisions+1)
	}
}

func TestReorderWithAnUnchangedOrderWritesNothing(t *testing.T) {
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	before := sectionPositions(t, svc, userID)
	stored := maps.Clone(store.profileSections)

	items, err := svc.ReorderProfileSections(t.Context(), session, orderOf(before), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(items, before) || !reflect.DeepEqual(store.profileSections, stored) || len(store.revisionsFor(userID)) != 0 {
		t.Errorf("unchanged order wrote something: items %+v, revisions %d", items, len(store.revisionsFor(userID)))
	}

	// A section with no entries has an empty scope.
	empty, err := svc.ReorderProfileEntries(t.Context(), session, sectionID(t, svc, userID, "work"), []string{}, nil)
	if err != nil || len(empty) != 0 {
		t.Errorf("empty scope = %+v, %v", empty, err)
	}
}

// A revision is appended when the profile differs from the latest one, so an unchanged order must
// not reach that step: it would record a change the reorder did not make.
func TestReorderWithAnUnchangedOrderSkipsTheRevisionStep(t *testing.T) {
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	work, entries := entriesAt(t, svc, store, userID, 0, 1)
	row := store.profileEntries[entries[0].ID]
	row.IsFeatured = true
	store.profileEntries[row.ID] = row
	revisions := len(store.revisionsFor(userID))

	if _, err := svc.ReorderProfileEntries(t.Context(), session, work, orderOf(entries), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReorderProfileSections(t.Context(), session, orderOf(sectionPositions(t, svc, userID)), nil); err != nil {
		t.Fatal(err)
	}
	if n := len(store.revisionsFor(userID)); n != revisions {
		t.Errorf("revisions = %d, want %d", n, revisions)
	}
}

func TestReorderRefusalsMoveNothing(t *testing.T) {
	svc, store, userID := newMember(t)
	session := memberSession(store, userID)
	_, _, otherID := newMemberNamed(t, svc, store, "other")
	sections := sectionPositions(t, svc, userID)
	work, entries := entriesAt(t, svc, store, userID, 0, 1)
	education := sectionID(t, svc, userID, "education")
	foreign := sectionPositions(t, svc, otherID)
	sectionRows, entryRows := maps.Clone(store.profileSections), maps.Clone(store.profileEntries)
	revisions := len(store.revisionsFor(userID))

	reorderSections := func(order []string, moved []domain.MovedRow) error {
		_, err := svc.ReorderProfileSections(t.Context(), session, order, moved)
		return err
	}
	reorderEntries := func(sectionID string, order []string, moved []domain.MovedRow) error {
		_, err := svc.ReorderProfileEntries(t.Context(), session, sectionID, order, moved)
		return err
	}
	all := orderOf(sections)
	twice := slices.Clone(all)
	twice[1] = twice[0]
	wantCode(t, reorderSections(twice, nil), "invalid_input", "order")
	// An agent renamed the second section after the page loaded (rest-routes 9.5).
	stale := movedAt(sections, 1, 0)
	stale[0].ExpectedVersion = 2
	err := reorderSections(swapped(all, 0, 1), stale)
	wantCode(t, err, "conflict", "moved.expected_version")
	// A row added since the page loaded is not in order.
	wantCode(t, reorderSections(all[1:], movedAt(sections, 1)), "conflict", "order")

	for name, err := range map[string]error{
		"another member's section ID":  reorderSections(append(all[1:], foreign[0].ID), nil),
		"unknown section ID":           reorderSections(append(all[1:], domain.NewID()), nil),
		"entry of another section":     reorderEntries(education, orderOf(entries), nil),
		"another member's section":     reorderEntries(foreign[0].ID, []string{}, nil),
		"unknown section":              reorderEntries(domain.NewID(), []string{}, nil),
		"unknown entry in the section": reorderEntries(work, []string{domain.NewID()}, nil),
	} {
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
	// A missing entry, then a stale one.
	wantCode(t, reorderEntries(work, orderOf(entries)[:1], nil), "conflict", "order")
	entries[0].Version = 9
	wantCode(t, reorderEntries(work, swapped(orderOf(entries), 0, 1), movedAt(entries, 1, 0)), "conflict", "moved.expected_version")

	if !reflect.DeepEqual(store.profileSections, sectionRows) || !reflect.DeepEqual(store.profileEntries, entryRows) {
		t.Error("a refused reorder moved a row")
	}
	if n := len(store.revisionsFor(userID)); n != revisions {
		t.Errorf("a refused reorder appended revisions: %d, want %d", n, revisions)
	}
}

func TestReorderRechecksTheSessionInsideTheTransaction(t *testing.T) {
	operations := []struct {
		name string
		run  func(svc *App, session domain.Session) error
	}{
		{"sections", func(svc *App, session domain.Session) error {
			// The session is checked before the request shape.
			_, err := svc.ReorderProfileSections(t.Context(), session, []string{"a", "a"}, nil)
			return err
		}},
		{"entries", func(svc *App, session domain.Session) error {
			_, err := svc.ReorderProfileEntries(t.Context(), session, domain.NewID(), []string{}, nil)
			return err
		}},
	}
	for _, op := range operations {
		for _, tc := range sessionDenialCases() {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				svc, store, userID := newMember(t)
				session := memberSession(store, userID)
				if tc.setClock != nil {
					tc.setClock(svc, session)
				}
				tc.mutate(store, userID, session)
				tc.want(t, op.run(svc, session))
			})
		}
	}
}
