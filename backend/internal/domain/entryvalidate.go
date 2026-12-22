package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

// Limits from rest-routes section 4.3.
const (
	maxEntryTextLen     = 200
	maxEntryLongTextLen = 10_000
	maxEntryURLLen      = 2048
	maxEntryListItems   = 100
	maxEntryListItemLen = 200
	maxHighlights       = 100
	maxHighlightLen     = 2000
	maxSafeInteger      = 1<<53 - 1
)

// InvalidField reports one failed input rule as 400 invalid_input (errors.v1 section 2).
func InvalidField(field string, index *int, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return fmt.Errorf("validating %s: %w %w", field, ErrInvalidInput, &Error{
		Code:    "invalid_input",
		Message: "Some fields are not valid",
		Details: []Detail{{Field: field, Index: index, Message: msg}},
	})
}

func unsupportedField(field string, index *int) error {
	return &Error{
		Code:    "unsupported_field",
		Message: "Some fields are not supported",
		Details: []Detail{{Field: field, Index: index, Message: "is not a field of this entry type"}},
	}
}

// ValidateEntryData checks one entry's data against its type's field definition and returns the
// normalized data to store: values trimmed, empty values dropped, lists as []any, highlights as
// []any of {id, text} maps. A highlight with no ID keeps id "" for the caller to assign.
// raw must be decoded with json.Decoder.UseNumber so the custom number rules see the written tokens.
func ValidateEntryData(entryType EntryType, raw map[string]any) (map[string]any, error) {
	def, ok := FieldDefinitionFor(entryType)
	if !ok {
		return nil, InvalidField("entry_type", nil, "is not a known entry type")
	}
	fields := make(map[string]FieldDef, len(def.Fields))
	for _, f := range def.Fields {
		fields[f.Key] = f
	}
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		if _, known := fields[key]; !known && key != "custom" {
			return nil, unsupportedField("data."+key, nil)
		}
	}

	out := make(map[string]any, len(raw))
	for _, f := range def.Fields {
		path := "data." + f.Key
		v, err := normalizeFieldValue(path, f, raw[f.Key])
		if err != nil {
			return nil, err
		}
		if v == nil {
			if f.Required {
				return nil, InvalidField(path, nil, "is required")
			}
			continue
		}
		out[f.Key] = v
	}

	if c, present := raw["custom"]; present && !isEmptyValue(c) {
		m, ok := c.(map[string]any)
		if !ok {
			return nil, InvalidField("data.custom", nil, "must be a JSON object")
		}
		if err := CheckCustomNumbers("data.custom", m); err != nil {
			return nil, err
		}
		if len(m) > 0 {
			out["custom"] = m
		}
	}
	return out, nil
}

// normalizeFieldValue returns nil when the value counts as absent.
func normalizeFieldValue(path string, f FieldDef, v any) (any, error) {
	if isEmptyValue(v) {
		return nil, nil
	}
	switch f.Kind {
	case FieldKindText:
		return entryString(path, nil, v, maxEntryTextLen, true)
	case FieldKindLongText:
		s, ok := v.(string)
		if !ok {
			return nil, InvalidField(path, nil, "must be text")
		}
		s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
		if utf8.RuneCountInString(s) > maxEntryLongTextLen {
			return nil, InvalidField(path, nil, "must be at most %d characters", maxEntryLongTextLen)
		}
		return emptyAsNil(s), nil
	case FieldKindDate:
		s, err := entryString(path, nil, v, maxEntryTextLen, true)
		if err != nil || s == nil {
			return s, err
		}
		if !validPartialDate(s.(string)) {
			return nil, InvalidField(path, nil, "must be a date written YYYY, YYYY-MM or YYYY-MM-DD")
		}
		return s, nil
	case FieldKindURL:
		s, err := entryString(path, nil, v, maxEntryURLLen, true)
		if err != nil || s == nil {
			return s, err
		}
		u, perr := url.Parse(s.(string))
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, InvalidField(path, nil, "must be an absolute http or https URL")
		}
		return s, nil
	case FieldKindEnum:
		s, err := entryString(path, nil, v, maxEntryTextLen, true)
		if err != nil || s == nil {
			return s, err
		}
		if !slices.Contains(f.EnumValues, s.(string)) {
			return nil, InvalidField(path, nil, "must be one of %s", strings.Join(f.EnumValues, ", "))
		}
		return s, nil
	case FieldKindList:
		items, ok := v.([]any)
		if !ok {
			return nil, InvalidField(path, nil, "must be a list")
		}
		if len(items) > maxEntryListItems {
			return nil, InvalidField(path, nil, "must have at most %d items", maxEntryListItems)
		}
		if len(items) == 0 {
			return nil, nil
		}
		out := make([]any, 0, len(items))
		for i, item := range items {
			s, err := entryString(path, &i, item, maxEntryListItemLen, true)
			if err != nil {
				return nil, err
			}
			if s == nil {
				return nil, InvalidField(path, &i, "must not be empty")
			}
			out = append(out, s)
		}
		return out, nil
	case FieldKindHighlights:
		return normalizeHighlights(path, v)
	}
	return nil, fmt.Errorf("field %s has unknown kind %q", path, f.Kind)
}

