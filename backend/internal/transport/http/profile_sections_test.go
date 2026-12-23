package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

const sectionsPath = profilePath + "/sections"

func sectionPath(id string) string { return sectionsPath + "/" + id }

type sectionDTO struct {
	ID        string     `json:"id"`
	Slug      string     `json:"slug"`
	Title     string     `json:"title"`
	EntryType string     `json:"entry_type"`
	SortOrder int        `json:"sort_order"`
	IsHidden  bool       `json:"is_hidden"`
	IsCustom  bool       `json:"is_custom"`
	Version   int        `json:"version"`
	Entries   []entryDTO `json:"entries"`
}

func decodeSection(t *testing.T, body []byte) sectionDTO {
	t.Helper()
	var s sectionDTO
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func updateSectionBody(version int, title string, hidden bool) string {
	return fmt.Sprintf(`{"expected_version":%d,"title":%q,"is_hidden":%t}`, version, title, hidden)
}

func TestSectionRoutesCreateRenameAndHide(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := activeMember(t, env, "sectionowner")

	w := doJSON(env.handler, http.MethodPost, sectionsPath, `{"title":" Conference Talks "}`, sameOrigin, cookie)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", w.Code, w.Body)
	}
	created := decodeSection(t, w.Body.Bytes())
	want := sectionDTO{
		ID: created.ID, Slug: "conference-talks", Title: "Conference Talks", EntryType: "generic",
		SortOrder: 10, IsCustom: true, Version: 1, Entries: []entryDTO{},
	}
	if !reflect.DeepEqual(created, want) {
		t.Errorf("created = %+v, want %+v", created, want)
	}

	// A standard section renames and hides, and keeps its entries and slug.
	p, _ := getProfileDTO(t, env, cookie)
	work := sectionBySlug(t, p, "work")
	if w := doJSON(env.handler, http.MethodPost, entriesPath(work),
		`{"data":{"name":"A","position":"B","startDate":"2020"}}`, sameOrigin, cookie); w.Code != http.StatusCreated {
		t.Fatalf("POST entry = %d %s", w.Code, w.Body)
	}
	w = doJSON(env.handler, http.MethodPut, sectionPath(work), updateSectionBody(1, "Experience", true), sameOrigin, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	saved := decodeSection(t, w.Body.Bytes())
	if saved.Title != "Experience" || !saved.IsHidden || saved.Version != 2 || saved.Slug != "work" || saved.IsCustom || len(saved.Entries) != 1 {
		t.Errorf("saved = %+v", saved)
	}
	w = doJSON(env.handler, http.MethodPut, sectionPath(work), updateSectionBody(2, "Experience", true), sameOrigin, cookie)
	if w.Code != http.StatusOK || decodeSection(t, w.Body.Bytes()).Version != 2 {
		t.Errorf("equal PUT = %d %s, want version 2", w.Code, w.Body)
	}

	w = doJSON(env.handler, http.MethodPut, sectionPath(work), updateSectionBody(1, "Stale", false), sameOrigin, cookie)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale PUT = %d %s", w.Code, w.Body)
	}
	if e := decodeError(t, w.Body.Bytes()); e.Code != "conflict" || len(e.Details) != 1 ||
		e.Details[0].Field != "expected_version" || e.Details[0].Message != "section changed since you loaded it" {
		t.Errorf("stale error = %+v", e)
	}

	p, _ = getProfileDTO(t, env, cookie)
	last := p.Sections[len(p.Sections)-1]
	if len(p.Sections) != 11 || last.ID != created.ID {
		t.Errorf("new section is not last: %d sections, last %s", len(p.Sections), last.Slug)
	}
}

func TestSectionRoutesCap(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := activeMember(t, env, "sectioncap")
	var last sectionDTO
	for i := range 40 {
		w := doJSON(env.handler, http.MethodPost, sectionsPath, fmt.Sprintf(`{"title":"Extra %d"}`, i), sameOrigin, cookie)
		if w.Code != http.StatusCreated {
			t.Fatalf("create %d = %d %s", i, w.Code, w.Body)
		}
		last = decodeSection(t, w.Body.Bytes())
	}
	w := doJSON(env.handler, http.MethodPost, sectionsPath, `{"title":"One too many"}`, sameOrigin, cookie)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("51st = %d %s", w.Code, w.Body)
	}
	if e := decodeError(t, w.Body.Bytes()); e.Code != "invalid_input" || len(e.Details) != 1 || e.Details[0].Field != "title" {
		t.Errorf("51st error = %+v", e)
	}
	if w := doJSON(env.handler, http.MethodPut, sectionPath(last.ID), updateSectionBody(1, "Renamed", true), sameOrigin, cookie); w.Code != http.StatusOK {
		t.Errorf("rename at the cap = %d %s", w.Code, w.Body)
	}
}

