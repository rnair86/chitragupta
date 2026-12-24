package httptransport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const historySnapshot = `{"basics":{"name":"Jordan Example","custom":{"n":1.50}},"sections":[{"entries":[{"data":{"name":"Example Robotics"},"display_style":"full","id":"e1","is_featured":false,"sort_order":0}],"entry_type":"work","id":"s1","is_custom":false,"is_hidden":false,"slug":"work","sort_order":0,"title":"Work"}],"snapshot_schema_version":1}`

type revisionListDTO struct {
	Revisions []struct {
		ID            string  `json:"id"`
		Version       int     `json:"version"`
		CreatedAt     string  `json:"created_at"`
		CreatedBy     string  `json:"created_by"`
		APITokenID    *string `json:"api_token_id"`
		TokenName     *string `json:"token_name"`
		ChangeSummary string  `json:"change_summary"`
		Checkpoints   []any   `json:"checkpoints"`
	} `json:"revisions"`
	NextBeforeVersion *int `json:"next_before_version"`
}

// seedRevisions inserts versions 1..count directly. The newest is written by an agent through a revoked token.
func (e *authTestEnv) seedRevisions(t *testing.T, userID string, count int) (tokenID string, ids map[int]string) {
	t.Helper()
	ctx := context.Background()
	tokenID = domain.NewID()
	ids = map[int]string{}
	base := time.Date(2026, 12, 17, 17, 55, 12, 450_000_000, time.UTC)
	err := e.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateAPIToken(ctx, domain.APIToken{ID: tokenID, UserID: userID, Name: "Resume Importer", TokenHash: "h" + tokenID, Scopes: []domain.TokenScope{domain.ScopeRead}, CreatedAt: base}); err != nil {
			return err
		}
		if err := tx.RevokeAPIToken(ctx, userID, tokenID, base); err != nil {
			return err
		}
		for v := 1; v <= count; v++ {
			rev := domain.ProfileRevision{
				ID: domain.NewID(), UserID: userID, Version: v, SnapshotJSON: historySnapshot, SnapshotSchemaVersion: 1,
				ContentHash: strings.Repeat("a", 64), CreatedBy: "user", CreatedAt: base.Add(time.Duration(v) * time.Millisecond),
			}
			if v == count {
				rev.CreatedBy, rev.APITokenID, rev.ChangeSummary = "agent", &tokenID, "Imported 8 entries"
			}
			ids[v] = rev.ID
			if err := tx.CreateProfileRevision(ctx, rev); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tokenID, ids
}

func (p revisionListDTO) versions() []int {
	out := make([]int, 0, len(p.Revisions))
	for _, r := range p.Revisions {
		out = append(out, r.Version)
	}
	return out
}

// descending returns from, from-1, ... to.
func descending(from, to int) []int {
	var out []int
	for v := from; v >= to; v-- {
		out = append(out, v)
	}
	return out
}

func TestListProfileRevisionsPagesWithoutGapsWhileSaving(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	tokenID, _ := env.seedRevisions(t, userID, 30)
	url := testBase + "/api/v1/profile/revisions"

	w := doJSON(env.handler, http.MethodGet, url, "", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("page 1 = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	var page1 revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &page1); err != nil {
		t.Fatal(err)
	}
	if got := page1.versions(); !slices.Equal(got, descending(30, 6)) || page1.NextBeforeVersion == nil || *page1.NextBeforeVersion != 6 {
		t.Fatalf("page 1 versions = %v, next %v, want 30 down to 6 and 6", got, page1.NextBeforeVersion)
	}
	agent := page1.Revisions[0]
	if agent.CreatedBy != "agent" || agent.APITokenID == nil || *agent.APITokenID != tokenID ||
		agent.TokenName == nil || *agent.TokenName != "Resume Importer" || agent.ChangeSummary != "Imported 8 entries" {
		t.Errorf("agent row = %+v, want the revoked token's name", agent)
	}
	if agent.CreatedAt != "2026-12-17T17:55:12.480Z" {
		t.Errorf("created_at = %q, want milliseconds kept", agent.CreatedAt)
	}
	if user := page1.Revisions[1]; user.APITokenID != nil || user.TokenName != nil || user.Checkpoints == nil || len(user.Checkpoints) != 0 {
		t.Errorf("user row = %+v", user)
	}
	// Null token fields are written out, not omitted, whatever the property order.
	var raw struct {
		Revisions []map[string]json.RawMessage `json:"revisions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"api_token_id", "token_name"} {
		if got, ok := raw.Revisions[1][key]; !ok || string(got) != "null" {
			t.Errorf("user row %s = %s (present %v), want an explicit null", key, got, ok)
		}
	}

	// A save lands between the two calls.
	env.seedRevisionsAfter(t, userID, 31)
	w = doJSON(env.handler, http.MethodGet, url+"?before_version=6", "", nil, cookie)
	var page2 revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &page2); err != nil {
		t.Fatal(err)
	}
	if got := page2.versions(); !slices.Equal(got, descending(5, 1)) || page2.NextBeforeVersion != nil {
		t.Errorf("page 2 versions = %v, next %v, want 5 down to 1 and null", got, page2.NextBeforeVersion)
	}
	assertExplicitNullCursor(t, w.Body.Bytes())
}

func (e *authTestEnv) seedRevisionsAfter(t *testing.T, userID string, version int) {
	t.Helper()
	err := e.store.InTx(context.Background(), func(tx domain.Tx) error {
		return tx.CreateProfileRevision(context.Background(), domain.ProfileRevision{
			ID: domain.NewID(), UserID: userID, Version: version, SnapshotJSON: historySnapshot, SnapshotSchemaVersion: 1,
			ContentHash: strings.Repeat("b", 64), CreatedBy: "user", CreatedAt: time.Now().UTC(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestListProfileRevisionsEmptyAndExactBoundary(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	url := testBase + "/api/v1/profile/revisions"

	w := doJSON(env.handler, http.MethodGet, url, "", nil, cookie)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"revisions":[],"next_before_version":null}` {
		t.Errorf("empty = %d %s", w.Code, w.Body)
	}
	// A cursor of 1 is the oldest possible bound: nothing is older, and the cursor stays an explicit null.
	env.seedRevisions(t, userID, 30)
	w = doJSON(env.handler, http.MethodGet, url+"?before_version=1", "", nil, cookie)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"revisions":[],"next_before_version":null}` {
		t.Errorf("before_version=1 over 30 stored revisions = %d %s, want an empty page and a null cursor", w.Code, w.Body)
	}
	w = doJSON(env.handler, http.MethodGet, url+"?before_version=2", "", nil, cookie)
	var oldest revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &oldest); err != nil || !slices.Equal(oldest.versions(), []int{1}) || oldest.NextBeforeVersion != nil {
		t.Errorf("before_version=2 = %d %s, want only version 1", w.Code, w.Body)
	}
	assertExplicitNullCursor(t, w.Body.Bytes())
	_, exact := env.activeMember(t, "noor")
	exactID, _ := memberByToken.Load(exact.Value)
	env.seedRevisions(t, exactID.(string), 25)
	w = doJSON(env.handler, http.MethodGet, url, "", nil, exact)
	var page revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || !slices.Equal(page.versions(), descending(25, 1)) || page.NextBeforeVersion != nil {
		t.Errorf("exactly 25: versions %v, next %v, err %v", page.versions(), page.NextBeforeVersion, err)
	}
}

func TestListProfileRevisionsRejectsBadCursor(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := env.activeMember(t, "maya")
	for _, q := range []string{"?before_version=0", "?before_version=abc", "?before_version=-3", "?before_version=1.5", "?before_version=", "?before_version=99999999999999999999"} {
		w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions"+q, "", nil, cookie)
		var body APIError
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %s", q, w.Body)
		}
		if w.Code != http.StatusBadRequest || body.Code != "invalid_input" || len(body.Details) == 0 || body.Details[0].Field != "before_version" {
			t.Errorf("%s = %d %s, want 400 invalid_input on before_version", q, w.Code, w.Body)
		}
	}
}

func TestGetProfileRevisionReturnsTypedSnapshot(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	tokenID, ids := env.seedRevisions(t, userID, 2)

	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions/"+ids[2], "", nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("get = %d %s", w.Code, w.Body)
	}
	var got struct {
		ID         string  `json:"id"`
		Version    int     `json:"version"`
		APITokenID *string `json:"api_token_id"`
		TokenName  string  `json:"token_name"`
		Snapshot   struct {
			Version int `json:"snapshot_schema_version"`
			Basics  struct {
				Name   string         `json:"name"`
				Links  []any          `json:"links"`
				Custom map[string]any `json:"custom"`
			} `json:"basics"`
			Sections []struct {
				Slug    string `json:"slug"`
				Entries []struct {
					ID   string         `json:"id"`
					Data map[string]any `json:"data"`
				} `json:"entries"`
			} `json:"sections"`
		} `json:"snapshot"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != ids[2] || got.Version != 2 || got.APITokenID == nil || *got.APITokenID != tokenID || got.TokenName != "Resume Importer" {
		t.Errorf("summary = %+v", got)
	}
	s := got.Snapshot
	if s.Version != 1 || s.Basics.Name != "Jordan Example" || s.Basics.Links == nil || len(s.Sections) != 1 ||
		s.Sections[0].Slug != "work" || s.Sections[0].Entries[0].Data["name"] != "Example Robotics" {
		t.Errorf("snapshot = %+v", s)
	}
	// Number tokens in custom keep their written form.
	if !strings.Contains(w.Body.String(), `"n":1.50`) {
		t.Errorf("custom number rewritten: %s", w.Body)
	}
	if !regexp.MustCompile(`"created_at":"[^"]*\.\d{3}Z"`).MatchString(w.Body.String()) {
		t.Errorf("created_at lacks milliseconds: %s", w.Body)
	}
}

func TestGetProfileRevisionRefusals(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ownerID, owner := env.activeMember(t, "maya")
	_, other := env.activeMember(t, "noor")
	_, ids := env.seedRevisions(t, ownerID, 1)
	admin := env.login(t, "admin", "admin-secret-password")
	base := testBase + "/api/v1/profile/revisions/"

	tests := []struct {
		name, id string
		cookie   *http.Cookie
		status   int
		code     string
	}{
		{"signed out", ids[1], nil, http.StatusUnauthorized, "unauthorized"},
		{"admin", ids[1], admin, http.StatusForbidden, "forbidden"},
		{"another member", ids[1], other, http.StatusNotFound, "not_found"},
		{"unknown", domain.NewID(), owner, http.StatusNotFound, "not_found"},
		{"malformed", "nope", owner, http.StatusNotFound, "not_found"},
	}
	for _, tt := range tests {
		var cookies []*http.Cookie
		if tt.cookie != nil {
			cookies = append(cookies, tt.cookie)
		}
		w := doJSON(env.handler, http.MethodGet, base+tt.id, "", nil, cookies...)
		assertError(t, w, tt.status, tt.code)
		if tt.status == http.StatusNotFound && strings.Contains(w.Body.String(), "details") {
			t.Errorf("%s: 404 carries details: %s", tt.name, w.Body)
		}
		if strings.Contains(w.Body.String(), "Jordan Example") {
			t.Errorf("%s reveals the snapshot: %s", tt.name, w.Body)
		}
	}
	// The list route has the same guards.
	assertError(t, doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions", "", nil), http.StatusUnauthorized, "unauthorized")
	assertError(t, doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions", "", nil, admin), http.StatusForbidden, "forbidden")
}

func TestHistoryRoutesRefuseMissingAndWrongMember(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	_, ids := env.seedRevisions(t, userID, 1)
	for _, target := range []string{"/profile/revisions", "/profile/revisions/" + ids[1]} {
		for name, value := range map[string]string{"missing": omitMember, "empty": "", "wrong": domain.NewID()} {
			w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1"+target, "", map[string]string{memberHeaderName: value}, cookie)
			if w.Code != http.StatusConflict {
				t.Errorf("%s %s = %d %s", target, name, w.Code, w.Body)
				continue
			}
			assertMemberRefusal(t, w)
		}
	}
}

func TestGetProfileRevisionSchemaMismatchIsInternalError(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := context.Background()
	userID, cookie := env.activeMember(t, "maya")
	column, field := domain.NewID(), domain.NewID()
	now := time.Now().UTC()
	err := env.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateProfileRevision(ctx, domain.ProfileRevision{
			ID: column, UserID: userID, Version: 1, SnapshotJSON: historySnapshot, SnapshotSchemaVersion: 2,
			ContentHash: strings.Repeat("a", 64), CreatedBy: "user", CreatedAt: now,
		}); err != nil {
			return err
		}
		return tx.CreateProfileRevision(ctx, domain.ProfileRevision{
			ID: field, UserID: userID, Version: 2, SnapshotJSON: strings.Replace(historySnapshot, `"snapshot_schema_version":1`, `"snapshot_schema_version":2`, 1),
			SnapshotSchemaVersion: 1, ContentHash: strings.Repeat("b", 64), CreatedBy: "user", CreatedAt: now,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{column, field} {
		w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions/"+id, "", nil, cookie)
		assertError(t, w, http.StatusInternalServerError, "internal_error")
		if strings.Contains(w.Body.String(), "Jordan Example") {
			t.Errorf("500 reveals the snapshot: %s", w.Body)
		}
	}
	// The list route still shows both rows: it never reads snapshot_json.
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions", "", nil, cookie)
	var page revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || len(page.Revisions) != 2 {
		t.Errorf("list = %d %s", w.Code, w.Body)
	}
}

func assertExplicitNullCursor(t *testing.T, body []byte) {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	if got, ok := raw["next_before_version"]; !ok || string(got) != "null" {
		t.Errorf("next_before_version = %s (present %v), want an explicit null", got, ok)
	}
}

func TestHistoryRoutesRefusePasswordGatedMembers(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	user, temporary, err := env.app.CreateMemberWithTemporaryPassword(t.Context(), "gated", false)
	if err != nil {
		t.Fatal(err)
	}
	_, ids := env.seedRevisions(t, user.ID, 1)
	gated := env.login(t, "gated", temporary)
	for _, target := range []string{"/profile/revisions", "/profile/revisions/" + ids[1]} {
		// doJSON sends the matching X-Chitragupta-Member header for this session.
		w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1"+target, "", nil, gated)
		assertError(t, w, http.StatusForbidden, "forbidden")
		if !strings.Contains(w.Body.String(), `"must_change_password"`) || strings.Contains(w.Body.String(), "Jordan Example") {
			t.Errorf("%s body = %s, want the must_change_password gate and no snapshot", target, w.Body)
		}
	}
}

func TestGetProfileRevisionOmitsAnUnsetLocation(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := t.Context()
	userID, cookie := env.activeMember(t, "maya")
	withLocation, without := domain.NewID(), domain.NewID()
	snapshot := func(basics string) string {
		return `{"basics":` + basics + `,"sections":[],"snapshot_schema_version":1}`
	}
	err := env.store.InTx(ctx, func(tx domain.Tx) error {
		for i, row := range []struct{ id, basics string }{
			{without, `{"name":"Jordan Example"}`},
			{withLocation, `{"location":{"city":"Springfield","countryCode":"US"},"name":"Jordan Example"}`},
		} {
			if err := tx.CreateProfileRevision(ctx, domain.ProfileRevision{
				ID: row.id, UserID: userID, Version: i + 1, SnapshotJSON: snapshot(row.basics), SnapshotSchemaVersion: 1,
				ContentHash: strings.Repeat("a", 64), CreatedBy: "user", CreatedAt: time.Now().UTC(),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	basicsOf := func(id string) map[string]json.RawMessage {
		w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions/"+id, "", nil, cookie)
		var got struct {
			Snapshot struct {
				Basics map[string]json.RawMessage `json:"basics"`
			} `json:"snapshot"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("get %s = %d %s", id, w.Code, w.Body)
		}
		return got.Snapshot.Basics
	}
	if _, present := basicsOf(without)["location"]; present {
		t.Error("an unset location was written as present")
	}
	if got := string(basicsOf(withLocation)["location"]); got != `{"city":"Springfield","countryCode":"US"}` {
		t.Errorf("location = %s", got)
	}
}

// The wire response must match the generated schema, or the typed client cannot read it.
func TestRevisionResponsesMatchTheirDeclaredSchemas(t *testing.T) {
	spec, err := OpenAPISpec()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}

	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	_, ids := env.seedRevisions(t, userID, 1)
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions/"+ids[1], "", nil, cookie)
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	declared := doc.Components.Schemas["RevisionDetailResponse"]
	for key := range wire {
		if _, ok := declared.Properties[key]; !ok && key != "$schema" {
			t.Errorf("response field %q is not in the RevisionDetailResponse schema", key)
		}
	}
	for _, key := range declared.Required {
		if _, ok := wire[key]; !ok {
			t.Errorf("schema requires %q but the response omits it", key)
		}
	}
	if len(declared.Properties) < 9 {
		t.Errorf("RevisionDetailResponse declares %d properties, want the 8 summary fields and snapshot", len(declared.Properties))
	}
	basics := doc.Components.Schemas["SnapshotBasicsResponse"]
	for _, key := range basics.Required {
		if key == "location" {
			t.Error("location is required in the SnapshotBasicsResponse schema, want optional")
		}
	}
}

type restoreDTO struct {
	Restored bool `json:"restored"`
	Revision struct {
		ID            string  `json:"id"`
		Version       int     `json:"version"`
		CreatedBy     string  `json:"created_by"`
		APITokenID    *string `json:"api_token_id"`
		TokenName     *string `json:"token_name"`
		ChangeSummary string  `json:"change_summary"`
		Checkpoints   []any   `json:"checkpoints"`
	} `json:"revision"`
}

func restoreURL(id string) string { return testBase + "/api/v1/profile/revisions/" + id + "/restore" }

// sessionFor returns the browser session behind an active member's cookie, for tests that call
// app browser writes directly as setup.
func (e *authTestEnv) sessionFor(t *testing.T, cookie *http.Cookie) domain.Session {
	t.Helper()
	auth, err := e.app.AuthenticateSession(context.Background(), cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	return auth.Session
}

func restoreBody(current string) string {
	return `{"current_revision_id":"` + current + `","mode":"restore_only"}`
}

// restorableMember saves basics and an entry (revisions 1 starting, 2 basics, 3 entry) and then
// renames the member, so revision 3 is a target that differs from the live profile.
func (e *authTestEnv) restorableMember(t *testing.T, username string) (userID string, cookie *http.Cookie, revs []domain.ProfileRevision) {
	t.Helper()
	ctx := context.Background()
	userID, cookie = e.activeMember(t, username)
	session := e.sessionFor(t, cookie)
	if _, err := e.app.SaveProfileBasics(ctx, session, app.BasicsInput{ExpectedVersion: 0, Name: "Jordan Example", Custom: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	profile, err := e.app.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.CreateProfileEntry(ctx, session, profile.Sections[0].ID, json.RawMessage(`{"name":"Acme","position":"Engineer","startDate":"2022"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.SaveProfileBasics(ctx, session, app.BasicsInput{ExpectedVersion: 1, Name: "Renamed", Custom: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	page, err := e.app.ListProfileRevisions(ctx, userID, nil)
	if err != nil || len(page.Revisions) != 4 {
		t.Fatalf("revisions = %d, %v, want 4", len(page.Revisions), err)
	}
	for _, r := range page.Revisions {
		revs = append([]domain.ProfileRevision{{ID: r.ID, Version: r.Version}}, revs...)
	}
	return userID, cookie, revs
}

func TestRestoreRouteRestoresOnceThenReportsNothingToDo(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie, revs := env.restorableMember(t, "maya")

	w := doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), restoreBody(revs[3].ID), nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	var first restoreDTO
	if err := json.Unmarshal(w.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if !first.Restored || first.Revision.Version != 5 || first.Revision.ChangeSummary != "Restored from v3" || first.Revision.CreatedBy != "user" ||
		first.Revision.APITokenID != nil || first.Revision.TokenName != nil || first.Revision.Checkpoints == nil || len(first.Revision.Checkpoints) != 0 {
		t.Errorf("response = %+v", first)
	}
	profile, err := env.app.GetProfile(context.Background(), userID)
	if err != nil || profile.Basics.Name != "Jordan Example" {
		t.Errorf("basics after restore = %+v, %v", profile.Basics, err)
	}

	// Repeating it against the new latest revision changes nothing.
	w = doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), restoreBody(first.Revision.ID), nil, cookie)
	var second restoreDTO
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &second) != nil {
		t.Fatalf("repeat restore = %d %s", w.Code, w.Body)
	}
	if second.Restored || second.Revision.ID != first.Revision.ID {
		t.Errorf("repeat = %+v, want restored false with revision %s", second, first.Revision.ID)
	}

	// The preview that was current before the restore is now stale.
	w = doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), restoreBody(revs[3].ID), nil, cookie)
	assertError(t, w, http.StatusConflict, "conflict")
	if !strings.Contains(w.Body.String(), `"field":"current_revision_id"`) {
		t.Errorf("stale body = %s, want a detail on current_revision_id", w.Body)
	}
}

func TestRestoreRouteRefusals(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, owner, revs := env.restorableMember(t, "maya")
	_, other := env.activeMember(t, "noor")
	admin := env.login(t, "admin", "admin-secret-password")
	body := restoreBody(revs[3].ID)

	assertError(t, doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), body, nil), http.StatusUnauthorized, "unauthorized")
	assertError(t, doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), body, nil, admin), http.StatusForbidden, "forbidden")
	for name, id := range map[string]string{"another member": revs[2].ID, "unknown": domain.NewID(), "malformed": "nope"} {
		w := doJSON(env.handler, http.MethodPost, restoreURL(id), restoreBody(domain.NewID()), nil, other)
		assertError(t, w, http.StatusNotFound, "not_found")
		if strings.Contains(w.Body.String(), "details") || strings.Contains(w.Body.String(), "Jordan Example") {
			t.Errorf("%s: 404 body = %s", name, w.Body)
		}
	}

	for _, value := range map[string]string{"missing": omitMember, "empty": "", "wrong": domain.NewID()} {
		w := doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), body, map[string]string{memberHeaderName: value}, owner)
		assertMemberRefusal(t, w)
	}

	cross := map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}
	if w := doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), body, cross, owner); w.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d %s", w.Code, w.Body)
	}

	// Nothing above wrote anything.
	list := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions", "", nil, owner)
	var got revisionListDTO
	if err := json.Unmarshal(list.Body.Bytes(), &got); err != nil || len(got.Revisions) != 4 {
		t.Errorf("revisions after refusals = %d %s, want 4", len(got.Revisions), list.Body)
	}
}

func TestRestoreRouteRejectsABadRequestShape(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie, revs := env.restorableMember(t, "maya")
	cur := revs[3].ID
	tests := map[string]struct{ body, field string }{
		"missing merge": {`{"current_revision_id":"` + cur + `","mode":"restore_and_merge"}`, "merge"},
		"null merge":    {`{"current_revision_id":"` + cur + `","mode":"restore_and_merge","merge":null}`, "merge"},
		"merge object":  {`{"current_revision_id":"` + cur + `","mode":"restore_only","merge":{"section_pairs":[]}}`, "merge"},
		"not a uuid":    {`{"current_revision_id":"nope","mode":"restore_only"}`, "current_revision_id"},
		"uuid v4":       {`{"current_revision_id":"3f2b8c1e-5d4a-4b6f-9a1e-2c7d8e9f0a1b","mode":"restore_only"}`, "current_revision_id"},
		"no current":    {`{"mode":"restore_only"}`, "current_revision_id"},
		"empty current": {`{"current_revision_id":"","mode":"restore_only"}`, "current_revision_id"},
		"no mode":       {`{"current_revision_id":"` + cur + `"}`, "mode"},
		"unknown mode":  {`{"current_revision_id":"` + cur + `","mode":"nuke"}`, "mode"},
	}
	for name, tc := range tests {
		w := doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), tc.body, nil, cookie)
		assertError(t, w, http.StatusBadRequest, "invalid_input")
		if !strings.Contains(w.Body.String(), `"details":[{"field":"`+tc.field+`"`) {
			t.Errorf("%s: body = %s, want the first detail on %s", name, w.Body, tc.field)
		}
	}
	// A null merge is the same as an omitted one.
	w := doJSON(env.handler, http.MethodPost, restoreURL(revs[2].ID), `{"current_revision_id":"`+cur+`","mode":"restore_only","merge":null}`, nil, cookie)
	if w.Code != http.StatusOK {
		t.Errorf("null merge = %d %s", w.Code, w.Body)
	}
}

