package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const profilePath = testBase + "/api/v1/profile"

type entryDTO struct {
	ID           string         `json:"id"`
	Data         map[string]any `json:"data"`
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	SortOrder    int            `json:"sort_order"`
	Version      int            `json:"version"`
	UpdatedAt    string         `json:"updated_at"`
}

func entriesPath(sectionID string) string {
	return profilePath + "/sections/" + sectionID + "/entries"
}

func entryPath(entryID string) string { return profilePath + "/entries/" + entryID }

func deletePath(entryID string, version int) string {
	return entryPath(entryID) + "?expected_version=" + strconv.Itoa(version)
}

func getProfileDTO(t *testing.T, env *authTestEnv, cookie *http.Cookie) (profileDTO, string) {
	t.Helper()
	w := doJSON(env.handler, http.MethodGet, profilePath, "", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /profile = %d %s", w.Code, w.Body)
	}
	var p profileDTO
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p, w.Body.String()
}

func sectionBySlug(t *testing.T, p profileDTO, slug string) string {
	t.Helper()
	for _, s := range p.Sections {
		if s.Slug == slug {
			return s.ID
		}
	}
	t.Fatalf("no section %s", slug)
	return ""
}

func decodeEntry(t *testing.T, body []byte) entryDTO {
	t.Helper()
	var e entryDTO
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("decoding entry: %v: %s", err, body)
	}
	return e
}

func decodeError(t *testing.T, body []byte) errorEnvelope {
	t.Helper()
	var e errorEnvelope
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("decoding error: %v: %s", err, body)
	}
	return e
}

