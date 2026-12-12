package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// Limits from rest-routes 4.2.
const (
	maxNameLen        = 200
	maxEmailLen       = 254
	maxPhoneLen       = 50
	maxLocationLen    = 200
	maxLinks          = 20
	maxLinkLabelLen   = 100
	maxLinkURLLen     = 2048
	maxVariants       = 20
	maxVariantNameLen = 100
	maxHeadlineLen    = 200
	maxSummaryLen     = 10_000
	maxMonogramLen    = 4
	maxSafeInteger    = 1<<53 - 1
)

var countryCodePattern = regexp.MustCompile(`^[A-Za-z]{2}$`)

func invalidBasics(field string, index *int, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return fmt.Errorf("validating basics %s: %w %w", field, domain.ErrInvalidInput, &domain.Error{
		Code:    "invalid_input",
		Message: "Some fields are not valid",
		Details: []domain.Detail{{Field: field, Index: index, Message: msg}},
	})
}

// singleLine trims a one-line field and checks its length in characters.
func singleLine(field string, index *int, value string, maxLen int, required bool) (string, error) {
	v := strings.TrimSpace(value)
	if strings.ContainsAny(v, "\r\n") {
		return "", invalidBasics(field, index, "must be a single line")
	}
	if required && v == "" {
		return "", invalidBasics(field, index, "is required")
	}
	if n := utf8.RuneCountInString(v); n > maxLen {
		return "", invalidBasics(field, index, "must be at most %d characters", maxLen)
	}
	return v, nil
}