func TestRestoreRouteSchemaMismatchIsInternalError(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := context.Background()
	userID, cookie := env.activeMember(t, "maya")
	bad, latest := domain.NewID(), domain.NewID()
	now := time.Now().UTC()
	err := env.store.InTx(ctx, func(tx domain.Tx) error {
		for i, id := range []string{bad, latest} {
			schema := 1
			if i == 0 {
				schema = 2
			}
			if err := tx.CreateProfileRevision(ctx, domain.ProfileRevision{
				ID: id, UserID: userID, Version: i + 1, SnapshotJSON: historySnapshot, SnapshotSchemaVersion: schema,
				ContentHash: strings.Repeat("a", 63) + string(rune('a'+i)), CreatedBy: "user", CreatedAt: now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w := doJSON(env.handler, http.MethodPost, restoreURL(bad), restoreBody(latest), nil, cookie)
	assertError(t, w, http.StatusInternalServerError, "internal_error")
	if strings.Contains(w.Body.String(), "Jordan Example") {
		t.Errorf("500 reveals the snapshot: %s", w.Body)
	}
}

func TestRestoreRouteRefusesPasswordGatedMembers(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	user, temporary, err := env.app.CreateMemberWithTemporaryPassword(t.Context(), "gated", false)
	if err != nil {
		t.Fatal(err)
	}
	_, ids := env.seedRevisions(t, user.ID, 2)
	gated := env.login(t, "gated", temporary)
	assertError(t, doJSON(env.handler, http.MethodPost, restoreURL(ids[1]), restoreBody(ids[2]), nil, gated), http.StatusForbidden, "forbidden")
}

func TestRestoreMergeRouteAppliesPairsConflictsAndKeptEntries(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := context.Background()
	userID, cookie := env.activeMember(t, "maya")
	session := env.sessionFor(t, cookie)

	profile, err := env.app.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	workID := profile.Sections[0].ID
	if _, err := env.app.SaveProfileBasics(ctx, session, app.BasicsInput{ExpectedVersion: 0, Name: "Jordan Example", Custom: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	e1, err := env.app.CreateProfileEntry(ctx, session, workID, json.RawMessage(`{"name":"Acme","position":"Engineer","startDate":"2022"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	e2, err := env.app.CreateProfileEntry(ctx, session, workID, json.RawMessage(`{"name":"Beta","position":"Intern","startDate":"2019"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	revsPage, err := env.app.ListProfileRevisions(ctx, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	targetRev := revsPage.Revisions[0]

	// Drift in SQLite: add newer work section, update+move e1, delete e2 and recreate in newer section, add kept entry.
	newerWork := domain.ProfileSection{ID: domain.NewID(), UserID: userID, Slug: "recent-work", Title: "Recent Work", EntryType: domain.EntryTypeWork, SortOrder: 20, IsCustom: true, Version: 1}
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateProfileSection(ctx, newerWork)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.UpdateProfileEntry(ctx, session, e1.ID, e1.Version, json.RawMessage(`{"name":"Acme","position":"Staff Engineer","startDate":"2022"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		cur, err := tx.ProfileEntryByID(ctx, userID, e1.ID)
		if err != nil {
			return err
		}
		cur.SectionID = newerWork.ID
		cur.Version++
		return tx.UpdateProfileEntryForRestore(ctx, cur)
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.app.DeleteProfileEntry(ctx, session, e2.ID, e2.Version); err != nil {
		t.Fatal(err)
	}
	replacement, err := env.app.CreateProfileEntry(ctx, session, newerWork.ID, json.RawMessage(`{"name":"Beta","position":"Senior Intern","startDate":"2019"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := env.app.CreateProfileEntry(ctx, session, newerWork.ID, json.RawMessage(`{"name":"Gamma","position":"Lead","startDate":"2024"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	latestPage, err := env.app.ListProfileRevisions(ctx, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	latestRev := latestPage.Revisions[0]

	body := `{
		"current_revision_id":"` + latestRev.ID + `",
		"mode":"restore_and_merge",
		"merge":{
			"section_pairs":[{"restored_section_id":"` + workID + `","current_section_id":"` + newerWork.ID + `"}],
			"entry_pairs":[{"restored_entry_id":"` + e2.ID + `","current_entry_id":"` + replacement.ID + `"}],
			"conflict_resolutions":[
				{"entry_id":"` + e1.ID + `","keep":"current"},
				{"entry_id":"` + replacement.ID + `","keep":"restored"}
			],
			"keep_current_entry_ids":["` + kept.ID + `"]
		}
	}`
	w := doJSON(env.handler, http.MethodPost, restoreURL(targetRev.ID), body, nil, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("restore_and_merge = %d %s", w.Code, w.Body)
	}
	var res restoreDTO
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Restored || res.Revision.Version != latestRev.Version+1 {
		t.Fatalf("response = %+v, want restored=true version=%d", res, latestRev.Version+1)
	}

	gotProfile, err := env.app.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	var workSec, newerSec *domain.ProfileSection
	for i := range gotProfile.Sections {
		if gotProfile.Sections[i].ID == workID {
			workSec = &gotProfile.Sections[i]
		} else if gotProfile.Sections[i].ID == newerWork.ID {
			newerSec = &gotProfile.Sections[i]
		}
	}
	if workSec == nil || len(workSec.Entries) != 3 {
		t.Fatalf("work entries = %+v, want 3 entries", workSec)
	}
	if workSec.Entries[0].ID != e1.ID || workSec.Entries[0].Data["position"] != "Staff Engineer" || workSec.Entries[0].SortOrder != 0 {
		t.Errorf("entry 0 = %+v, want e1 kept current at sort_order 0", workSec.Entries[0])
	}
	if workSec.Entries[1].ID != replacement.ID || workSec.Entries[1].Data["position"] != "Intern" || workSec.Entries[1].SortOrder != 1 {
		t.Errorf("entry 1 = %+v, want replacement with restored content at sort_order 1", workSec.Entries[1])
	}
	if workSec.Entries[2].ID != kept.ID || workSec.Entries[2].SortOrder != 2 {
		t.Errorf("entry 2 = %+v, want kept at sort_order 2", workSec.Entries[2])
	}
	if newerSec == nil || !newerSec.IsHidden || len(newerSec.Entries) != 0 {
		t.Errorf("newerWork = %+v, want hidden with 0 live entries", newerSec)
	}
	// Verify e2 stayed soft-deleted in SQLite.
	inactive, err := env.store.ProfileEntriesByIDs(ctx, userID, []string{e2.ID})
	if err != nil || len(inactive) != 1 || inactive[0].DeletedAt == nil {
		t.Errorf("e2 = %+v, %v, want soft-deleted", inactive, err)
	}
}

func TestRestoreMergeRouteErrorsAndOpenAPISchema(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := context.Background()
	userID, cookie := env.activeMember(t, "maya")
	noorID, noorCookie := env.activeMember(t, "noor")
	session := env.sessionFor(t, cookie)
	noorSession := env.sessionFor(t, noorCookie)
	noorProfile, err := env.app.GetProfile(ctx, noorID)
	if err != nil {
		t.Fatal(err)
	}
	foreignWorkID := noorProfile.Sections[0].ID
	foreignEntry, err := env.app.CreateProfileEntry(ctx, noorSession, foreignWorkID, json.RawMessage(`{"name":"Other","position":"Eng","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}

	profile, err := env.app.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	workID := profile.Sections[0].ID
	eduID := profile.Sections[1].ID
	e1, err := env.app.CreateProfileEntry(ctx, session, workID, json.RawMessage(`{"name":"Acme","position":"Engineer","startDate":"2022"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	targetPage, err := env.app.ListProfileRevisions(ctx, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	targetID := targetPage.Revisions[0].ID

	// Update e1 to create a conflict, and add a newer section.
	if _, err := env.app.UpdateProfileEntry(ctx, session, e1.ID, e1.Version, json.RawMessage(`{"name":"Acme","position":"Director","startDate":"2022"}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	newerEdu := domain.ProfileSection{ID: domain.NewID(), UserID: userID, Slug: "edu-2", Title: "More Edu", EntryType: domain.EntryTypeEducation, SortOrder: 20, IsCustom: true, Version: 1}
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateProfileSection(ctx, newerEdu)
	}); err != nil {
		t.Fatal(err)
	}
	newerEduEntry, err := env.app.CreateProfileEntry(ctx, session, newerEdu.ID, json.RawMessage(`{"institution":"U","area":"CS","studyType":"BS"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	latestPage, err := env.app.ListProfileRevisions(ctx, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	curID := latestPage.Revisions[0].ID

	// 400 when omitted conflict_resolutions.
	w := doJSON(env.handler, http.MethodPost, restoreURL(targetID), `{"current_revision_id":"`+curID+`","mode":"restore_and_merge","merge":{}}`, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.conflict_resolutions"`) {
		t.Errorf("omitted conflict body = %s", w.Body)
	}

	// 400 when incompatible entry_type in section_pairs (includes index 0).
	badType := `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"section_pairs":[{"restored_section_id":"` + workID + `","current_section_id":"` + newerEdu.ID + `"}],"conflict_resolutions":[{"entry_id":"` + e1.ID + `","keep":"restored"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), badType, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.section_pairs.current_section_id"`) || !strings.Contains(w.Body.String(), `"index":0`) {
		t.Errorf("bad section_type body = %s", w.Body)
	}

	// 400 when keep_current_entry_ids uses an unpaired newer section.
	unpairedKeep := `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"keep_current_entry_ids":["` + newerEduEntry.ID + `"],"conflict_resolutions":[{"entry_id":"` + e1.ID + `","keep":"restored"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), unpairedKeep, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.keep_current_entry_ids"`) {
		t.Errorf("unpaired keep body = %s", w.Body)
	}

	// 400 when keep enum is invalid.
	badKeep := `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"conflict_resolutions":[{"entry_id":"` + e1.ID + `","keep":"bad"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), badKeep, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.conflict_resolutions.keep"`) {
		t.Errorf("bad keep body = %s", w.Body)
	}

	// 400 when entry_id is omitted or empty in conflict_resolutions (both report merge.conflict_resolutions with index).
	for name, body := range map[string]string{
		"omitted entry_id": `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"conflict_resolutions":[{"keep":"current"}]}}`,
		"empty entry_id":   `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"conflict_resolutions":[{"entry_id":"","keep":"current"}]}}`,
	} {
		w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), body, nil, cookie)
		assertError(t, w, http.StatusBadRequest, "invalid_input")
		if !strings.Contains(w.Body.String(), `"field":"merge.conflict_resolutions"`) || !strings.Contains(w.Body.String(), `"index":0`) {
			t.Errorf("%s body = %s, want field merge.conflict_resolutions and index 0", name, w.Body)
		}
	}

	// 400 when duplicate section_pairs or foreign current_section_id is supplied.
	dupSection := `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"section_pairs":[{"restored_section_id":"` + eduID + `","current_section_id":"` + newerEdu.ID + `"},{"restored_section_id":"` + eduID + `","current_section_id":"` + domain.NewID() + `"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), dupSection, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.section_pairs.restored_section_id"`) || !strings.Contains(w.Body.String(), `"index":1`) {
		t.Errorf("dup section body = %s", w.Body)
	}

	foreignSection := `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"section_pairs":[{"restored_section_id":"` + workID + `","current_section_id":"` + foreignWorkID + `"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), foreignSection, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.section_pairs.current_section_id"`) || !strings.Contains(w.Body.String(), `"index":0`) {
		t.Errorf("foreign section body = %s", w.Body)
	}

	// 400 when foreign entry ID is supplied in keep_current_entry_ids.
	foreignKeep := `{"current_revision_id":"` + curID + `","mode":"restore_and_merge","merge":{"keep_current_entry_ids":["` + foreignEntry.ID + `"],"conflict_resolutions":[{"entry_id":"` + e1.ID + `","keep":"restored"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), foreignKeep, nil, cookie)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if !strings.Contains(w.Body.String(), `"field":"merge.keep_current_entry_ids"`) {
		t.Errorf("foreign keep body = %s", w.Body)
	}

	// 409 when current_revision_id is stale, even with invalid merge content.
	stale := `{"current_revision_id":"` + targetID + `","mode":"restore_and_merge","merge":{"section_pairs":[{"restored_section_id":"` + eduID + `","current_section_id":"` + domain.NewID() + `"}]}}`
	w = doJSON(env.handler, http.MethodPost, restoreURL(targetID), stale, nil, cookie)
	assertError(t, w, http.StatusConflict, "conflict")
	if !strings.Contains(w.Body.String(), `"field":"current_revision_id"`) {
		t.Errorf("stale body = %s", w.Body)
	}

	// Confirm none of the error requests mutated profile state or revisions.
	afterProfile, err := env.app.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	afterRevs, err := env.app.ListProfileRevisions(ctx, userID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRevs.Revisions) != len(latestPage.Revisions) || afterRevs.Revisions[0].ID != curID {
		t.Errorf("revisions mutated on error responses: got %d (%s), want %d (%s)", len(afterRevs.Revisions), afterRevs.Revisions[0].ID, len(latestPage.Revisions), curID)
	}
	if afterProfile.Sections[0].Entries[0].Data["position"] != "Director" {
		t.Errorf("entry mutated on error responses: %+v", afterProfile.Sections[0].Entries[0].Data)
	}

	// Verify OpenAPI schema exposes typed merge fields.
	spec, err := OpenAPISpec()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Properties map[string]any `json:"properties"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	restoreBodySchema, ok := doc.Components.Schemas["RestoreInputBody"]
	if !ok {
		t.Fatal("RestoreInputBody missing from OpenAPI schemas")
	}
	mergeProp := restoreBodySchema.Properties["merge"]
	for _, prop := range []string{"section_pairs", "entry_pairs", "conflict_resolutions", "keep_current_entry_ids"} {
		if _, exists := mergeProp.Properties[prop]; !exists {
			t.Errorf("RestoreInputBody.properties.merge missing property %q", prop)
		}
	}
}

func checkpointURL(id string) string {
	return testBase + "/api/v1/profile/revisions/" + id + "/checkpoints"
}

func checkpointBody(name string) string {
	b, _ := json.Marshal(map[string]string{"name": name})
	return string(b)
}

type checkpointErrorDTO struct {
	Code    string `json:"code"`
	Details []struct {
		Field string `json:"field"`
	} `json:"details"`
}

func TestCreateCheckpointNamesARevisionWithoutChangingTheProfile(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	_, ids := env.seedRevisions(t, userID, 3)

	w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[2]), checkpointBody("  Before import  "), nil, cookie)
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	var created struct {
		Name      string `json:"name"`
		CreatedAt string `json:"created_at"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.Name != "Before import" {
		t.Fatalf("created = %+v, %v", created, err)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`).MatchString(created.CreatedAt) {
		t.Errorf("created_at = %q, want millisecond UTC", created.CreatedAt)
	}

	// The badge shows on the list and the detail, and no revision was appended.
	list := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions", "", nil, cookie)
	var page struct {
		Revisions []struct {
			ID          string `json:"id"`
			Checkpoints []struct {
				Name string `json:"name"`
			} `json:"checkpoints"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Revisions) != 3 {
		t.Fatalf("list = %s, %v, want 3 revisions", list.Body, err)
	}
	for _, r := range page.Revisions {
		want := 0
		if r.ID == ids[2] {
			want = 1
		}
		if len(r.Checkpoints) != want {
			t.Errorf("revision %s has %d checkpoints, want %d", r.ID, len(r.Checkpoints), want)
		}
	}
	detail := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions/"+ids[2], "", nil, cookie)
	if !strings.Contains(detail.Body.String(), `"checkpoints":[{"name":"Before import"`) {
		t.Errorf("detail = %s, want the checkpoint", detail.Body)
	}
}

func TestCreateCheckpointRefusals(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, owner := env.activeMember(t, "maya")
	_, other := env.activeMember(t, "noor")
	admin := env.login(t, "admin", "admin-secret-password")
	_, ids := env.seedRevisions(t, userID, 2)
	body := checkpointBody("Stable")

	if w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), body, nil, owner); w.Code != http.StatusCreated {
		t.Fatalf("first create = %d %s", w.Code, w.Body)
	}
	dup := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), checkpointBody(" Stable "), nil, owner)
	assertError(t, dup, http.StatusConflict, "conflict")
	var dupBody checkpointErrorDTO
	if err := json.Unmarshal(dup.Body.Bytes(), &dupBody); err != nil || len(dupBody.Details) != 1 || dupBody.Details[0].Field != "name" {
		t.Errorf("duplicate body = %s, want details[0].field name", dup.Body)
	}

	assertError(t, doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), body, nil), http.StatusUnauthorized, "unauthorized")
	assertError(t, doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), body, nil, admin), http.StatusForbidden, "forbidden")
	for name, id := range map[string]string{"another member": ids[1], "unknown": domain.NewID(), "malformed": "nope"} {
		w := doJSON(env.handler, http.MethodPost, checkpointURL(id), checkpointBody("Mine"), nil, other)
		assertError(t, w, http.StatusNotFound, "not_found")
		if strings.Contains(w.Body.String(), "details") {
			t.Errorf("%s: 404 body = %s", name, w.Body)
		}
	}
	for _, value := range map[string]string{"missing": omitMember, "empty": "", "wrong": domain.NewID()} {
		w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[2]), checkpointBody("Gated"), map[string]string{memberHeaderName: value}, owner)
		assertMemberRefusal(t, w)
	}
	cross := map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}
	if w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[2]), checkpointBody("Evil"), cross, owner); w.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d %s", w.Code, w.Body)
	}

	// Only the one accepted name exists: nothing above wrote.
	list := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile/revisions", "", nil, owner)
	if n := strings.Count(list.Body.String(), `"name":`); n != 1 {
		t.Errorf("checkpoints after refusals = %d in %s, want 1", n, list.Body)
	}
}

func TestCreateCheckpointRefusesPasswordGatedMembers(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	user, temporary, err := env.app.CreateMemberWithTemporaryPassword(t.Context(), "gated", false)
	if err != nil {
		t.Fatal(err)
	}
	_, ids := env.seedRevisions(t, user.ID, 1)
	gated := env.login(t, "gated", temporary)
	w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), checkpointBody("Gated"), nil, gated)
	assertError(t, w, http.StatusForbidden, "forbidden")
	var body checkpointErrorDTO
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Details) == 0 || body.Details[0].Field != "must_change_password" {
		t.Errorf("body = %s, want details[0].field must_change_password", w.Body)
	}
	counts, err := env.store.CheckpointCountForRevision(t.Context(), user.ID, ids[1])
	if err != nil || counts != 0 {
		t.Errorf("checkpoints written for a gated member = %d, %v", counts, err)
	}
}

func TestCreateCheckpointStopsAtFiftyPerRevision(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	_, ids := env.seedRevisions(t, userID, 2)
	// 50 is the documented limit (REST 8.5); the literal keeps this test honest if the constant moves.
	for i := 0; i < 50; i++ {
		w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), checkpointBody(fmt.Sprintf("c%02d", i)), nil, cookie)
		if w.Code != http.StatusCreated {
			t.Fatalf("checkpoint %d = %d %s", i, w.Code, w.Body)
		}
	}
	capRefusal := func(name, body string) {
		t.Helper()
		w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), body, nil, cookie)
		assertError(t, w, http.StatusConflict, "conflict")
		var got struct {
			Message string `json:"message"`
			checkpointErrorDTO
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Details) != 1 || got.Details[0].Field != "name" {
			t.Errorf("%s: body = %s, want details[0].field name", name, w.Body)
		}
		if !strings.Contains(got.Message, "at most 50 checkpoints") {
			t.Errorf("%s: message = %q, want the cap message", name, got.Message)
		}
	}
	capRefusal("51st distinct name", checkpointBody("extra"))
	// On a full revision the cap is reported first, even for a name that is also a duplicate.
	capRefusal("duplicate at capacity", checkpointBody("c00"))

	// The cap is per revision.
	if w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[2]), checkpointBody("extra"), nil, cookie); w.Code != http.StatusCreated {
		t.Errorf("other revision = %d %s", w.Code, w.Body)
	}
	if n, err := env.store.CheckpointCountForRevision(t.Context(), userID, ids[1]); err != nil || n != 50 {
		t.Errorf("stored checkpoints = %d, %v, want 50", n, err)
	}
}

func TestCreateCheckpointRejectsInvalidNames(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	userID, cookie := env.activeMember(t, "maya")
	_, ids := env.seedRevisions(t, userID, 1)
	for name, body := range map[string]string{
		"whitespace":   checkpointBody("  \t "),
		"empty":        checkpointBody(""),
		"newline":      checkpointBody("a\nb"),
		"control":      checkpointBody("a\u0000b"),
		"line sep":     checkpointBody("a\u2028b"),
		"para sep":     checkpointBody("a\u2029b"),
		"101 runes":    checkpointBody(strings.Repeat("é", 101)),
		"missing name": `{}`,
		"not a string": `{"name":5}`,
	} {
		w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), body, nil, cookie)
		assertError(t, w, http.StatusBadRequest, "invalid_input")
		var got checkpointErrorDTO
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Details) == 0 || !strings.HasSuffix(got.Details[0].Field, "name") {
			t.Errorf("%s: body = %s, want a detail on name", name, w.Body)
		}
	}
	// 100 runes pass even though they are 200 bytes: the limit is in characters.
	if w := doJSON(env.handler, http.MethodPost, checkpointURL(ids[1]), checkpointBody(strings.Repeat("é", 100)), nil, cookie); w.Code != http.StatusCreated {
		t.Errorf("100 runes = %d %s", w.Code, w.Body)
	}
}