func highlightIDList(t *testing.T, e entryDTO) []string {
	t.Helper()
	raw, _ := e.Data["highlights"].([]any)
	ids := make([]string, 0, len(raw))
	for _, h := range raw {
		id, _ := h.(map[string]any)["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

func TestGetProfileIncludesFieldDefinitions(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := activeMember(t, env, "fielddefs")
	w := doJSON(env.handler, http.MethodGet, profilePath, "", nil, cookie)
	var body struct {
		FieldDefinitions []struct {
			EntryType string `json:"entry_type"`
			Fields    []struct {
				Key        string   `json:"key"`
				Label      string   `json:"label"`
				Kind       string   `json:"kind"`
				Required   bool     `json:"required"`
				EnumValues []string `json:"enum_values"`
			} `json:"fields"`
		} `json:"field_definitions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.FieldDefinitions) != 11 || body.FieldDefinitions[0].EntryType != "work" || body.FieldDefinitions[10].EntryType != "generic" {
		t.Fatalf("field_definitions = %+v", body.FieldDefinitions)
	}
	work := body.FieldDefinitions[0].Fields
	if work[0].Key != "name" || !work[0].Required || work[0].Kind != "text" || work[0].Label != "Company" {
		t.Errorf("work name field = %+v", work[0])
	}
	if work[2].Key != "employment_type" || work[2].Kind != "enum" || len(work[2].EnumValues) != 7 || work[2].EnumValues[0] != "full_time" {
		t.Errorf("work employment_type field = %+v", work[2])
	}
	if strings.Contains(w.Body.String(), `"enum_values":null`) || strings.Contains(w.Body.String(), `"enum_values":[]`) {
		t.Errorf("enum_values present on a non-enum field: %s", w.Body)
	}
}

func TestProfileEntryRoutesRecheckSessionInsideTheWrite(t *testing.T) {
	env, hook := newHookedAuthEnv(t)
	operations := []struct {
		name string
		run  func(env *authTestEnv, cookie *http.Cookie, work string, entry entryDTO) *httptest.ResponseRecorder
	}{
		{"create", func(env *authTestEnv, cookie *http.Cookie, work string, _ entryDTO) *httptest.ResponseRecorder {
			return doJSON(env.handler, http.MethodPost, entriesPath(work),
				`{"data":{"name":"Blocked","position":"Engineer","startDate":"2020"}}`, sameOrigin, cookie)
		}},
		{"update", func(env *authTestEnv, cookie *http.Cookie, _ string, entry entryDTO) *httptest.ResponseRecorder {
			return doJSON(env.handler, http.MethodPut, entryPath(entry.ID),
				`{"expected_version":`+strconv.Itoa(entry.Version)+`,"data":{"name":"Blocked","position":"Engineer","startDate":"2020"}}`,
				sameOrigin, cookie)
		}},
		{"delete", func(env *authTestEnv, cookie *http.Cookie, _ string, entry entryDTO) *httptest.ResponseRecorder {
			return doJSON(env.handler, http.MethodDelete, deletePath(entry.ID, entry.Version), "", sameOrigin, cookie)
		}},
	}
	for opIdx, op := range operations {
		for caseIdx, tc := range sessionAfterMiddlewareCases() {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				user, cookie := activeMember(t, env, fmt.Sprintf("entryrecheck%d%d%s", opIdx, caseIdx, op.name))
				p, _ := getProfileDTO(t, env, cookie)
				work := sectionBySlug(t, p, "work")
				w := doJSON(env.handler, http.MethodPost, entriesPath(work),
					`{"data":{"name":"Baseline","position":"Engineer","startDate":"2020"}}`, sameOrigin, cookie)
				if w.Code != http.StatusCreated {
					t.Fatalf("baseline create = %d %s", w.Code, w.Body)
				}
				entry := decodeEntry(t, w.Body.Bytes())
				beforeProfile, err := env.app.GetProfile(ctx, user.ID)
				if err != nil {
					t.Fatal(err)
				}
				beforeRevisions, err := env.app.ListProfileRevisions(ctx, user.ID, nil)
				if err != nil {
					t.Fatal(err)
				}

				tc.arm(t, env, hook, cookie)
				assertSessionAfterMiddlewareOutcome(t, op.run(env, cookie, work, entry), tc)

				afterProfile, err := env.app.GetProfile(ctx, user.ID)
				if err != nil {
					t.Fatal(err)
				}
				afterRevisions, err := env.app.ListProfileRevisions(ctx, user.ID, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(beforeProfile, afterProfile) {
					t.Errorf("profile changed after refused write: before %+v, after %+v", beforeProfile, afterProfile)
				}
				if !reflect.DeepEqual(beforeRevisions, afterRevisions) {
					t.Errorf("revisions changed after refused write: before %+v, after %+v", beforeRevisions, afterRevisions)
				}
			})
		}
	}
}

func TestEntryRoutesCreateEditDelete(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	user, cookie := activeMember(t, env, "entrymember")
	p, _ := getProfileDTO(t, env, cookie)
	work := sectionBySlug(t, p, "work")

	w := doJSON(env.handler, http.MethodPost, entriesPath(work),
		`{"data":{"name":" Example Robotics ","position":"Data Engineer","employment_type":"full_time","startDate":"2022-03",`+
			`"custom":{"ratio":1.50},"highlights":[{"text":"Cut batch time."},{"text":"Mentored two engineers."}]}}`, sameOrigin, cookie)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"ratio":1.50`) {
		t.Errorf("custom number not returned as written: %s", w.Body)
	}
	created := decodeEntry(t, w.Body.Bytes())
	ids := highlightIDList(t, created)
	if created.Version != 1 || created.Data["name"] != "Example Robotics" || len(ids) != 2 || len(ids[0]) != 36 || created.DisplayStyle != "full" {
		t.Fatalf("created = %+v", created)
	}
	firstRev, err := env.store.LatestProfileRevision(t.Context(), user.ID)
	if err != nil || !strings.Contains(firstRev.SnapshotJSON, created.ID) {
		t.Fatalf("revision after create = %+v, %v", firstRev, err)
	}

	p, _ = getProfileDTO(t, env, cookie)
	if got := p.Sections[0].Entries; len(got) != 1 || got[0].ID != created.ID {
		t.Fatalf("reloaded work entries = %+v", got)
	}

	// Edit: keep the second highlight, drop the first, add a new one.
	edit := `{"expected_version":1,"data":{"name":"Example Robotics","position":"Lead Data Engineer","startDate":"2022-03",` +
		`"highlights":[{"id":"` + ids[1] + `","text":"Mentored three engineers."},{"text":"Moved jobs to Go."}]}}`
	w = doJSON(env.handler, http.MethodPut, entryPath(created.ID), edit, sameOrigin, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	updated := decodeEntry(t, w.Body.Bytes())
	newIDs := highlightIDList(t, updated)
	if updated.Version != 2 || len(newIDs) != 2 || newIDs[0] != ids[1] || newIDs[1] == ids[0] {
		t.Fatalf("updated = %+v", updated)
	}

	// The same edit again is now stale.
	w = doJSON(env.handler, http.MethodPut, entryPath(created.ID), edit, sameOrigin, cookie)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale PUT = %d %s", w.Code, w.Body)
	}
	if e := decodeError(t, w.Body.Bytes()); e.Code != "conflict" || len(e.Details) != 1 || e.Details[0].Field != "expected_version" {
		t.Errorf("409 body = %s", w.Body)
	}

	if w = doJSON(env.handler, http.MethodDelete, deletePath(created.ID, 1), "", sameOrigin, cookie); w.Code != http.StatusConflict {
		t.Fatalf("stale DELETE = %d %s", w.Code, w.Body)
	}
	beforeDelete, _ := env.store.LatestProfileRevision(t.Context(), user.ID)
	w = doJSON(env.handler, http.MethodDelete, deletePath(created.ID, 2), "", sameOrigin, cookie)
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("DELETE = %d %q", w.Code, w.Body)
	}
	p, _ = getProfileDTO(t, env, cookie)
	if got := p.Sections[0].Entries; len(got) != 0 {
		t.Errorf("entries after delete = %+v", got)
	}
	afterDelete, _ := env.store.LatestProfileRevision(t.Context(), user.ID)
	if afterDelete.Version != beforeDelete.Version+1 || strings.Contains(afterDelete.SnapshotJSON, created.ID) ||
		!strings.Contains(beforeDelete.SnapshotJSON, created.ID) {
		t.Errorf("revisions around delete: before v%d, after v%d", beforeDelete.Version, afterDelete.Version)
	}
	if w = doJSON(env.handler, http.MethodDelete, deletePath(created.ID, 3), "", sameOrigin, cookie); w.Code != http.StatusNotFound {
		t.Errorf("second DELETE = %d %s", w.Code, w.Body)
	}
	if w = doJSON(env.handler, http.MethodPut, entryPath(created.ID), edit, sameOrigin, cookie); w.Code != http.StatusNotFound {
		t.Errorf("PUT on a deleted entry = %d %s", w.Code, w.Body)
	}
}

func TestEntryRoutesValidationEnvelope(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := activeMember(t, env, "entrybad")
	p, _ := getProfileDTO(t, env, cookie)
	work := sectionBySlug(t, p, "work")
	cases := []struct {
		name  string
		body  string
		code  string
		field string
		index int // -1 for no index
	}{
		{"unknown data key", `{"data":{"name":"A","position":"B","startDate":"2020","salary":"1"}}`, "unsupported_field", "data.salary", -1},
		{"invalid calendar date", `{"data":{"name":"A","position":"B","startDate":"2023-02-29"}}`, "invalid_input", "data.startDate", -1},
		{"invalid enum", `{"data":{"name":"A","position":"B","startDate":"2020","employment_type":"Full-time"}}`, "invalid_input", "data.employment_type", -1},
		{"missing required", `{"data":{"name":"A","startDate":"2020"}}`, "invalid_input", "data.position", -1},
		{"blank highlight", `{"data":{"name":"A","position":"B","startDate":"2020","highlights":[{"text":"x"},{"text":" "}]}}`, "invalid_input", "data.highlights.text", 1},
		{"data not an object", `{"data":"nope"}`, "invalid_input", "data", -1},
		{"missing data", `{}`, "invalid_input", "data", -1},
		{"unknown body field", `{"data":{"name":"A","position":"B","startDate":"2020"},"entry_type":"work"}`, "invalid_input", "entry_type", -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := doJSON(env.handler, http.MethodPost, entriesPath(work), tc.body, sameOrigin, cookie)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s", w.Code, w.Body)
			}
			e := decodeError(t, w.Body.Bytes())
			if e.Code != tc.code || len(e.Details) == 0 {
				t.Fatalf("body = %s", w.Body)
			}
			d := e.Details[0]
			gotIndex := -1
			if d.Index != nil {
				gotIndex = *d.Index
			}
			if d.Field != tc.field || gotIndex != tc.index {
				t.Errorf("detail = %+v (index %d), want field %q index %d; body %s", d, gotIndex, tc.field, tc.index, w.Body)
			}
		})
	}
	p, _ = getProfileDTO(t, env, cookie)
	for _, s := range p.Sections {
		if len(s.Entries) != 0 {
			t.Errorf("an invalid create was stored in %s", s.Slug)
		}
	}

	w := doJSON(env.handler, http.MethodPost, entriesPath(work), `{"data":{"name":"A","position":"B","startDate":"2020"}}`, sameOrigin, cookie)
	created := decodeEntry(t, w.Body.Bytes())
	if w = doJSON(env.handler, http.MethodPut, entryPath(created.ID), `{"data":{"name":"A","position":"B","startDate":"2020"}}`, sameOrigin, cookie); w.Code != http.StatusBadRequest {
		t.Errorf("PUT without expected_version = %d %s", w.Code, w.Body)
	}
	if w = doJSON(env.handler, http.MethodDelete, entryPath(created.ID), "", sameOrigin, cookie); w.Code != http.StatusBadRequest {
		t.Errorf("DELETE without expected_version = %d %s", w.Code, w.Body)
	}
	if w = doJSON(env.handler, http.MethodDelete, deletePath(created.ID, 0), "", sameOrigin, cookie); w.Code != http.StatusBadRequest {
		t.Errorf("DELETE with expected_version 0 = %d %s", w.Code, w.Body)
	}
}

