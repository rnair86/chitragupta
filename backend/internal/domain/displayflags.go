package domain

// DisplayFlags are the display settings a write may carry. A nil field was left out.
type DisplayFlags struct {
	DisplayStyle *string
	IsFeatured   *bool
}

// Check refuses a value outside the allowed set, or a flag on an entry type that has no use for it.
func (f DisplayFlags) Check(entryType EntryType) error {
	const notAllowed = "is not allowed for this entry type"
	if f.DisplayStyle != nil {
		if !allowsDisplayStyle(entryType) {
			return InvalidField("display_style", nil, notAllowed)
		}
		if *f.DisplayStyle != "full" && *f.DisplayStyle != "compact" {
			return InvalidField("display_style", nil, "must be one of full, compact")
		}
	}
	if f.IsFeatured != nil && !allowsIsFeatured(entryType) {
		return InvalidField("is_featured", nil, notAllowed)
	}
	return nil
}

func allowsDisplayStyle(t EntryType) bool { return t == EntryTypeWork || t == EntryTypeVolunteer }

func allowsIsFeatured(t EntryType) bool { return t == EntryTypeSkill }

// Apply returns entry with the sent flags set and the others as they were.
func (f DisplayFlags) Apply(entry ProfileEntry) ProfileEntry {
	if f.DisplayStyle != nil {
		entry.DisplayStyle = *f.DisplayStyle
	}
	if f.IsFeatured != nil {
		entry.IsFeatured = *f.IsFeatured
	}
	return entry
}
