package domain

import (
	"fmt"
	"slices"
)

// Position is one row of a reorder scope: a member's live sections, or a section's live entries.
type Position struct {
	ID        string
	SortOrder int
	Version   int
}

// MovedRow is a row the client says a reorder moves or renumbers, at the version it last read.
type MovedRow struct {
	ID              string
	ExpectedVersion int
}

// PlanReorder applies the checks of rest-routes 9.4 in their contract order: request shape, every ID
// in scope, every row listed, every version current, every changed row listed. load returns the
// scope in its current order (sort_order, then id) and runs only for a well-shaped request.
//
// items is the whole scope in the new order. renumbered holds the rows to write, with their new
// sort_order and version; it is empty when the order is unchanged.
func PlanReorder(order []string, moved []MovedRow, load func() ([]Position, error)) (items, renumbered []Position, err error) {
	if err := checkReorderShape(order, moved); err != nil {
		return nil, nil, err
	}
	current, err := load()
	if err != nil {
		return nil, nil, err
	}

	index := make(map[string]int, len(current))
	for i, row := range current {
		index[row.ID] = i
	}
	for _, id := range order {
		if _, ok := index[id]; !ok {
			return nil, nil, fmt.Errorf("reordering %s: %w", id, ErrNotFound)
		}
	}
	if len(order) != len(current) {
		return nil, nil, reorderConflict(Detail{Field: "order", Message: "rows changed since you loaded them"})
	}

	listed := make(map[string]bool, len(moved))
	var stale []Detail
	for i, row := range moved {
		listed[row.ID] = true
		if row.ExpectedVersion != current[index[row.ID]].Version {
			stale = append(stale, Detail{Index: &i, Field: "moved.expected_version", Message: "changed since you loaded it"})
		}
	}
	if len(stale) > 0 {
		return nil, nil, reorderConflict(stale...)
	}

	unchanged := slices.EqualFunc(order, current, func(id string, row Position) bool { return id == row.ID })
	items = make([]Position, len(order))
	for i, id := range order {
		row := current[index[id]]
		if (index[id] != i || row.SortOrder != i) && !listed[id] {
			return nil, nil, reorderConflict(Detail{Field: "order", Message: "rows changed since you loaded them"})
		}
		if !unchanged && row.SortOrder != i {
			row.SortOrder = i
			row.Version++
			renumbered = append(renumbered, row)
		}
		items[i] = row
	}
	return items, renumbered, nil
}

func checkReorderShape(order []string, moved []MovedRow) error {
	inOrder := make(map[string]bool, len(order))
	for i, id := range order {
		if inOrder[id] {
			return InvalidField("order", &i, "lists an ID twice")
		}
		inOrder[id] = true
	}
	listed := make(map[string]bool, len(moved))
	for i, row := range moved {
		if listed[row.ID] {
			return InvalidField("moved.id", &i, "lists an ID twice")
		}
		if !inOrder[row.ID] {
			return InvalidField("moved.id", &i, "is not in order")
		}
		listed[row.ID] = true
	}
	return nil
}

func reorderConflict(details ...Detail) error {
	return fmt.Errorf("checking the reorder: %w %w", ErrConflict, &Error{
		Code:    "conflict",
		Message: "Your profile changed since you loaded it",
		Details: details,
	})
}
