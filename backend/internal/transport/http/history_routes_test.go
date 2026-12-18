package httptransport

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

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
	if len(page1.Revisions) != 25 || page1.Revisions[0].Version != 30 || page1.Revisions[24].Version != 6 ||
		page1.NextBeforeVersion == nil || *page1.NextBeforeVersion != 6 {
		t.Fatalf("page 1: %d rows, next %v", len(page1.Revisions), page1.NextBeforeVersion)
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
	// Null token fields are written out, not omitted.
	if !strings.Contains(w.Body.String(), `"api_token_id":null,"token_name":null`) {
		t.Errorf("null token fields missing from %.300s", w.Body)
	}

	// A save lands between the two calls.
	env.seedRevisionsAfter(t, userID, 31)
	w = doJSON(env.handler, http.MethodGet, url+"?before_version=6", "", nil, cookie)
	var page2 revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &page2); err != nil {
		t.Fatal(err)
	}
	if len(page2.Revisions) != 5 || page2.Revisions[0].Version != 5 || page2.Revisions[4].Version != 1 || page2.NextBeforeVersion != nil {
		t.Errorf("page 2: %d rows, next %v", len(page2.Revisions), page2.NextBeforeVersion)
	}
	if !strings.Contains(w.Body.String(), `"next_before_version":null`) {
		t.Errorf("next_before_version not an explicit null: %s", w.Body)
	}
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
	env.seedRevisions(t, userID, 25)
	w = doJSON(env.handler, http.MethodGet, url, "", nil, cookie)
	var page revisionListDTO
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || len(page.Revisions) != 25 || page.NextBeforeVersion != nil {
		t.Errorf("exactly 25: %d rows, next %v, err %v", len(page.Revisions), page.NextBeforeVersion, err)
	}
}

func TestListProfileRevisionsRejectsBadCursor(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := env.activeMember(t, "maya")
	for _, q := range []string{"?before_version=0", "?before_version=abc", "?before_version=-3", "?before_version=1.5", "?before_version="} {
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
