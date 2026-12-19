package domain

import "time"

// Profile is a member's complete Master Profile view (basics plus live sections and live entries).
type Profile struct {
	Basics   ProfileBasics
	Sections []ProfileSection
}

// Location holds a member's optional geographic fields in JSON Resume key form.
type Location struct {
	Address     string `json:"address,omitempty"`
	PostalCode  string `json:"postalCode,omitempty"`
	City        string `json:"city,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	Region      string `json:"region,omitempty"`
}

// Link is a labeled URL attached to profile basics.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// SummaryVariant is a named summary introduction with an optional headline override.
type SummaryVariant struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Headline string `json:"headline,omitempty"`
	Summary  string `json:"summary"`
}

// ProfileBasics stores a member's top-level contact and summary fields outside sections.
// A newly created or migrated member with no saved row has Version == 0.
type ProfileBasics struct {
	UserID          string
	Name            string
	Title           string
	Email           string
	Phone           string
	Location        Location
	Links           []Link
	SummaryVariants []SummaryVariant
	Custom          map[string]any
	Version         int
}

// EmptyProfileBasics returns the canonical zero-state basics for a user before their first save.
func EmptyProfileBasics(userID string) ProfileBasics {
	return ProfileBasics{
		UserID:          userID,
		Links:           []Link{},
		SummaryVariants: []SummaryVariant{},
		Custom:          map[string]any{},
		Version:         0,
	}
}

// ProfileSection is a section belonging to one user's Master Profile.
type ProfileSection struct {
	ID        string
	UserID    string
	Slug      string
	Title     string
	EntryType EntryType
	SortOrder int
	IsHidden  bool
	IsCustom  bool
	DeletedAt *time.Time
	// Version starts at 1 and increases by 1 each time a restore changes a stored value of the section.
	Version int
	Entries []ProfileEntry
}

// ProfileEntry is a single career record inside a section.
type ProfileEntry struct {
	ID           string
	UserID       string
	SectionID    string
	EntryType    EntryType
	Data         map[string]any
	DisplayStyle string
	IsFeatured   bool
	SortOrder    int
	Version      int
	DeletedAt    *time.Time
	UpdatedAt    time.Time
}

// ProfileRevision is an immutable append-only snapshot of a member's Master Profile.
type ProfileRevision struct {
	ID                    string
	UserID                string
	Version               int
	SnapshotJSON          string
	SnapshotSchemaVersion int
	ContentHash           string
	CreatedBy             string
	APITokenID            *string
	ChangeSummary         string
	CreatedAt             time.Time
}

// DefaultSectionSpec defines one of the ten standard Master Profile sections.
type DefaultSectionSpec struct {
	Slug      string
	Title     string
	EntryType EntryType
	SortOrder int
	IsHidden  bool
	IsCustom  bool
}

var defaultSectionSpecs = []DefaultSectionSpec{
	{Slug: "work", Title: "Work", EntryType: EntryTypeWork, SortOrder: 0},
	{Slug: "education", Title: "Education", EntryType: EntryTypeEducation, SortOrder: 1},
	{Slug: "projects", Title: "Projects", EntryType: EntryTypeProject, SortOrder: 2},
	{Slug: "skills", Title: "Skills", EntryType: EntryTypeSkill, SortOrder: 3},
	{Slug: "certificates", Title: "Certificates", EntryType: EntryTypeCertificate, SortOrder: 4},
	{Slug: "awards", Title: "Awards", EntryType: EntryTypeAward, SortOrder: 5},
	{Slug: "publications", Title: "Publications", EntryType: EntryTypePublication, SortOrder: 6},
	{Slug: "volunteer", Title: "Volunteer", EntryType: EntryTypeVolunteer, SortOrder: 7},
	{Slug: "languages", Title: "Languages", EntryType: EntryTypeLanguage, SortOrder: 8},
	{Slug: "interests", Title: "Interests", EntryType: EntryTypeInterest, SortOrder: 9},
}

// DefaultSections returns a copy of the ten standard sections in default order.
func DefaultSections() []DefaultSectionSpec {
	out := make([]DefaultSectionSpec, len(defaultSectionSpecs))
	copy(out, defaultSectionSpecs)
	return out
}

// NewDefaultSectionsForUser constructs the ten standard ProfileSection rows with fresh UUIDv7 IDs.
func NewDefaultSectionsForUser(userID string) []ProfileSection {
	out := make([]ProfileSection, len(defaultSectionSpecs))
	for i, spec := range defaultSectionSpecs {
		out[i] = ProfileSection{
			ID:        NewID(),
			UserID:    userID,
			Slug:      spec.Slug,
			Title:     spec.Title,
			EntryType: spec.EntryType,
			SortOrder: spec.SortOrder,
			IsHidden:  spec.IsHidden,
			IsCustom:  spec.IsCustom,
		}
	}
	return out
}
