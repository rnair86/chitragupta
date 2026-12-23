package domain

import "slices"

// MergeVariants applies an MCP write to a member's summary variants (profile-write.v1 section 3.1) and
// returns a new, non-nil list. A sent variant whose ID is stored replaces it and any other is new. The
// caller has checked that no ID appears twice.
//
// Nothing is ever dropped. A sent list that names every stored variant sets the order; a partial one
// keeps the stored ones in place and appends the new ones.
func MergeVariants(stored, sent []SummaryVariant) []SummaryVariant {
	merged := append([]SummaryVariant{}, stored...)
	var added []SummaryVariant
	updated := 0
	for _, v := range sent {
		i := slices.IndexFunc(stored, func(s SummaryVariant) bool { return s.ID == v.ID })
		if i < 0 {
			added = append(added, v)
			continue
		}
		merged[i] = v
		updated++
	}
	if updated == len(stored) {
		return append([]SummaryVariant{}, sent...)
	}
	return append(merged, added...)
}
