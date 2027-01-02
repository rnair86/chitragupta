package domain

import (
	"cmp"
	"encoding/json"
	"fmt"
)

// TemplateDataVersion is the template-data contract version TemplateData writes.
const TemplateDataVersion = 1

type templateData struct {
	Version  int                   `json:"template_data_version"`
	Kind     string                `json:"kind"`
	Document templateDocument      `json:"document"`
	Basics   templateBasics        `json:"basics"`
	Sections []templateDataSection `json:"sections"`
}

type templateDocument struct {
	Title   string  `json:"title"`
	Company *string `json:"company"`
	Role    *string `json:"role"`
}

type templateBasics struct {
	Name     *string          `json:"name"`
	Headline *string          `json:"headline"`
	Email    *string          `json:"email"`
	Phone    *string          `json:"phone"`
	Location templateLocation `json:"location"`
	Links    []Link           `json:"links"`
	Summary  *string          `json:"summary"`
	Custom   map[string]any   `json:"custom"`
}

type templateLocation struct {
	Address     *string `json:"address"`
	PostalCode  *string `json:"postalCode"`
	City        *string `json:"city"`
	Region      *string `json:"region"`
	CountryCode *string `json:"countryCode"`
}

type templateDataSection struct {
	Slug      string              `json:"slug"`
	Title     string              `json:"title"`
	EntryType EntryType           `json:"entry_type"`
	Entries   []templateDataEntry `json:"entries"`
}

type templateDataEntry struct {
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	Fields       map[string]any `json:"fields"`
	Highlights   []string       `json:"highlights"`
	Custom       map[string]any `json:"custom"`
}

// TemplateData projects a frozen resume into the data.json a template reads
// (template-data.v1 section 2). It uses nothing but the content, so one revision always gives
// the same bytes.
func TemplateData(content ResumeContent) ([]byte, error) {
	out := templateData{
		Version: TemplateDataVersion,
		Kind:    string(DocumentResume),
		Document: templateDocument{
			Title: content.Document.Title, Company: nullable(content.Document.Company), Role: nullable(content.Document.Role),
		},
		Basics: templateBasics{
			Name: nullable(content.Basics.Name), Headline: nullable(content.Basics.Headline),
			Email: nullable(content.Basics.Email), Phone: nullable(content.Basics.Phone),
			Location: templateLocation{
				Address: nullable(content.Basics.Location.Address), PostalCode: nullable(content.Basics.Location.PostalCode),
				City: nullable(content.Basics.Location.City), Region: nullable(content.Basics.Location.Region),
				CountryCode: nullable(content.Basics.Location.CountryCode),
			},
			Links: content.Basics.Links, Summary: nullable(content.Basics.Summary), Custom: content.Basics.Custom,
		},
		Sections: make([]templateDataSection, 0, len(content.Sections)),
	}
	if out.Basics.Links == nil {
		out.Basics.Links = []Link{}
	}
	if out.Basics.Custom == nil {
		out.Basics.Custom = map[string]any{}
	}
	for _, section := range content.Sections {
		def, ok := FieldDefinitionFor(section.EntryType)
		if !ok {
			return nil, fmt.Errorf("section %q has the unknown entry type %q", section.Slug, section.EntryType)
		}
		projected := templateDataSection{
			Slug: section.Slug, Title: section.Title, EntryType: section.EntryType,
			Entries: make([]templateDataEntry, 0, len(section.Entries)),
		}
		for _, entry := range section.Entries {
			fields, highlights, err := projectEntry(def, entry.Data)
			if err != nil {
				return nil, fmt.Errorf("section %q entry %s: %w", section.Slug, entry.EntryID, err)
			}
			custom, _ := entry.Data["custom"].(map[string]any)
			if custom == nil {
				custom = map[string]any{}
			}
			projected.Entries = append(projected.Entries, templateDataEntry{
				DisplayStyle: entry.DisplayStyle, IsFeatured: entry.IsFeatured,
				Fields: fields, Highlights: highlights, Custom: custom,
			})
		}
		out.Sections = append(out.Sections, projected)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("encoding template data: %w", err)
	}
	return raw, nil
}

