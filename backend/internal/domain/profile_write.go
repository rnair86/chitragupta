package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// AddOrUpdateProfileEntryTool is the MCP tool name of the single entry write (profile-write.v1 section 2).
const AddOrUpdateProfileEntryTool = "add_or_update_profile_entry"

// BatchUpsertProfileEntriesTool is the MCP tool name of the batch write (profile-write.v1 section 3).
const BatchUpsertProfileEntriesTool = "batch_upsert_profile_entries"

// The list caps of one batch call (profile-write.v1 section 3).
const (
	maxBatchSections = 50
	maxBatchEntries  = 200
	// maxBasicsItems caps basics.links and basics.summary_variants (profile-write.v1 section 7.1).
	maxBasicsItems = 20
)

// refPattern is the form of a request-local section name (profile-write.v1 section 3.2).
var refPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// ProfileWriteSchemaVersion is the profile write input version this server accepts (profile-write.v1 section 1).
const ProfileWriteSchemaVersion = 1

// SectionWrite is one section to rename or create that passed the shape checks. SectionID and
// ExpectedVersion are set on a rename, Ref on a create. Title is trimmed.
type SectionWrite struct {
	SectionID       string
	ExpectedVersion int
	Ref             string
	Title           string
}

// EntryWrite is one entry to create or update that passed the shape checks. A create has SectionID,
// or in a batch SectionRef. EntryID, ExpectedVersion, RemoveHighlightIDs and SentHighlights are set
// on an update. DisplayStyle is "" and IsFeatured nil when the caller left them out.
type EntryWrite struct {
	SectionID          string
	SectionRef         string
	EntryID            string
	ExpectedVersion    int
	Data               map[string]any
	RemoveHighlightIDs []string
	SentHighlights     []SentHighlight
	DisplayStyle       string
	IsFeatured         *bool
}

// EntryWriteRequest is an add_or_update_profile_entry call that passed every check that needs no
// stored data. IdempotencyKey and RequestHash are "" when the caller sent no key.
type EntryWriteRequest struct {
	IdempotencyKey string
	RequestHash    string
	EntryWrite
}

// BasicsWrite is the basics of a batch that passed the shape checks (profile-write.v1 section 3.1).
// Values are as sent; the app applies the rules PUT /profile/basics shares. SentVariants lists the
// summary variants that carry an ID, lowercased.
type BasicsWrite struct {
	ExpectedVersion int
	Name            string
	Title           string
	Email           string
	Phone           string
	Location        Location
	Links           []Link
	SummaryVariants []SummaryVariant
	SentVariants    []SentVariant
	Custom          map[string]any
}

// SentVariant is a summary variant ID a batch sent, at its position in basics.summary_variants.
type SentVariant struct {
	Index int
	ID    string
}

// BatchWriteRequest is a batch_upsert_profile_entries call that passed every check that needs no
// stored data. Basics is nil when the caller sent none.
type BatchWriteRequest struct {
	IdempotencyKey string
	RequestHash    string
	Basics         *BasicsWrite
	Sections       []SectionWrite
	Entries        []EntryWrite
}

var entryItemKeys = []string{
	"section_id", "entry_id", "expected_version", "data", "remove_highlight_ids", "display_style", "is_featured",
}

var (
	profileEntryKeys = append([]string{"schema_version", "idempotency_key"}, entryItemKeys...)
	batchKeys        = []string{"schema_version", "idempotency_key", "basics", "sections", "entries"}
	batchEntryKeys   = append([]string{"section_ref"}, entryItemKeys...)
	sectionItemKeys  = []string{"section_id", "expected_version", "ref", "title"}
)

// ParseEntryWrite runs the shape and duplicate steps of profile-write.v1 section 4.1 and reports the
// first failure.
func ParseEntryWrite(raw []byte) (EntryWriteRequest, error) {
	var req EntryWriteRequest
	args, key, err := parseWriteArgs(raw, profileEntryKeys)
	if err != nil {
		return req, err
	}
	req.IdempotencyKey = key
	if req.EntryWrite, err = parseEntryItem(args); err != nil {
		return req, err
	}
	if err := req.checkDuplicateHighlights(); err != nil {
		return req, err
	}
	req.RequestHash = keyedHash(AddOrUpdateProfileEntryTool, key, args)
	return req, nil
}

