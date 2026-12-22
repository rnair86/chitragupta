package domain

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// SnapshotSchemaVersion is the profile-snapshot contract version this encoder writes.
const SnapshotSchemaVersion = 1

// ProfileSnapshot is the canonical form of a Master Profile (docs/contracts/profile-snapshot.v1.md).
type ProfileSnapshot struct {
	JSON          []byte
	ContentHash   string
	SchemaVersion int
}

// NewProfileSnapshot builds the canonical snapshot bytes and their SHA-256 for a profile.
// Soft-deleted sections and entries are left out; read order of sections and entries never matters.
func NewProfileSnapshot(p Profile) (ProfileSnapshot, error) {
	sections := make([]ProfileSection, 0, len(p.Sections))
	for _, s := range p.Sections {
		if s.DeletedAt == nil {
			sections = append(sections, s)
		}
	}
	slices.SortStableFunc(sections, func(a, b ProfileSection) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
	})

	sectionValues := make([]any, 0, len(sections))
	for _, s := range sections {
		entries := make([]ProfileEntry, 0, len(s.Entries))
		for _, e := range s.Entries {
			if e.DeletedAt == nil {
				entries = append(entries, e)
			}
		}
		slices.SortStableFunc(entries, func(a, b ProfileEntry) int {
			return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), strings.Compare(a.ID, b.ID))
		})
		entryValues := make([]any, 0, len(entries))
		for _, e := range entries {
			data, _ := pruneObject(e.Data).(map[string]any)
			if data == nil {
				data = map[string]any{}
			}
			entryValues = append(entryValues, map[string]any{
				"id":            e.ID,
				"data":          data,
				"display_style": e.DisplayStyle,
				"is_featured":   e.IsFeatured,
				"sort_order":    e.SortOrder,
			})
		}
		sectionValues = append(sectionValues, map[string]any{
			"id":         s.ID,
			"slug":       s.Slug,
			"title":      s.Title,
			"entry_type": string(s.EntryType),
			"sort_order": s.SortOrder,
			"is_hidden":  s.IsHidden,
			"is_custom":  s.IsCustom,
			"entries":    entryValues,
		})
	}

	basics, _ := pruneObject(basicsValue(p.Basics)).(map[string]any)
	if basics == nil {
		basics = map[string]any{}
	}

	var b strings.Builder
	if err := writeCanonical(&b, map[string]any{
		"snapshot_schema_version": SnapshotSchemaVersion,
		"basics":                  basics,
		"sections":                sectionValues,
	}); err != nil {
		return ProfileSnapshot{}, fmt.Errorf("encoding profile snapshot: %w", err)
	}
	raw := []byte(b.String())
	sum := sha256.Sum256(raw)
	return ProfileSnapshot{JSON: raw, ContentHash: hex.EncodeToString(sum[:]), SchemaVersion: SnapshotSchemaVersion}, nil
}

func basicsValue(b ProfileBasics) map[string]any {
	links := make([]any, 0, len(b.Links))
	for _, l := range b.Links {
		links = append(links, map[string]any{"label": l.Label, "url": l.URL})
	}
	variants := make([]any, 0, len(b.SummaryVariants))
	for _, v := range b.SummaryVariants {
		variants = append(variants, map[string]any{"id": v.ID, "name": v.Name, "headline": v.Headline, "summary": v.Summary})
	}
	return map[string]any{
		"name":  b.Name,
		"title": b.Title,
		"email": b.Email,
		"phone": b.Phone,
		"location": map[string]any{
			"address":     b.Location.Address,
			"postalCode":  b.Location.PostalCode,
			"city":        b.Location.City,
			"region":      b.Location.Region,
			"countryCode": b.Location.CountryCode,
		},
		"links":            links,
		"summary_variants": variants,
		"custom":           b.Custom,
	}
}

