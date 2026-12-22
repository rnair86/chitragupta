package domain

import "slices"

// MergeHighlights applies an MCP update to an entry's highlights (profile-write.v1 section 3.4) and
// returns a new list. Items are {id, text} maps; a sent item with id "" is new. The caller has
// checked that every other sent or removed id is a stored highlight and that none appears twice.
//
// A stored highlight is dropped only when removed names it. A sent list that names every survivor
// sets the order; a partial one keeps the survivors in place and appends the new items.
func MergeHighlights(stored, sent []any, removed []string) []any {
	id := func(item any) string { return item.(map[string]any)["id"].(string) }
	updated := make(map[string]any, len(sent))
	added := []any{}
	for _, item := range sent {
		if id(item) == "" {
			added = append(added, item)
		} else {
			updated[id(item)] = item
		}
	}

	kept := []any{}
	complete := true
	for _, item := range stored {
		if slices.Contains(removed, id(item)) {
			continue
		}
		if next, ok := updated[id(item)]; ok {
			item = next
		} else {
			complete = false
		}
		kept = append(kept, item)
	}
	if complete {
		return append([]any{}, sent...)
	}
	return append(kept, added...)
}