// ParseBatchWrite runs the shape and duplicate steps of profile-write.v1 section 4.1 over a batch and
// reports the first failure. Every item's shape is checked before any duplicate. checkBasics applies
// the value rules of basics, which belong to the same step; it is called only when basics is sent.
func ParseBatchWrite(raw []byte, checkBasics func(BasicsWrite) error) (BatchWriteRequest, error) {
	var req BatchWriteRequest
	args, key, err := parseWriteArgs(raw, batchKeys)
	if err != nil {
		return req, err
	}
	req.IdempotencyKey = key

	sections, err := batchList(args, "sections", maxBatchSections)
	if err != nil {
		return req, err
	}
	entries, err := batchList(args, "entries", maxBatchEntries)
	if err != nil {
		return req, err
	}
	basics, hasBasics := args["basics"]
	if !hasBasics && len(sections) == 0 && len(entries) == 0 {
		return req, InvalidField("entries", nil, "Send basics, sections or entries")
	}
	if hasBasics {
		parsed, err := parseBasics(basics)
		if err != nil {
			return req, err
		}
		req.Basics = &parsed
	}
	if req.Sections, err = parseBatchItems(sections, "sections", sectionItemKeys, parseSectionItem); err != nil {
		return req, err
	}
	if req.Entries, err = parseBatchItems(entries, "entries", batchEntryKeys, parseEntryItem); err != nil {
		return req, err
	}

	if req.Basics != nil {
		if err := checkBasics(*req.Basics); err != nil {
			return req, err
		}
	}

	if err := req.checkDuplicates(); err != nil {
		return req, err
	}
	req.RequestHash = keyedHash(BatchUpsertProfileEntriesTool, key, args)
	return req, nil
}

var (
	basicsKeys   = []string{"expected_version", "name", "title", "email", "phone", "location", "links", "summary_variants", "custom"}
	locationKeys = []string{"address", "postalCode", "city", "region", "countryCode"}
	linkKeys     = []string{"label", "url"}
	variantKeys  = []string{"id", "name", "headline", "summary"}
)

// parseBasics checks the shape of the basics object. Every field is required, so nothing is cleared by
// leaving it out.
func parseBasics(v any) (BasicsWrite, error) {
	var out BasicsWrite
	obj, err := basicsObject("basics", v, basicsKeys)
	if err != nil {
		return out, err
	}
	version, present := obj["expected_version"]
	if !present {
		return out, InvalidField("basics.expected_version", nil, "is required")
	}
	f, ok := WholeNumber(version)
	if !ok || f < 0 || f > maxSafeInteger {
		return out, InvalidField("basics.expected_version", nil, "must be a whole number of 0 or more")
	}
	out.ExpectedVersion = int(f)

	if err := textFields(obj, "basics", map[string]*string{
		"name": &out.Name, "title": &out.Title, "email": &out.Email, "phone": &out.Phone,
	}, []string{"name", "title", "email", "phone"}, nil); err != nil {
		return out, err
	}

	sentLocation, present := obj["location"]
	if !present {
		return out, InvalidField("basics.location", nil, "is required")
	}
	location, err := basicsObject("basics.location", sentLocation, locationKeys)
	if err != nil {
		return out, err
	}
	l := &out.Location
	if err := textFields(location, "basics.location", map[string]*string{
		"address": &l.Address, "postalCode": &l.PostalCode, "city": &l.City, "region": &l.Region, "countryCode": &l.CountryCode,
	}, nil, locationKeys); err != nil {
		return out, err
	}

	links, err := requiredList(obj, "links", "basics.links", maxBasicsItems)
	if err != nil {
		return out, err
	}
	out.Links = make([]Link, len(links))
	for i, item := range links {
		at := "basics.links[" + strconv.Itoa(i) + "]"
		link, err := basicsObject(at, item, linkKeys)
		if err != nil {
			return out, err
		}
		if err := textFields(link, at, map[string]*string{
			"label": &out.Links[i].Label, "url": &out.Links[i].URL,
		}, linkKeys, nil); err != nil {
			return out, err
		}
	}

	variants, err := requiredList(obj, "summary_variants", "basics.summary_variants", maxBasicsItems)
	if err != nil {
		return out, err
	}
	out.SummaryVariants = make([]SummaryVariant, len(variants))
	for i, item := range variants {
		at := "basics.summary_variants[" + strconv.Itoa(i) + "]"
		variant, err := basicsObject(at, item, variantKeys)
		if err != nil {
			return out, err
		}
		s := &out.SummaryVariants[i]
		if err := textFields(variant, at, map[string]*string{
			"id": &s.ID, "name": &s.Name, "headline": &s.Headline, "summary": &s.Summary,
		}, []string{"name", "summary"}, []string{"id", "headline"}); err != nil {
			return out, err
		}
		// Only a left-out id creates. PUT /profile/basics also takes a blank one, but the tool's
		// schema does not (profile-write.v1 section 7.1).
		if _, present := variant["id"]; present {
			if !uuidPattern.MatchString(s.ID) {
				return out, InvalidField(at+".id", nil, "must be a UUID")
			}
			out.SentVariants = append(out.SentVariants, SentVariant{Index: i, ID: strings.ToLower(s.ID)})
		}
	}

	custom, present := obj["custom"]
	if !present {
		return out, InvalidField("basics.custom", nil, "is required")
	}
	if out.Custom, ok = custom.(map[string]any); !ok {
		return out, InvalidField("basics.custom", nil, "must be a JSON object")
	}
	return out, nil
}