// pruneObject applies the absent-value rule (contract section 2.3) bottom-up. It returns nil for an absent value.
// Array elements are kept; values under a "custom" key are copied as stored.
func pruneObject(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		if t == "" {
			return nil
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			var kept any
			if k == "custom" {
				if m, ok := val.(map[string]any); ok && len(m) > 0 {
					kept = m
				}
			} else {
				kept = pruneObject(val)
			}
			if kept != nil {
				out[k] = kept
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(t) == 0 {
			return nil
		}
		out := make([]any, len(t))
		for i, el := range t {
			if p := pruneObject(el); p != nil {
				out[i] = p
			} else {
				out[i] = el
			}
		}
		return out
	default:
		return v
	}
}

func writeCanonical(b *strings.Builder, v any) error {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case string:
		writeCanonicalString(b, t)
	case int:
		b.WriteString(strconv.Itoa(t))
	case float64:
		s, err := ecmaNumber(t)
		if err != nil {
			return err
		}
		b.WriteString(s)
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		if err != nil {
			return fmt.Errorf("number %q: %w", string(t), err)
		}
		s, err := ecmaNumber(f)
		if err != nil {
			return err
		}
		b.WriteString(s)
	case []any:
		b.WriteByte('[')
		for i, el := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeCanonical(b, el); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, compareUTF16)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonicalString(b, k)
			b.WriteByte(':')
			if err := writeCanonical(b, t[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("unsupported snapshot value of type %T", v)
	}
	return nil
}

// compareUTF16 orders strings by UTF-16 code units (RFC 8785 section 3.2.3) without encoding them.
func compareUTF16(a, b string) int {
	for a != "" && b != "" {
		ra, na := utf8.DecodeRuneInString(a)
		rb, nb := utf8.DecodeRuneInString(b)
		if ra != rb {
			// The first code units decide, unless both runes share a high surrogate.
			return cmp.Or(cmp.Compare(firstUTF16Unit(ra), firstUTF16Unit(rb)), cmp.Compare(ra, rb))
		}
		a, b = a[na:], b[nb:]
	}
	return cmp.Compare(len(a), len(b))
}

func firstUTF16Unit(r rune) rune {
	if r > 0xFFFF {
		high, _ := utf16.EncodeRune(r)
		return high
	}
	return r
}

func writeCanonicalString(b *strings.Builder, s string) {
	const hexDigits = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hexDigits[r>>4])
				b.WriteByte(hexDigits[r&0xF])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// ecmaNumber formats f as ECMAScript Number::toString does (RFC 8785 section 3.2.2.3).
func ecmaNumber(f float64) (string, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", fmt.Errorf("number %v is not finite", f)
	}
	if f == 0 {
		return "0", nil
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	// Shortest round-trip digits and exponent, e.g. "1.5e+00".
	e := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expPart, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, err := strconv.Atoi(expPart)
	if err != nil {
		return "", fmt.Errorf("formatting number: %w", err)
	}
	k, n := len(digits), exp+1
	var out string
	switch {
	case k <= n && n <= 21:
		out = digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		out = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		out = "0." + strings.Repeat("0", -n) + digits
	default:
		out = digits[:1]
		if k > 1 {
			out += "." + digits[1:]
		}
		if n-1 >= 0 {
			out += "e+" + strconv.Itoa(n-1)
		} else {
			out += "e" + strconv.Itoa(n-1)
		}
	}
	return sign + out, nil
}

// SameContent reports whether two basics hold exactly the same stored values, ignoring UserID and Version.
// Number tokens in custom compare as written, so 1 and 1.0 differ here even though they snapshot the same.
func (b ProfileBasics) SameContent(o ProfileBasics) bool {
	b.UserID, o.UserID = "", ""
	b.Version, o.Version = 0, 0
	return reflect.DeepEqual(b, o)
}

// SnapshotBasics is the decoded basics object of a stored snapshot. Absent keys stay empty.
type SnapshotBasics struct {
	Name            string           `json:"name"`
	Title           string           `json:"title"`
	Email           string           `json:"email"`
	Phone           string           `json:"phone"`
	Location        Location         `json:"location"`
	Links           []Link           `json:"links"`
	SummaryVariants []SummaryVariant `json:"summary_variants"`
	Custom          map[string]any   `json:"custom"`
}

// SnapshotEntry is a decoded snapshot entry. Numbers inside Data are json.Number tokens.
type SnapshotEntry struct {
	ID           string         `json:"id"`
	Data         map[string]any `json:"data"`
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	SortOrder    int            `json:"sort_order"`
}

// SnapshotSection is a decoded snapshot section with its entries.
type SnapshotSection struct {
	ID        string          `json:"id"`
	Slug      string          `json:"slug"`
	Title     string          `json:"title"`
	EntryType EntryType       `json:"entry_type"`
	SortOrder int             `json:"sort_order"`
	IsHidden  bool            `json:"is_hidden"`
	IsCustom  bool            `json:"is_custom"`
	Entries   []SnapshotEntry `json:"entries"`
}

// SnapshotContent is a stored profile snapshot read back into typed form.
type SnapshotContent struct {
	SchemaVersion int
	Basics        SnapshotBasics
	Sections      []SnapshotSection
}

// DecodeProfileSnapshot reads stored snapshot bytes. expectedSchemaVersion is the revision's
// snapshot_schema_version column; it must be 1 and must equal the field inside the JSON, otherwise
// the stored row is corrupt and the error is internal_error. Keys the encoder omits (links,
// summary_variants, custom, entries) come back as empty non-nil values.
func DecodeProfileSnapshot(raw []byte, expectedSchemaVersion int) (SnapshotContent, error) {
	// The coded error is what API clients see, so it names no version or JSON detail. The cause category
	// is for logs only and never carries decoder text or snapshot bytes.
	bad := func(cause string) (SnapshotContent, error) {
		return SnapshotContent{}, fmt.Errorf("decoding profile snapshot: %s: %w", cause,
			&Error{Code: "internal_error", Message: "An unexpected error occurred"})
	}
	// Pointers tell an absent or null basics and sections apart from an empty one.
	var doc struct {
		SchemaVersion *int               `json:"snapshot_schema_version"`
		Basics        *SnapshotBasics    `json:"basics"`
		Sections      *[]SnapshotSection `json:"sections"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return bad("malformed json")
	}
	if _, err := dec.Token(); err != io.EOF {
		return bad("trailing data")
	}
	switch {
	case doc.SchemaVersion == nil:
		return bad("schema version missing")
	case *doc.SchemaVersion != expectedSchemaVersion:
		return bad("schema version differs from the stored column")
	case expectedSchemaVersion != SnapshotSchemaVersion:
		return bad("unknown schema version")
	case doc.Basics == nil:
		return bad("basics missing")
	case doc.Sections == nil:
		return bad("sections missing")
	}

	out := SnapshotContent{SchemaVersion: SnapshotSchemaVersion, Basics: *doc.Basics, Sections: *doc.Sections}
	if out.Basics.Links == nil {
		out.Basics.Links = []Link{}
	}
	if out.Basics.SummaryVariants == nil {
		out.Basics.SummaryVariants = []SummaryVariant{}
	}
	if out.Basics.Custom == nil {
		out.Basics.Custom = map[string]any{}
	}
	if out.Sections == nil {
		out.Sections = []SnapshotSection{}
	}
	for i := range out.Sections {
		s := &out.Sections[i]
		if s.Entries == nil {
			s.Entries = []SnapshotEntry{}
		}
		for j := range s.Entries {
			if s.Entries[j].Data == nil {
				s.Entries[j].Data = map[string]any{}
			}
		}
	}
	return out, nil
}

// CanonicalBasicsJSON is the canonical, pruned form of a basics value as it appears in a snapshot.
// Two basics are the same snapshot content exactly when these strings are equal, so nil and empty
// collections, and 1 and 1.0 in custom, compare equal.
func CanonicalBasicsJSON(b ProfileBasics) (string, error) {
	pruned, _ := pruneObject(basicsValue(b)).(map[string]any)
	if pruned == nil {
		pruned = map[string]any{}
	}
	var sb strings.Builder
	if err := writeCanonical(&sb, pruned); err != nil {
		return "", fmt.Errorf("encoding canonical basics: %w", err)
	}
	return sb.String(), nil
}

// CanonicalEntryContentJSON is the canonical, pruned form of an entry's data, display style and
// featured flag as they appear in a snapshot.
func CanonicalEntryContentJSON(data map[string]any, displayStyle string, isFeatured bool) (string, error) {
	pruned, _ := pruneObject(data).(map[string]any)
	if pruned == nil {
		pruned = map[string]any{}
	}
	var sb strings.Builder
	if err := writeCanonical(&sb, map[string]any{"data": pruned, "display_style": displayStyle, "is_featured": isFeatured}); err != nil {
		return "", fmt.Errorf("encoding canonical entry: %w", err)
	}
	return sb.String(), nil
}
