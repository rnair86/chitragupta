package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

const sectionOrderPath = profilePath + "/section-order"

func entryOrderPath(sectionID string) string { return sectionPath(sectionID) + "/entry-order" }

type positionDTO struct {
	ID        string `json:"id"`
	SortOrder int    `json:"sort_order"`
	Version   int    `json:"version"`
}

type movedDTO struct {
	ID              string `json:"id"`
	ExpectedVersion int    `json:"expected_version"`
}

func reorderBody(order []string, moved ...movedDTO) string {
	if moved == nil {
		moved = []movedDTO{}
	}
	body, err := json.Marshal(map[string]any{"order": order, "moved": moved})
	if err != nil {
		panic(err)
	}
	return string(body)
}

func decodePositions(t *testing.T, w *httptest.ResponseRecorder) []positionDTO {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	var out struct {
		Items []positionDTO `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Items
}

func sectionIDs(p profileDTO) []string {
	ids := []string{}
	for _, s := range p.Sections {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestReorderRoutesMoveSectionsAndEntries(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := activeMember(t, env, "reorderowner")
	p, _ := getProfileDTO(t, env, cookie)
	order := sectionIDs(p)
	order[0], order[1] = order[1], order[0]
	body := reorderBody(order, movedDTO{order[0], 1}, movedDTO{order[1], 1})

	items := decodePositions(t, doJSON(env.handler, http.MethodPut, sectionOrderPath, body, sameOrigin, cookie))
	if len(items) != 10 || items[0] != (positionDTO{order[0], 0, 2}) || items[1] != (positionDTO{order[1], 1, 2}) || items[2] != (positionDTO{order[2], 2, 1}) {
		t.Errorf("items = %+v", items)
	}
	after, afterBody := getProfileDTO(t, env, cookie)
	if !reflect.DeepEqual(sectionIDs(after), order) {
		t.Errorf("order = %v, want %v", sectionIDs(after), order)
	}

	// The same request again is stale: both rows are now at version 2.
	w := doJSON(env.handler, http.MethodPut, sectionOrderPath, body, sameOrigin, cookie)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale PUT = %d %s", w.Code, w.Body)
	}
	e := decodeError(t, w.Body.Bytes())
	if e.Code != "conflict" || e.Message != "Your profile changed since you loaded it" || len(e.Details) != 2 {
		t.Fatalf("stale error = %+v", e)
	}
	for i, d := range e.Details {
		if d.Index == nil || *d.Index != i || d.Field != "moved.expected_version" || d.Message != "changed since you loaded it" {
			t.Errorf("detail %d = %+v", i, d)
		}
	}
	if _, now := getProfileDTO(t, env, cookie); now != afterBody {
		t.Errorf("a refused reorder changed the profile: %s", now)
	}

	work := sectionBySlug(t, p, "work")
	var entries []string
	for i := range 2 {
		w := doJSON(env.handler, http.MethodPost, entriesPath(work),
			fmt.Sprintf(`{"data":{"name":"Employer %d","position":"Engineer","startDate":"2020"}}`, i), sameOrigin, cookie)
		if w.Code != http.StatusCreated {
			t.Fatalf("POST entry = %d %s", w.Code, w.Body)
		}
		var entry entryDTO
		if err := json.Unmarshal(w.Body.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry.ID)
	}
	swap := []string{entries[1], entries[0]}
	items = decodePositions(t, doJSON(env.handler, http.MethodPut, entryOrderPath(work),
		reorderBody(swap, movedDTO{swap[0], 1}, movedDTO{swap[1], 1}), sameOrigin, cookie))
	if !reflect.DeepEqual(items, []positionDTO{{swap[0], 0, 2}, {swap[1], 1, 2}}) {
		t.Errorf("entry items = %+v", items)
	}

	empty := decodePositions(t, doJSON(env.handler, http.MethodPut, entryOrderPath(sectionBySlug(t, p, "education")), reorderBody([]string{}), sameOrigin, cookie))
	if empty == nil || len(empty) != 0 {
		t.Errorf("empty scope items = %#v, want []", empty)
	}
}

func TestReorderRoutesValidationIsolationAndGuards(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, owner := activeMember(t, env, "reorderguard")
	_, other := activeMember(t, env, "reorderother")
	env.createMember(t, "reordergated", "temporary-password-12", true)
	gated := env.login(t, "reordergated", "temporary-password-12")
	admin := env.login(t, "admin", "admin-secret-password")
	p, before := getProfileDTO(t, env, owner)
	work := sectionBySlug(t, p, "work")
	current := sectionIDs(p)
	unchanged := reorderBody(current)
	duplicate := reorderBody([]string{current[0], current[0]})
	unknown := "01960a3e-8000-7a00-8000-000000000999"
	cross := map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}
	noMember := map[string]string{"Origin": testBase, memberHeaderName: omitMember}

	type check struct {
		name, path, body string
		headers          map[string]string
		cookie           *http.Cookie
		want             int
	}
	checks := []check{
		{"unchanged order", sectionOrderPath, unchanged, sameOrigin, owner, http.StatusOK},
		{"duplicate ID", sectionOrderPath, duplicate, sameOrigin, owner, http.StatusBadRequest},
		{"unknown ID", sectionOrderPath, reorderBody(append(current[1:len(current):len(current)], unknown)), sameOrigin, owner, http.StatusNotFound},
		{"another member's IDs", sectionOrderPath, unchanged, sameOrigin, other, http.StatusNotFound},
		{"another member's section", entryOrderPath(work), reorderBody([]string{}), sameOrigin, other, http.StatusNotFound},
		{"unknown section", entryOrderPath(unknown), reorderBody([]string{}), sameOrigin, owner, http.StatusNotFound},
		{"malformed section id", entryOrderPath("nope"), reorderBody([]string{}), sameOrigin, owner, http.StatusNotFound},
		{"missing row", sectionOrderPath, reorderBody(current[1:]), sameOrigin, owner, http.StatusConflict},
		{"missing order", sectionOrderPath, `{"moved":[]}`, sameOrigin, owner, http.StatusBadRequest},
		{"null order", sectionOrderPath, `{"order":null,"moved":[]}`, sameOrigin, owner, http.StatusBadRequest},
		{"missing moved", sectionOrderPath, `{"order":[]}`, sameOrigin, owner, http.StatusBadRequest},
		{"null moved", sectionOrderPath, `{"order":[],"moved":null}`, sameOrigin, owner, http.StatusBadRequest},
		{"moved without a version", sectionOrderPath, fmt.Sprintf(`{"order":[],"moved":[{"id":%q}]}`, current[0]), sameOrigin, owner, http.StatusBadRequest},
		{"zero expected_version", sectionOrderPath, reorderBody(current, movedDTO{current[0], 0}), sameOrigin, owner, http.StatusBadRequest},
		{"unknown field", sectionOrderPath, `{"order":[],"moved":[],"section_id":"x"}`, sameOrigin, owner, http.StatusBadRequest},
	}
	for _, route := range []struct{ name, path, body string }{
		{"sections", sectionOrderPath, unchanged},
		{"entries", entryOrderPath(work), reorderBody([]string{})},
	} {
		for _, guard := range []check{
			{name: "anonymous", headers: sameOrigin, want: http.StatusUnauthorized},
			{name: "admin", headers: sameOrigin, cookie: admin, want: http.StatusForbidden},
			{name: "gated member", headers: sameOrigin, cookie: gated, want: http.StatusForbidden},
			{name: "missing member header", headers: noMember, cookie: owner, want: http.StatusConflict},
			{name: "cross-origin", headers: cross, cookie: owner, want: http.StatusForbidden},
		} {
			guard.name, guard.path, guard.body = route.name+" "+guard.name, route.path, route.body
			checks = append(checks, guard)
		}
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			var cookies []*http.Cookie
			if c.cookie != nil {
				cookies = append(cookies, c.cookie)
			}
			w := doJSON(env.handler, http.MethodPut, c.path, c.body, c.headers, cookies...)
			if w.Code != c.want {
				t.Errorf("status = %d %s, want %d", w.Code, w.Body, c.want)
			}
		})
	}
	if _, after := getProfileDTO(t, env, owner); after != before {
		t.Errorf("a refused or unchanged request changed the profile: %s", after)
	}
}

func TestReorderRoutesRecheckSessionInsideTheWrite(t *testing.T) {
	env, hook := newHookedAuthEnv(t)
	operations := []struct {
		name string
		run  func(cookie *http.Cookie, p profileDTO, work string) *httptest.ResponseRecorder
	}{
		{"sections", func(cookie *http.Cookie, p profileDTO, _ string) *httptest.ResponseRecorder {
			order := sectionIDs(p)
			order[0], order[1] = order[1], order[0]
			return doJSON(env.handler, http.MethodPut, sectionOrderPath,
				reorderBody(order, movedDTO{order[0], 1}, movedDTO{order[1], 1}), sameOrigin, cookie)
		}},
		{"entries", func(cookie *http.Cookie, _ profileDTO, work string) *httptest.ResponseRecorder {
			return doJSON(env.handler, http.MethodPut, entryOrderPath(work), reorderBody([]string{}), sameOrigin, cookie)
		}},
	}
	for opIdx, op := range operations {
		for caseIdx, tc := range sessionAfterMiddlewareCases() {
			t.Run(op.name+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				user, cookie := activeMember(t, env, fmt.Sprintf("reorderrecheck%d%d", opIdx, caseIdx))
				p, _ := getProfileDTO(t, env, cookie)
				before, err := env.app.GetProfile(ctx, user.ID)
				if err != nil {
					t.Fatal(err)
				}

				tc.arm(t, env, hook, cookie)
				assertSessionAfterMiddlewareOutcome(t, op.run(cookie, p, sectionBySlug(t, p, "work")), tc)

				after, err := env.app.GetProfile(ctx, user.ID)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before, after) {
					t.Errorf("profile changed after refused write: before %+v, after %+v", before, after)
				}
			})
		}
	}
}