// basicsObject reads the object at path, whose keys must all be in keys.
func basicsObject(path string, v any, keys []string) (map[string]any, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, InvalidField(path, nil, "must be an object")
	}
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		if !slices.Contains(keys, key) {
			return nil, InvalidField(path+"."+key, nil, "Unknown field")
		}
	}
	return obj, nil
}

// textFields fills dest from the string fields of obj, the required ones first.
func textFields(obj map[string]any, path string, dest map[string]*string, required, optional []string) error {
	for i, key := range slices.Concat(required, optional) {
		v, present := obj[key]
		if !present {
			if i < len(required) {
				return InvalidField(path+"."+key, nil, "is required")
			}
			continue
		}
		s, ok := v.(string)
		if !ok {
			return InvalidField(path+"."+key, nil, "must be text")
		}
		*dest[key] = s
	}
	return nil
}

// batchList returns the array at args[list], empty when it is absent.
func batchList(args map[string]any, list string, limit int) ([]any, error) {
	if _, present := args[list]; !present {
		return nil, nil
	}
	return requiredList(args, list, list, limit)
}

// parseBatchItems checks the shape of every item of one batch list.
func parseBatchItems[T any](items []any, list string, keys []string, parse func(map[string]any) (T, error)) ([]T, error) {
	var parsed []T
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, InvalidField(list, &i, "must be an object")
		}
		if err := checkKeys(obj, keys); err != nil {
			return nil, AtBatchIndex(err, list, i)
		}
		value, err := parse(obj)
		if err != nil {
			return nil, AtBatchIndex(err, list, i)
		}
		parsed = append(parsed, value)
	}
	return parsed, nil
}

// checkDuplicates is step 4 of profile-write.v1 section 4.1: repeated refs, section IDs, entry IDs
// and highlights, and a section_ref that no create item declares.
func (req *BatchWriteRequest) checkDuplicates() error {
	refs := map[string]bool{}
	for i, section := range req.Sections {
		if section.Ref != "" {
			if refs[section.Ref] {
				return AtBatchIndex(InvalidField("ref", nil, "repeats an earlier section"), "sections", i)
			}
			refs[section.Ref] = true
		}
	}
	renamed := map[string]bool{}
	for i, section := range req.Sections {
		if section.SectionID != "" {
			if renamed[section.SectionID] {
				return AtBatchIndex(InvalidField("section_id", nil, "repeats an earlier section"), "sections", i)
			}
			renamed[section.SectionID] = true
		}
	}
	updated := map[string]bool{}
	for i, entry := range req.Entries {
		if entry.EntryID != "" {
			if updated[entry.EntryID] {
				return AtBatchIndex(InvalidField("entry_id", nil, "repeats an earlier entry"), "entries", i)
			}
			updated[entry.EntryID] = true
		}
		if entry.SectionRef != "" && !refs[entry.SectionRef] {
			return AtBatchIndex(InvalidField("section_ref", nil, "names no section created in this request"), "entries", i)
		}
		if err := entry.checkDuplicateHighlights(); err != nil {
			return AtBatchIndex(err, "entries", i)
		}
	}
	return nil
}

