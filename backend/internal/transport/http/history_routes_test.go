package httptransport

import (
	"context"
	"encoding/json"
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

func restoreBody(current string) string {
	return `{"current_revision_id":"` + current + `","mode":"restore_only"}`
}

// restorableMember saves basics and an entry (revisions 1 starting, 2 basics, 3 entry) and then
// renames the member, so revision 3 is a target that differs from the live profile.
func (e *authTestEnv) restorableMember(t *testing.T, username string) (userID string, cookie *http.Cookie, revs []domain.ProfileRevision) {
	t.Helper()
	ctx := context.Background()
	userID, cookie = e.activeMember(t, username)
	if _, err := e.app.SaveProfileBasics(ctx, userID, app.BasicsInput{ExpectedVersion: 0, Name: "Jordan Example", Custom: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	profile, err := e.app.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.CreateProfileEntry(ctx, userID, profile.Sections[0].ID, json.RawMessage(`{"name":"Acme","position":"Engineer","startDate":"2022"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.SaveProfileBasics(ctx, userID, app.BasicsInput{ExpectedVersion: 1, Name: "Renamed", Custom: json.RawMessage(`{}`)}); err != nil {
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
		"merge mode":    {`{"current_revision_id":"` + cur + `","mode":"restore_and_merge","merge":{}}`, "mode"},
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