// normalizeBasics trims and checks one basics save and assigns IDs to new summary variants.
func normalizeBasics(userID string, in BasicsInput) (domain.ProfileBasics, error) {
	out := domain.ProfileBasics{UserID: userID}
	var err error
	if out.Name, err = singleLine("name", nil, in.Name, maxNameLen, false); err != nil {
		return out, err
	}
	if out.Title, err = singleLine("title", nil, in.Title, maxNameLen, false); err != nil {
		return out, err
	}
	if out.Email, err = singleLine("email", nil, in.Email, maxEmailLen, false); err != nil {
		return out, err
	}
	if out.Email != "" {
		local, domainPart, ok := strings.Cut(out.Email, "@")
		if !ok || local == "" || domainPart == "" || strings.Contains(domainPart, "@") {
			return out, invalidBasics("email", nil, "must look like name@example.com")
		}
	}
	if out.Phone, err = singleLine("phone", nil, in.Phone, maxPhoneLen, false); err != nil {
		return out, err
	}

	loc := []struct {
		field string
		in    string
		out   *string
	}{
		{"location.address", in.Location.Address, &out.Location.Address},
		{"location.postalCode", in.Location.PostalCode, &out.Location.PostalCode},
		{"location.city", in.Location.City, &out.Location.City},
		{"location.region", in.Location.Region, &out.Location.Region},
		{"location.countryCode", in.Location.CountryCode, &out.Location.CountryCode},
	}
	for _, l := range loc {
		if *l.out, err = singleLine(l.field, nil, l.in, maxLocationLen, false); err != nil {
			return out, err
		}
	}
	if cc := out.Location.CountryCode; cc != "" {
		if !countryCodePattern.MatchString(cc) {
			return out, invalidBasics("location.countryCode", nil, "must be a two-letter country code")
		}
		out.Location.CountryCode = strings.ToUpper(cc)
	}

	if len(in.Links) > maxLinks {
		return out, invalidBasics("links", nil, "must have at most %d items", maxLinks)
	}
	out.Links = make([]domain.Link, 0, len(in.Links))
	for i, l := range in.Links {
		label, err := singleLine("links.label", &i, l.Label, maxLinkLabelLen, true)
		if err != nil {
			return out, err
		}
		raw, err := singleLine("links.url", &i, l.URL, maxLinkURLLen, true)
		if err != nil {
			return out, err
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return out, invalidBasics("links.url", &i, "must be an absolute http or https URL")
		}
		out.Links = append(out.Links, domain.Link{Label: label, URL: raw})
	}

	if len(in.SummaryVariants) > maxVariants {
		return out, invalidBasics("summary_variants", nil, "must have at most %d items", maxVariants)
	}
	out.SummaryVariants = make([]domain.SummaryVariant, 0, len(in.SummaryVariants))
	seen := make(map[string]bool, len(in.SummaryVariants))
	for i, v := range in.SummaryVariants {
		id := strings.TrimSpace(v.ID)
		if id == "" {
			id = domain.NewID()
		} else if parsed, err := uuid.Parse(id); err != nil {
			return out, invalidBasics("summary_variants.id", &i, "must be a UUID")
		} else {
			id = parsed.String()
		}
		if seen[id] {
			return out, invalidBasics("summary_variants.id", &i, "repeats an earlier variant")
		}
		seen[id] = true
		name, err := singleLine("summary_variants.name", &i, v.Name, maxVariantNameLen, true)
		if err != nil {
			return out, err
		}
		headline, err := singleLine("summary_variants.headline", &i, v.Headline, maxHeadlineLen, false)
		if err != nil {
			return out, err
		}
		summary := strings.TrimSpace(strings.ReplaceAll(v.Summary, "\r\n", "\n"))
		if summary == "" {
			return out, invalidBasics("summary_variants.summary", &i, "is required")
		}
		if utf8.RuneCountInString(summary) > maxSummaryLen {
			return out, invalidBasics("summary_variants.summary", &i, "must be at most %d characters", maxSummaryLen)
		}
		out.SummaryVariants = append(out.SummaryVariants, domain.SummaryVariant{ID: id, Name: name, Headline: headline, Summary: summary})
	}

	if out.Custom, err = decodeCustom(in.Custom); err != nil {
		return out, err
	}
	for _, key := range []string{"seeking", "monogram"} {
		if v, ok := out.Custom[key]; ok {
			s, isString := v.(string)
			if !isString {
				return out, invalidBasics("custom."+key, nil, "must be text")
			}
			if key == "monogram" && utf8.RuneCountInString(s) > maxMonogramLen {
				return out, invalidBasics("custom.monogram", nil, "must be at most %d characters", maxMonogramLen)
			}
		}
	}
	if err := checkCustomNumbers("custom", out.Custom); err != nil {
		return out, err
	}
	return out, nil
}

// decodeCustom decodes the custom object keeping number tokens as written. Missing input means {}.
func decodeCustom(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, invalidBasics("custom", nil, "must be a JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, invalidBasics("custom", nil, "must be a single JSON object")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, invalidBasics("custom", nil, "must be a JSON object")
	}
	return m, nil
}

// checkCustomNumbers applies profile-snapshot.v1 section 2.4 to raw number tokens.
func checkCustomNumbers(path string, v any) error {
	switch t := v.(type) {
	case json.Number:
		s := string(t)
		// ParseFloat reports ErrRange both for overflow (±Inf, rejected) and for underflow (0, accepted).
		if f, err := strconv.ParseFloat(s, 64); errors.Is(err, strconv.ErrRange) && f != 0 {
			return invalidBasics(path, nil, "number is out of range")
		} else if err != nil && !errors.Is(err, strconv.ErrRange) {
			return invalidBasics(path, nil, "is not a number")
		}
		if !strings.ContainsAny(s, ".eE") {
			n, err := strconv.ParseInt(strings.TrimPrefix(s, "-"), 10, 64)
			if err != nil || n > maxSafeInteger {
				return invalidBasics(path, nil, "integer is too large to store exactly")
			}
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(t)) {
			if err := checkCustomNumbers(path+"."+k, t[k]); err != nil {
				return err
			}
		}
	case []any:
		for _, el := range t {
			if err := checkCustomNumbers(path, el); err != nil {
				return err
			}
		}
	}
	return nil
}