// parseSectionItem checks the shape of one sections item: a rename or a create.
func parseSectionItem(args map[string]any) (SectionWrite, error) {
	var req SectionWrite
	id, rename := args["section_id"]
	ref, create := args["ref"]
	switch {
	case rename && create:
		return req, InvalidField("ref", nil, "is not allowed together with section_id")
	case rename:
		value, err := uuidValue("section_id", id)
		if err != nil {
			return req, err
		}
		req.SectionID = strings.ToLower(value)
		v, present := args["expected_version"]
		if !present {
			return req, InvalidField("expected_version", nil, "is required")
		}
		if req.ExpectedVersion, err = positiveInt("expected_version", v); err != nil {
			return req, err
		}
	case create:
		if _, present := args["expected_version"]; present {
			return req, InvalidField("expected_version", nil, "is not allowed when creating a section")
		}
		var err error
		if req.Ref, err = refValue("ref", ref); err != nil {
			return req, err
		}
	default:
		return req, InvalidField("section_id", nil, "Send section_id to rename or ref to create")
	}

	v, present := args["title"]
	if !present {
		return req, InvalidField("title", nil, "is required")
	}
	title, ok := v.(string)
	if !ok {
		return req, InvalidField("title", nil, "must be text")
	}
	var err error
	req.Title, err = SectionTitle("title", nil, title)
	return req, err
}

func refValue(field string, v any) (string, error) {
	s, ok := v.(string)
	if !ok || !refPattern.MatchString(s) {
		return "", InvalidField(field, nil, "must be 1 to 64 characters from A-Z a-z 0-9 . _ : -")
	}
	return s, nil
}

// parseWriteArgs decodes a profile write's arguments, checks its schema version and top-level keys
// and returns its idempotency key.
func parseWriteArgs(raw []byte, keys []string) (map[string]any, string, error) {
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return nil, "", invalidArguments()
	}
	if err := checkSchemaVersion(args, ProfileWriteSchemaVersion); err != nil {
		return nil, "", err
	}
	if err := checkKeys(args, keys); err != nil {
		return nil, "", err
	}
	key, err := idempotencyKey(args)
	return args, key, err
}

func checkKeys(obj map[string]any, allowed []string) error {
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		if !slices.Contains(allowed, key) {
			// An empty name would leave the error's field empty, so it is shown quoted.
			return InvalidField(cmp.Or(key, `""`), nil, "Unknown field")
		}
	}
	return nil
}

// keyedHash is the request hash of a keyed call. Hashing fails only on a number beyond float64 in
// data, which data validation refuses in its own later step. Until then the empty hash matches no
// stored record.
func keyedHash(tool, key string, args map[string]any) string {
	if key == "" {
		return ""
	}
	hash, _ := requestHash(tool, args)
	return hash
}

// parseEntryItem checks the shape of one entry's fields.
func parseEntryItem(args map[string]any) (EntryWrite, error) {
	var req EntryWrite
	if _, update := args["entry_id"]; update {
		if err := req.parseUpdateTarget(args); err != nil {
			return req, err
		}
	} else if err := req.parseCreateTarget(args); err != nil {
		return req, err
	}

	v, present := args["data"]
	if !present {
		return req, InvalidField("data", nil, "is required")
	}
	var ok bool
	if req.Data, ok = v.(map[string]any); !ok {
		return req, InvalidField("data", nil, "must be a JSON object")
	}

	if v, present := args["remove_highlight_ids"]; present {
		ids, err := parseRemovedHighlights(v)
		if err != nil {
			return req, err
		}
		req.RemoveHighlightIDs = ids
	}
	if v, present := args["display_style"]; present {
		if req.DisplayStyle, ok = v.(string); !ok || (req.DisplayStyle != "full" && req.DisplayStyle != "compact") {
			return req, InvalidField("display_style", nil, "must be one of full, compact")
		}
	}
	if v, present := args["is_featured"]; present {
		featured, ok := v.(bool)
		if !ok {
			return req, InvalidField("is_featured", nil, "must be true or false")
		}
		req.IsFeatured = &featured
	}
	if req.EntryID != "" {
		if err := req.parseSentHighlights(); err != nil {
			return req, err
		}
	}
	return req, nil
}

func (req *EntryWrite) parseCreateTarget(args map[string]any) error {
	for _, key := range []string{"expected_version", "remove_highlight_ids"} {
		if _, present := args[key]; present {
			return InvalidField(key, nil, "is not allowed when creating an entry")
		}
	}
	v, present := args["section_id"]
	if ref, byRef := args["section_ref"]; byRef {
		if present {
			return InvalidField("section_ref", nil, "is not allowed together with section_id")
		}
		var err error
		req.SectionRef, err = refValue("section_ref", ref)
		return err
	}
	if !present {
		return InvalidField("section_id", nil, "is required")
	}
	id, err := uuidValue("section_id", v)
	req.SectionID = strings.ToLower(id)
	return err
}

