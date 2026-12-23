package domain

import (
	"errors"
	"reflect"
	"testing"
)

// rows builds a scope in current order: a, b, c at the given stored sort_order values.
func rows(sortOrders ...int) []Position {
	out := make([]Position, len(sortOrders))
	for i, sortOrder := range sortOrders {
		out[i] = Position{ID: string(rune('a' + i)), SortOrder: sortOrder, Version: i + 1}
	}
	return out
}

func movedRows(pairs ...any) []MovedRow {
	var out []MovedRow
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, MovedRow{ID: pairs[i].(string), ExpectedVersion: pairs[i+1].(int)})
	}
	return out
}

func loadRows(current []Position) func() ([]Position, error) {
	return func() ([]Position, error) { return current, nil }
}

func TestPlanReorderRenumbersOnlyRowsWhoseStoredValueChanges(t *testing.T) {
	cases := []struct {
		name       string
		current    []Position
		order      []string
		moved      []MovedRow
		items      []Position
		renumbered []Position
	}{
		{
			name: "swap", current: rows(0, 1, 2), order: []string{"b", "a", "c"}, moved: movedRows("b", 2, "a", 1),
			items:      []Position{{"b", 0, 3}, {"a", 1, 2}, {"c", 2, 3}},
			renumbered: []Position{{"b", 0, 3}, {"a", 1, 2}},
		},
		{
			name: "swap before a gap renumbers the third", current: rows(0, 1, 3), order: []string{"b", "a", "c"},
			moved:      movedRows("b", 2, "a", 1, "c", 3),
			items:      []Position{{"b", 0, 3}, {"a", 1, 2}, {"c", 2, 4}},
			renumbered: []Position{{"b", 0, 3}, {"a", 1, 2}, {"c", 2, 4}},
		},
		{
			// b changes position but already stores 0, so it is listed and not written.
			name: "swap of a tie", current: rows(0, 0), order: []string{"b", "a"}, moved: movedRows("b", 2, "a", 1),
			items:      []Position{{"b", 0, 2}, {"a", 1, 2}},
			renumbered: []Position{{"a", 1, 2}},
		},
		{
			name: "unchanged", current: rows(0, 1, 2), order: []string{"a", "b", "c"},
			items: rows(0, 1, 2),
		},
		{
			name: "unchanged order over a gap writes nothing", current: rows(0, 3), order: []string{"a", "b"},
			moved: movedRows("b", 2), items: rows(0, 3),
		},
		{name: "empty scope", current: []Position{}, order: []string{}, items: []Position{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items, renumbered, err := PlanReorder(c.order, c.moved, loadRows(c.current))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(items, c.items) {
				t.Errorf("items = %+v, want %+v", items, c.items)
			}
			if !reflect.DeepEqual(renumbered, c.renumbered) {
				t.Errorf("renumbered = %+v, want %+v", renumbered, c.renumbered)
			}
		})
	}
}

func TestPlanReorderRefusals(t *testing.T) {
	at := func(i int) *int { return &i }
	stale := "changed since you loaded it"
	cases := []struct {
		name    string
		current []Position
		order   []string
		moved   []MovedRow
		kind    error
		details []Detail
	}{
		{
			name: "ID twice in order", current: rows(0, 1), order: []string{"a", "a"},
			details: []Detail{{Index: at(1), Field: "order", Message: "lists an ID twice"}},
		},
		{
			name: "ID twice in moved", current: rows(0, 1), order: []string{"b", "a"}, moved: movedRows("a", 1, "a", 1),
			details: []Detail{{Index: at(1), Field: "moved.id", Message: "lists an ID twice"}},
		},
		{
			name: "moved ID not in order", current: rows(0, 1), order: []string{"b", "a"}, moved: movedRows("z", 1),
			details: []Detail{{Index: at(0), Field: "moved.id", Message: "is not in order"}},
		},
		{name: "unknown ID", current: rows(0, 1), order: []string{"a", "b", "z"}, kind: ErrNotFound},
		{
			name: "unknown ID wins over a missing row", current: rows(0, 1), order: []string{"z"}, kind: ErrNotFound,
		},
		{
			name: "row added since the page loaded", current: rows(0, 1, 2), order: []string{"b", "a"},
			moved: movedRows("b", 9, "a", 9), kind: ErrConflict,
			details: []Detail{{Field: "order", Message: "rows changed since you loaded them"}},
		},
		{
			name: "every stale version is listed", current: rows(0, 1, 2), order: []string{"b", "a", "c"},
			// c neither moves nor is renumbered; its version is still checked.
			moved: movedRows("b", 1, "a", 1, "c", 1), kind: ErrConflict,
			details: []Detail{
				{Index: at(0), Field: "moved.expected_version", Message: stale},
				{Index: at(2), Field: "moved.expected_version", Message: stale},
			},
		},
		{
			name: "a stale version wins over a row left out", current: rows(0, 1), order: []string{"b", "a"},
			moved: movedRows("a", 9), kind: ErrConflict,
			details: []Detail{{Index: at(0), Field: "moved.expected_version", Message: stale}},
		},
		{
			name: "moved row left out", current: rows(0, 1), order: []string{"b", "a"}, moved: movedRows("a", 1), kind: ErrConflict,
			details: []Detail{{Field: "order", Message: "rows changed since you loaded them"}},
		},
		{
			name: "renumbered row left out", current: rows(0, 1, 3), order: []string{"b", "a", "c"},
			moved: movedRows("b", 2, "a", 1), kind: ErrConflict,
			details: []Detail{{Field: "order", Message: "rows changed since you loaded them"}},
		},
		{
			name: "unchanged order over a gap without the row", current: rows(0, 3), order: []string{"a", "b"}, kind: ErrConflict,
			details: []Detail{{Field: "order", Message: "rows changed since you loaded them"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items, renumbered, err := PlanReorder(c.order, c.moved, loadRows(c.current))
			if items != nil || renumbered != nil {
				t.Errorf("a refused reorder returned rows: %+v %+v", items, renumbered)
			}
			if c.kind != nil && !errors.Is(err, c.kind) {
				t.Fatalf("err = %v, want %v", err, c.kind)
			}
			var coded *Error
			if errors.As(err, &coded) != (c.details != nil) {
				t.Fatalf("err = %v, want details %+v", err, c.details)
			}
			if coded == nil {
				return
			}
			wantCode := map[error]string{nil: "invalid_input", ErrConflict: "conflict"}[c.kind]
			if coded.Code != wantCode || !reflect.DeepEqual(coded.Details, c.details) {
				t.Errorf("error = %s %+v, want %s %+v", coded.Code, coded.Details, wantCode, c.details)
			}
		})
	}
}

func TestPlanReorderChecksShapeBeforeReadingTheScope(t *testing.T) {
	boom := errors.New("boom")
	load := func() ([]Position, error) { return nil, boom }

	var coded *Error
	if _, _, err := PlanReorder([]string{"a", "a"}, nil, load); !errors.As(err, &coded) || coded.Code != "invalid_input" {
		t.Errorf("bad shape = %v, want invalid_input", err)
	}
	if _, _, err := PlanReorder([]string{"a"}, nil, load); !errors.Is(err, boom) {
		t.Errorf("load failure = %v, want it returned", err)
	}
}