func TestEntryRoutesIsolationAndGuards(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, owner := activeMember(t, env, "entryowner")
	_, other := activeMember(t, env, "entryother")
	p, _ := getProfileDTO(t, env, owner)
	work := sectionBySlug(t, p, "work")
	body := `{"data":{"name":"A","position":"B","startDate":"2020"}}`
	w := doJSON(env.handler, http.MethodPost, entriesPath(work), body, sameOrigin, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", w.Code, w.Body)
	}
	created := decodeEntry(t, w.Body.Bytes())
	edit := `{"expected_version":1,"data":{"name":"Taken","position":"B","startDate":"2020"}}`

	checks := []struct {
		name   string
		method string
		path   string
		body   string
		cookie *http.Cookie
		want   int
	}{
		{"other member creates in my section", http.MethodPost, entriesPath(work), body, other, http.StatusNotFound},
		{"other member edits my entry", http.MethodPut, entryPath(created.ID), edit, other, http.StatusNotFound},
		{"other member deletes my entry", http.MethodDelete, deletePath(created.ID, 1), "", other, http.StatusNotFound},
		{"unknown section", http.MethodPost, entriesPath("01960a3e-8000-7a00-8000-000000000999"), body, owner, http.StatusNotFound},
		{"no session", http.MethodPut, entryPath(created.ID), edit, nil, http.StatusUnauthorized},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			var cookies []*http.Cookie
			if c.cookie != nil {
				cookies = append(cookies, c.cookie)
			}
			w := doJSON(env.handler, c.method, c.path, c.body, sameOrigin, cookies...)
			if w.Code != c.want {
				t.Errorf("status = %d %s, want %d", w.Code, w.Body, c.want)
			}
		})
	}

	admin := env.login(t, "admin", "admin-secret-password")
	if w := doJSON(env.handler, http.MethodDelete, deletePath(created.ID, 1), "", sameOrigin, admin); w.Code != http.StatusForbidden {
		t.Errorf("admin DELETE = %d %s", w.Code, w.Body)
	}
	cross := map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}
	if w := doJSON(env.handler, http.MethodPost, entriesPath(work), body, cross, owner); w.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d %s", w.Code, w.Body)
	}

	p, _ = getProfileDTO(t, env, owner)
	if got := p.Sections[0].Entries; len(got) != 1 || got[0].Version != 1 || got[0].Data["name"] != "A" {
		t.Errorf("owner's entry changed: %+v", got)
	}
}