func (req *EntryWrite) parseUpdateTarget(args map[string]any) error {
	for _, key := range []string{"section_id", "section_ref"} {
		if _, present := args[key]; present {
			return InvalidField(key, nil, "is not allowed when updating an entry")
		}
	}
	id, err := uuidValue("entry_id", args["entry_id"])
	if err != nil {
		return err
	}
	req.EntryID = strings.ToLower(id)
	v, present := args["expected_version"]
	if !present {
		return InvalidField("expected_version", nil, "is required")
	}
	req.ExpectedVersion, err = positiveInt("expected_version", v)
	return err
}

func parseRemovedHighlights(v any) ([]string, error) {
	const field = "remove_highlight_ids"
	items, ok := v.([]any)
	if !ok {
		return nil, InvalidField(field, nil, "must be a list")
	}
	if len(items) > maxHighlights {
		return nil, InvalidField(field, nil, "must have at most %d items", maxHighlights)
	}
	ids := make([]string, 0, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok || !uuidPattern.MatchString(s) {
			return nil, InvalidField(field, &i, "must be a UUID")
		}
		ids = append(ids, strings.ToLower(s))
	}
	return ids, nil
}

func (req *EntryWrite) checkDuplicateHighlights() error {
	removed := map[string]bool{}
	for i, id := range req.RemoveHighlightIDs {
		if removed[id] {
			return InvalidField("remove_highlight_ids", &i, "repeats an earlier highlight")
		}
		removed[id] = true
	}
	sent := map[string]bool{}
	for _, h := range req.SentHighlights {
		if sent[h.ID] {
			return InvalidField("data.highlights.id", &h.Index, "repeats an earlier highlight")
		}
		if removed[h.ID] {
			return InvalidField("data.highlights.id", &h.Index, "is also in remove_highlight_ids")
		}
		sent[h.ID] = true
	}
	return nil
}

// SentHighlight is a highlight ID an update sent, at its position in data.highlights.
type SentHighlight struct {
	Index int
	ID    string
}

// parseSentHighlights caps data.highlights before anything looks its IDs up, and reads them in the
// form ValidateEntryData stores. A null or blank id marks a new highlight, as it does there. A list
// or item of the wrong shape is left for that validation to report.
func (req *EntryWrite) parseSentHighlights() error {
	items, _ := req.Data["highlights"].([]any)
	if err := CheckHighlightCount(items); err != nil {
		return err
	}
	for i, item := range items {
		h, _ := item.(map[string]any)
		if h["id"] == nil {
			continue
		}
		s, ok := h["id"].(string)
		s = strings.TrimSpace(s)
		if ok && s == "" {
			continue
		}
		if !ok || !uuidPattern.MatchString(s) {
			return InvalidField("data.highlights.id", &i, "must be a UUID")
		}
		req.SentHighlights = append(req.SentHighlights, SentHighlight{Index: i, ID: strings.ToLower(s)})
	}
	return nil
}

// EntryWriteResult is the structured content of add_or_update_profile_entry (profile-write.v1 section 5).
type EntryWriteResult struct {
	Revision *WrittenRevision `json:"revision"`
	Entry    EntryResult      `json:"entry"`
}

// WrittenRevision names the profile revision a write appended.
type WrittenRevision struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// BatchWriteResult is the structured content of batch_upsert_profile_entries (profile-write.v1
// section 5).
type BatchWriteResult struct {
	Revision *WrittenRevision   `json:"revision"`
	Basics   *BasicsResult      `json:"basics,omitempty"`
	Sections []SectionResult    `json:"sections"`
	Entries  []BatchEntryResult `json:"entries"`
}

// BasicsResult reports the basics of a batch. SummaryVariantIDs are in stored order.
type BasicsResult struct {
	Outcome           string   `json:"outcome"`
	Version           int      `json:"version"`
	SummaryVariantIDs []string `json:"summary_variant_ids"`
}

// SectionResult names a written section at its position in the request's sections. Ref is set on a
// create only.
type SectionResult struct {
	Index     int    `json:"index"`
	Ref       string `json:"ref,omitempty"`
	SectionID string `json:"section_id"`
	Slug      string `json:"slug"`
	Version   int    `json:"version"`
	Outcome   string `json:"outcome"`
}

// BatchEntryResult is an entry result at its position in the request's entries.
type BatchEntryResult struct {
	Index int `json:"index"`
	EntryResult
}

// EntryResult names a written entry. It carries no profile text.
type EntryResult struct {
	EntryID      string   `json:"entry_id"`
	SectionID    string   `json:"section_id"`
	Version      int      `json:"version"`
	Outcome      string   `json:"outcome"`
	HighlightIDs []string `json:"highlight_ids"`
}
