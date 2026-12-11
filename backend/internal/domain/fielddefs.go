package domain

// FieldKind describes how a field is validated and rendered in forms (design §6.2).
type FieldKind string

const (
	FieldKindText       FieldKind = "text"
	FieldKindLongText   FieldKind = "longtext"
	FieldKindDate       FieldKind = "date"
	FieldKindURL        FieldKind = "url"
	FieldKindList       FieldKind = "list"
	FieldKindEnum       FieldKind = "enum"
	FieldKindHighlights FieldKind = "highlights"
)

// FieldDef describes one field on an entry type.
type FieldDef struct {
	Key        string
	Label      string
	Kind       FieldKind
	Required   bool
	EnumValues []string
}

// EntryTypeDef groups all field definitions for a single EntryType.
type EntryTypeDef struct {
	EntryType EntryType
	Fields    []FieldDef
}

var entryTypeDefs = []EntryTypeDef{
	{
		EntryType: EntryTypeWork,
		Fields: []FieldDef{
			{Key: "name", Label: "Company", Kind: FieldKindText, Required: true},
			{Key: "position", Label: "Position", Kind: FieldKindText, Required: true},
			{
				Key:      "employment_type",
				Label:    "Employment Type",
				Kind:     FieldKindEnum,
				Required: false,
				EnumValues: []string{
					"full_time",
					"part_time",
					"contract",
					"internship",
					"freelance",
					"career_break",
					"other",
				},
			},
			{Key: "location", Label: "Location", Kind: FieldKindText},
			{Key: "url", Label: "URL", Kind: FieldKindURL},
			{Key: "startDate", Label: "Start Date", Kind: FieldKindDate, Required: true},
			{Key: "endDate", Label: "End Date", Kind: FieldKindDate},
			{Key: "summary", Label: "Summary", Kind: FieldKindLongText},
			{Key: "highlights", Label: "Highlights", Kind: FieldKindHighlights},
		},
	},
	{
		EntryType: EntryTypeEducation,
		Fields: []FieldDef{
			{Key: "institution", Label: "Institution", Kind: FieldKindText, Required: true},
			{Key: "area", Label: "Area", Kind: FieldKindText},
			{Key: "studyType", Label: "Study Type", Kind: FieldKindText},
			{Key: "startDate", Label: "Start Date", Kind: FieldKindDate},
			{Key: "endDate", Label: "End Date", Kind: FieldKindDate},
			{Key: "score", Label: "Score", Kind: FieldKindText},
			{Key: "courses", Label: "Courses", Kind: FieldKindList},
			{Key: "highlights", Label: "Highlights", Kind: FieldKindHighlights},
		},
	},
	{
		EntryType: EntryTypeProject,
		Fields: []FieldDef{
			{Key: "name", Label: "Name", Kind: FieldKindText, Required: true},
			{Key: "description", Label: "Description", Kind: FieldKindLongText},
			{Key: "url", Label: "URL", Kind: FieldKindURL},
			{Key: "startDate", Label: "Start Date", Kind: FieldKindDate},
			{Key: "endDate", Label: "End Date", Kind: FieldKindDate},
			{
				Key:        "status",
				Label:      "Status",
				Kind:       FieldKindEnum,
				EnumValues: []string{"active", "coming_soon", "archived"},
			},
			{Key: "category", Label: "Category", Kind: FieldKindText},
			{Key: "keywords", Label: "Keywords", Kind: FieldKindList},
			{Key: "highlights", Label: "Highlights", Kind: FieldKindHighlights},
		},
	},
	{
		EntryType: EntryTypeSkill,
		Fields: []FieldDef{
			{Key: "name", Label: "Group Name", Kind: FieldKindText, Required: true},
			{Key: "level", Label: "Level", Kind: FieldKindText},
			{Key: "keywords", Label: "Keywords", Kind: FieldKindList},
		},
	},
	{
		EntryType: EntryTypeCertificate,
		Fields: []FieldDef{
			{Key: "name", Label: "Name", Kind: FieldKindText, Required: true},
			{Key: "issuer", Label: "Issuer", Kind: FieldKindText},
			{Key: "date", Label: "Date", Kind: FieldKindDate},
			{Key: "url", Label: "URL", Kind: FieldKindURL},
		},
	},
	{
		EntryType: EntryTypeAward,
		Fields: []FieldDef{
			{Key: "title", Label: "Title", Kind: FieldKindText, Required: true},
			{Key: "awarder", Label: "Awarder", Kind: FieldKindText},
			{Key: "date", Label: "Date", Kind: FieldKindDate},
			{Key: "summary", Label: "Summary", Kind: FieldKindLongText},
		},
	},
	{
		EntryType: EntryTypePublication,
		Fields: []FieldDef{
			{Key: "name", Label: "Name", Kind: FieldKindText, Required: true},
			{Key: "publisher", Label: "Publisher", Kind: FieldKindText},
			{Key: "releaseDate", Label: "Release Date", Kind: FieldKindDate},
			{Key: "url", Label: "URL", Kind: FieldKindURL},
			{Key: "summary", Label: "Summary", Kind: FieldKindLongText},
		},
	},
	{
		EntryType: EntryTypeVolunteer,
		Fields: []FieldDef{
			{Key: "organization", Label: "Organization", Kind: FieldKindText, Required: true},
			{Key: "position", Label: "Position", Kind: FieldKindText},
			{Key: "url", Label: "URL", Kind: FieldKindURL},
			{Key: "startDate", Label: "Start Date", Kind: FieldKindDate},
			{Key: "endDate", Label: "End Date", Kind: FieldKindDate},
			{Key: "summary", Label: "Summary", Kind: FieldKindLongText},
			{Key: "highlights", Label: "Highlights", Kind: FieldKindHighlights},
		},
	},
	{
		EntryType: EntryTypeLanguage,
		Fields: []FieldDef{
			{Key: "language", Label: "Language", Kind: FieldKindText, Required: true},
			{Key: "fluency", Label: "Fluency", Kind: FieldKindText},
		},
	},
	{
		EntryType: EntryTypeInterest,
		Fields: []FieldDef{
			{Key: "name", Label: "Name", Kind: FieldKindText, Required: true},
			{Key: "keywords", Label: "Keywords", Kind: FieldKindList},
		},
	},
	{
		EntryType: EntryTypeGeneric,
		Fields: []FieldDef{
			{Key: "title", Label: "Title", Kind: FieldKindText, Required: true},
			{Key: "subtitle", Label: "Subtitle", Kind: FieldKindText},
			{Key: "organization", Label: "Organization", Kind: FieldKindText},
			{Key: "startDate", Label: "Start Date", Kind: FieldKindDate},
			{Key: "endDate", Label: "End Date", Kind: FieldKindDate},
			{Key: "url", Label: "URL", Kind: FieldKindURL},
			{Key: "summary", Label: "Summary", Kind: FieldKindLongText},
			{Key: "highlights", Label: "Highlights", Kind: FieldKindHighlights},
		},
	},
}

// FieldDefinitions returns a defensive copy of all eleven entry type definitions.
func FieldDefinitions() []EntryTypeDef {
	out := make([]EntryTypeDef, len(entryTypeDefs))
	for i, d := range entryTypeDefs {
		out[i] = cloneEntryTypeDef(d)
	}
	return out
}

// FieldDefinitionFor looks up the definition for an entry type.
func FieldDefinitionFor(entryType EntryType) (EntryTypeDef, bool) {
	for _, d := range entryTypeDefs {
		if d.EntryType == entryType {
			return cloneEntryTypeDef(d), true
		}
	}
	return EntryTypeDef{}, false
}

func cloneEntryTypeDef(d EntryTypeDef) EntryTypeDef {
	fields := make([]FieldDef, len(d.Fields))
	for i, f := range d.Fields {
		if len(f.EnumValues) > 0 {
			f.EnumValues = append([]string(nil), f.EnumValues...)
		}
		fields[i] = f
	}
	return EntryTypeDef{EntryType: d.EntryType, Fields: fields}
}