// entryString trims a string value; it returns nil (not "") for an empty result.
func entryString(path string, index *int, v any, maxLen int, singleLine bool) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, InvalidField(path, index, "must be text")
	}
	s = strings.TrimSpace(s)
	if singleLine && strings.ContainsAny(s, "\r\n") {
		return nil, InvalidField(path, index, "must be a single line")
	}
	if utf8.RuneCountInString(s) > maxLen {
		return nil, InvalidField(path, index, "must be at most %d characters", maxLen)
	}
	return emptyAsNil(s), nil
}

func emptyAsNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func normalizeHighlights(path string, v any) (any, error) {
	items, ok := v.([]any)
	if !ok {
		return nil, InvalidField(path, nil, "must be a list")
	}
	if err := CheckHighlightCount(items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]any, 0, len(items))
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, InvalidField(path, &i, "must be an object with text")
		}
		for _, key := range slices.Sorted(maps.Keys(m)) {
			if key != "id" && key != "text" {
				return nil, unsupportedField(path+"."+key, &i)
			}
		}
		id := ""
		if rawID, present := m["id"]; present && rawID != nil {
			s, ok := rawID.(string)
			if !ok {
				return nil, InvalidField(path+".id", &i, "must be a UUID")
			}
			if s = strings.TrimSpace(s); s != "" {
				parsed, err := uuid.Parse(s)
				if err != nil {
					return nil, InvalidField(path+".id", &i, "must be a UUID")
				}
				id = parsed.String()
				if seen[id] {
					return nil, InvalidField(path+".id", &i, "repeats an earlier highlight")
				}
				seen[id] = true
			}
		}
		text, err := entryString(path+".text", &i, m["text"], maxHighlightLen, true)
		if err != nil {
			return nil, err
		}
		if text == nil {
			return nil, InvalidField(path+".text", &i, "is required")
		}
		out = append(out, map[string]any{"id": id, "text": text})
	}
	return out, nil
}

// CheckHighlightCount applies the per-entry limit to a sent or merged highlight list.
func CheckHighlightCount(items []any) error {
	if len(items) > maxHighlights {
		return InvalidField("data.highlights", nil, "must have at most %d items", maxHighlights)
	}
	return nil
}

// validPartialDate accepts YYYY, YYYY-MM and YYYY-MM-DD with a real calendar month and day.
func validPartialDate(s string) bool {
	layout := ""
	switch len(s) {
	case 4:
		layout = "2006"
	case 7:
		layout = "2006-01"
	case 10:
		layout = "2006-01-02"
	default:
		return false
	}
	for i, r := range s {
		if (i == 4 || i == 7) && r == '-' {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	// time.Parse rejects month 13 and day 30 of February, so it also checks the calendar.
	_, err := time.Parse(layout, s)
	return err == nil
}

// isEmptyValue reports the contract's absent values (rest-routes 4.3): null, a blank string or
// an empty array, whatever kind the field is.
func isEmptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	}
	return false
}

// CheckCustomNumbers applies profile-snapshot.v1 section 2.4 to raw number tokens under path.
func CheckCustomNumbers(path string, v any) error {
	switch t := v.(type) {
	case json.Number:
		s := string(t)
		// ParseFloat reports ErrRange both for overflow (±Inf, rejected) and for underflow (0, accepted).
		if f, err := strconv.ParseFloat(s, 64); errors.Is(err, strconv.ErrRange) && f != 0 {
			return InvalidField(path, nil, "number is out of range")
		} else if err != nil && !errors.Is(err, strconv.ErrRange) {
			return InvalidField(path, nil, "is not a number")
		}
		if !strings.ContainsAny(s, ".eE") {
			n, err := strconv.ParseInt(strings.TrimPrefix(s, "-"), 10, 64)
			if err != nil || n > maxSafeInteger {
				return InvalidField(path, nil, "integer is too large to store exactly")
			}
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(t)) {
			if err := CheckCustomNumbers(path+"."+k, t[k]); err != nil {
				return err
			}
		}
	case []any:
		for _, el := range t {
			if err := CheckCustomNumbers(path, el); err != nil {
				return err
			}
		}
	}
	return nil
}