func projectEntry(def EntryTypeDef, data map[string]any) (map[string]any, []string, error) {
	fields := make(map[string]any, len(def.Fields))
	highlights := []string{}
	for _, field := range def.Fields {
		value := data[field.Key]
		switch field.Kind {
		case FieldKindHighlights:
			items, _ := value.([]any)
			for _, item := range items {
				highlight, _ := item.(map[string]any)
				text, ok := highlight["text"].(string)
				if !ok {
					return nil, nil, fmt.Errorf("a highlight has no text")
				}
				highlights = append(highlights, text)
			}
		case FieldKindList:
			items := []string{}
			list, _ := value.([]any)
			for _, item := range list {
				text, ok := item.(string)
				if !ok {
					return nil, nil, fmt.Errorf("field %s holds a value that is not text", field.Key)
				}
				items = append(items, text)
			}
			fields[field.Key] = items
		default:
			text, _ := value.(string)
			if value != nil {
				if _, ok := value.(string); !ok {
					return nil, nil, fmt.Errorf("field %s holds a value that is not text", field.Key)
				}
			}
			fields[field.Key] = nullable(text)
		}
	}
	return fields, highlights, nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type coverLetterTemplateData struct {
	Version  int                `json:"template_data_version"`
	Kind     string             `json:"kind"`
	Document templateDocument   `json:"document"`
	Sender   coverLetterSender  `json:"sender"`
	Letter   coverLetterLetter  `json:"letter"`
	Blocks   []CoverLetterBlock `json:"blocks"`
}

type coverLetterSender struct {
	Name     *string `json:"name"`
	Email    *string `json:"email"`
	Phone    *string `json:"phone"`
	Address  *string `json:"address"`
	Monogram *string `json:"monogram"`
}

type coverLetterLetter struct {
	Date             *string `json:"date"`
	RecipientName    *string `json:"recipient_name"`
	RecipientTitle   *string `json:"recipient_title"`
	RecipientOrg     *string `json:"recipient_org"`
	RecipientAddress *string `json:"recipient_address"`
	Subject          *string `json:"subject"`
	Salutation       *string `json:"salutation"`
	Closing          *string `json:"closing"`
	Signature        *string `json:"signature"`
}

// CoverLetterTemplateData projects a frozen cover letter into the data.json a template reads
// (template-data.v1 section 2.3). It uses nothing but the frozen content and omits markdown and jd_text.
func CoverLetterTemplateData(content CoverLetterContent) ([]byte, error) {
	fm := content.FrontMatter
	blocks := content.Blocks
	if blocks == nil {
		blocks = []CoverLetterBlock{}
	}
	out := coverLetterTemplateData{
		Version: TemplateDataVersion,
		Kind:    string(DocumentCoverLetter),
		Document: templateDocument{
			Title:   content.Document.Title,
			Company: nullable(content.Document.Company),
			Role:    nullable(content.Document.Role),
		},
		Sender: coverLetterSender{
			Name:     nullable(fm.SenderName),
			Email:    nullable(fm.SenderEmail),
			Phone:    nullable(fm.SenderPhone),
			Address:  nullable(fm.SenderAddress),
			Monogram: nullable(fm.SenderMonogram),
		},
		Letter: coverLetterLetter{
			Date:             nullable(fm.Date),
			RecipientName:    nullable(fm.RecipientName),
			RecipientTitle:   nullable(fm.RecipientTitle),
			RecipientOrg:     nullable(fm.RecipientOrg),
			RecipientAddress: nullable(fm.RecipientAddress),
			Subject:          nullable(fm.Subject),
			Salutation:       nullable(fm.Salutation),
			Closing:          nullable(fm.Closing),
			Signature:        nullable(cmp.Or(fm.Signature, fm.SenderName)),
		},
		Blocks: blocks,
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("encoding cover letter template data: %w", err)
	}
	return raw, nil
}