func TestSectionRoutesValidationIsolationAndGuards(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, owner := activeMember(t, env, "sectionguard")
	_, other := activeMember(t, env, "sectionother")
	env.createMember(t, "sectiongated", "temporary-password-12", true)
	gated := env.login(t, "sectiongated", "temporary-password-12")
	admin := env.login(t, "admin", "admin-secret-password")
	p, before := getProfileDTO(t, env, owner)
	work := sectionBySlug(t, p, "work")
	create := `{"title":"Talks"}`
	update := updateSectionBody(1, "Taken", true)
	cross := map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}
	noMember := map[string]string{"Origin": testBase, memberHeaderName: omitMember}

	type check struct {
		name, method, path, body string
		headers                  map[string]string
		cookie                   *http.Cookie
		want                     int
	}
	checks := []check{
		{"other member's section", http.MethodPut, sectionPath(work), update, sameOrigin, other, http.StatusNotFound},
		{"unknown section", http.MethodPut, sectionPath("01960a3e-8000-7a00-8000-000000000999"), update, sameOrigin, owner, http.StatusNotFound},
		{"malformed id", http.MethodPut, sectionPath("nope"), update, sameOrigin, owner, http.StatusNotFound},
		{"blank title", http.MethodPost, sectionsPath, `{"title":"  "}`, sameOrigin, owner, http.StatusBadRequest},
		{"missing title", http.MethodPost, sectionsPath, `{}`, sameOrigin, owner, http.StatusBadRequest},
		{"null title", http.MethodPost, sectionsPath, `{"title":null}`, sameOrigin, owner, http.StatusBadRequest},
		{"unknown field", http.MethodPost, sectionsPath, `{"title":"Talks","slug":"x"}`, sameOrigin, owner, http.StatusBadRequest},
		{"missing is_hidden", http.MethodPut, sectionPath(work), `{"expected_version":1,"title":"Work"}`, sameOrigin, owner, http.StatusBadRequest},
		{"missing expected_version", http.MethodPut, sectionPath(work), `{"title":"Work","is_hidden":false}`, sameOrigin, owner, http.StatusBadRequest},
		{"zero expected_version", http.MethodPut, sectionPath(work), updateSectionBody(0, "Work", false), sameOrigin, owner, http.StatusBadRequest},
		{"change of entry_type", http.MethodPut, sectionPath(work), `{"expected_version":1,"title":"Work","is_hidden":false,"entry_type":"skill"}`, sameOrigin, owner, http.StatusBadRequest},
	}
	for _, route := range []struct{ name, method, path, body string }{
		{"create", http.MethodPost, sectionsPath, create},
		{"update", http.MethodPut, sectionPath(work), update},
	} {
		for _, guard := range []check{
			{name: "anonymous", headers: sameOrigin, want: http.StatusUnauthorized},
			{name: "admin", headers: sameOrigin, cookie: admin, want: http.StatusForbidden},
			{name: "gated member", headers: sameOrigin, cookie: gated, want: http.StatusForbidden},
			{name: "missing member header", headers: noMember, cookie: owner, want: http.StatusConflict},
			{name: "cross-origin", headers: cross, cookie: owner, want: http.StatusForbidden},
		} {
			guard.name, guard.method, guard.path, guard.body = route.name+" "+guard.name, route.method, route.path, route.body
			checks = append(checks, guard)
		}
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			var cookies []*http.Cookie
			if c.cookie != nil {
				cookies = append(cookies, c.cookie)
			}
			w := doJSON(env.handler, c.method, c.path, c.body, c.headers, cookies...)
			if w.Code != c.want {
				t.Errorf("status = %d %s, want %d", w.Code, w.Body, c.want)
			}
		})
	}
	if _, after := getProfileDTO(t, env, owner); after != before {
		t.Errorf("a refused request changed the profile: %s", after)
	}
}

func TestSectionRoutesRecheckSessionInsideTheWrite(t *testing.T) {
	env, hook := newHookedAuthEnv(t)
	operations := []struct {
		name string
		run  func(cookie *http.Cookie, work string) *httptest.ResponseRecorder
	}{
		{"create", func(cookie *http.Cookie, _ string) *httptest.ResponseRecorder {
			return doJSON(env.handler, http.MethodPost, sectionsPath, `{"title":"Blocked"}`, sameOrigin, cookie)
		}},
		{"update", func(cookie *http.Cookie, work string) *httptest.ResponseRecorder {
			return doJSON(env.handler, http.MethodPut, sectionPath(work), updateSectionBody(1, "Blocked", true), sameOrigin, cookie)
		}},
	}
	for opIdx, op := range operations {
		for caseIdx, tc := range sessionAfterMiddlewareCases() {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				user, cookie := activeMember(t, env, fmt.Sprintf("sectionrecheck%d%d", opIdx, caseIdx))
				p, _ := getProfileDTO(t, env, cookie)
				work := sectionBySlug(t, p, "work")
				before, err := env.app.GetProfile(ctx, user.ID)
				if err != nil {
					t.Fatal(err)
				}

				tc.arm(t, env, hook, cookie)
				assertSessionAfterMiddlewareOutcome(t, op.run(cookie, work), tc)

				after, err := env.app.GetProfile(ctx, user.ID)
				if err != nil {
					t.Fatal(err)
				}
				revisions, err := env.app.ListProfileRevisions(ctx, user.ID, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before, after) {
					t.Errorf("profile changed after refused write: before %+v, after %+v", before, after)
				}
				if len(revisions.Revisions) != 0 {
					t.Errorf("a refused write appended revisions: %+v", revisions.Revisions)
				}
			})
		}
	}
}