func TestEntryRoutesDisplayFlags(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	user, cookie := activeMember(t, env, "entryflags")
	p, _ := getProfileDTO(t, env, cookie)
	work, skills := sectionBySlug(t, p, "work"), sectionBySlug(t, p, "skills")
	const job = `"data":{"name":"A","position":"B","startDate":"2020"}`
	const skill = `"data":{"name":"Go"}`

	send := func(method, path, body string, want int) entryDTO {
		t.Helper()
		w := doJSON(env.handler, method, path, body, sameOrigin, cookie)
		if w.Code != want {
			t.Fatalf("%s %s = %d %s", method, body, w.Code, w.Body)
		}
		return decodeEntry(t, w.Body.Bytes())
	}
	latest := func() (int, string) {
		t.Helper()
		rev, err := env.store.LatestProfileRevision(t.Context(), user.ID)
		if err != nil {
			t.Fatal(err)
		}
		return rev.Version, rev.SnapshotJSON
	}

	role := send(http.MethodPost, entriesPath(work), `{`+job+`,"display_style":"compact"}`, http.StatusCreated)
	if _, snapshot := latest(); role.DisplayStyle != "compact" || !strings.Contains(snapshot, `"display_style":"compact"`) {
		t.Fatalf("compact create = %+v, revision %s", role, snapshot)
	}
	featured := send(http.MethodPost, entriesPath(skills), `{`+skill+`,"is_featured":true}`, http.StatusCreated)
	if !featured.IsFeatured {
		t.Fatalf("featured create = %+v", featured)
	}

	rev, _ := latest()
	kept := send(http.MethodPut, entryPath(role.ID), `{"expected_version":1,`+job+`}`, http.StatusOK)
	if got, _ := latest(); kept.DisplayStyle != "compact" || kept.Version != 1 || got != rev {
		t.Fatalf("update without flags = %+v, revision %d want %d", kept, got, rev)
	}
	full := send(http.MethodPut, entryPath(role.ID), `{"expected_version":1,`+job+`,"display_style":"full"}`, http.StatusOK)
	if got, _ := latest(); full.DisplayStyle != "full" || full.Version != 2 || got != rev+1 {
		t.Fatalf("flag-only update = %+v, revision %d want %d", full, got, rev+1)
	}
	plain := send(http.MethodPut, entryPath(featured.ID), `{"expected_version":1,`+skill+`,"is_featured":false}`, http.StatusOK)
	if plain.IsFeatured || plain.Version != 2 {
		t.Fatalf("unfeature = %+v", plain)
	}

	// A null on an optional field counts as left out, as on every other route.
	compacted := send(http.MethodPut, entryPath(role.ID), `{"expected_version":2,`+job+`,"display_style":"compact"}`, http.StatusOK)
	nulled := send(http.MethodPut, entryPath(role.ID), `{"expected_version":3,`+job+`,"display_style":null,"is_featured":null}`, http.StatusOK)
	if nulled.DisplayStyle != "compact" || nulled.Version != compacted.Version {
		t.Fatalf("null flags = %+v", nulled)
	}

	before, _ := getProfileDTO(t, env, cookie)
	rev, _ = latest()
	cases := []struct{ name, section, entry, data, flag, field string }{
		{"style on a skill", skills, featured.ID, skill, `"display_style":"compact"`, "display_style"},
		{"featured on work", work, role.ID, job, `"is_featured":false`, "is_featured"},
		{"unknown style", work, role.ID, job, `"display_style":"short"`, "display_style"},
		{"empty style", work, role.ID, job, `"display_style":""`, "display_style"},
		{"featured as text", skills, featured.ID, skill, `"is_featured":"yes"`, "is_featured"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var entry entryDTO
			if tc.entry == featured.ID {
				entry = plain
			} else {
				entry = compacted
			}
			requests := []struct{ method, path, body string }{
				{http.MethodPost, entriesPath(tc.section), `{` + tc.data + `,` + tc.flag + `}`},
				{http.MethodPut, entryPath(tc.entry), fmt.Sprintf(`{"expected_version":%d,%s,%s}`, entry.Version, tc.data, tc.flag)},
			}
			for _, r := range requests {
				w := doJSON(env.handler, r.method, r.path, r.body, sameOrigin, cookie)
				if w.Code != http.StatusBadRequest {
					t.Fatalf("%s = %d %s", r.method, w.Code, w.Body)
				}
				if e := decodeError(t, w.Body.Bytes()); e.Code != "invalid_input" || len(e.Details) == 0 || e.Details[0].Field != tc.field {
					t.Errorf("%s body = %s, want invalid_input on %s", r.method, w.Body, tc.field)
				}
			}
		})
	}
	after, _ := getProfileDTO(t, env, cookie)
	if got, _ := latest(); got != rev || !reflect.DeepEqual(after.Sections, before.Sections) {
		t.Errorf("a rejected flag wrote: revision %d want %d, sections %+v", got, rev, after.Sections)
	}
}
