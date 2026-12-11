package domain

// EntryType identifies the schema of a section's entries (design §6.2).
type EntryType string

const (
	EntryTypeWork        EntryType = "work"
	EntryTypeEducation   EntryType = "education"
	EntryTypeProject     EntryType = "project"
	EntryTypeSkill       EntryType = "skill"
	EntryTypeCertificate EntryType = "certificate"
	EntryTypeAward       EntryType = "award"
	EntryTypePublication EntryType = "publication"
	EntryTypeVolunteer   EntryType = "volunteer"
	EntryTypeLanguage    EntryType = "language"
	EntryTypeInterest    EntryType = "interest"
	EntryTypeGeneric     EntryType = "generic"
)

// Highlight is a single bullet item with a stable UUIDv7 ID.
type Highlight struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// WorkEntry is the typed Go view for a work entry (design §6.2).
type WorkEntry struct {
	Name           string         `json:"name"`
	Position       string         `json:"position"`
	EmploymentType string         `json:"employment_type,omitempty"`
	Location       string         `json:"location,omitempty"`
	URL            string         `json:"url,omitempty"`
	StartDate      string         `json:"startDate"`
	EndDate        string         `json:"endDate,omitempty"`
	Summary        string         `json:"summary,omitempty"`
	Highlights     []Highlight    `json:"highlights,omitempty"`
	Custom         map[string]any `json:"custom,omitempty"`
}

// EducationEntry is the typed Go view for an education entry (design §6.2).
type EducationEntry struct {
	Institution string         `json:"institution"`
	Area        string         `json:"area,omitempty"`
	StudyType   string         `json:"studyType,omitempty"`
	StartDate   string         `json:"startDate,omitempty"`
	EndDate     string         `json:"endDate,omitempty"`
	Score       string         `json:"score,omitempty"`
	Courses     []string       `json:"courses,omitempty"`
	Highlights  []Highlight    `json:"highlights,omitempty"`
	Custom      map[string]any `json:"custom,omitempty"`
}

// ProjectEntry is the typed Go view for a project entry (design §6.2).
type ProjectEntry struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	URL         string         `json:"url,omitempty"`
	StartDate   string         `json:"startDate,omitempty"`
	EndDate     string         `json:"endDate,omitempty"`
	Status      string         `json:"status,omitempty"`
	Category    string         `json:"category,omitempty"`
	Keywords    []string       `json:"keywords,omitempty"`
	Highlights  []Highlight    `json:"highlights,omitempty"`
	Custom      map[string]any `json:"custom,omitempty"`
}

// SkillEntry is the typed Go view for a skill group entry (design §6.2).
type SkillEntry struct {
	Name     string         `json:"name"`
	Level    string         `json:"level,omitempty"`
	Keywords []string       `json:"keywords,omitempty"`
	Custom   map[string]any `json:"custom,omitempty"`
}
