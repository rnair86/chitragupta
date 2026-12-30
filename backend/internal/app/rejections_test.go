package app

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestExportRefusesStoredContentItCannotRender(t *testing.T) {
	for name, content := range map[string]string{
		"another schema version": `{"content_schema_version":2}`,
		"not an object":          `[]`,
		"wrong shape":            `{"content_schema_version":1,"sections":1}`,
		"unknown entry type":     `{"content_schema_version":1,"sections":[{"slug":"x","entry_type":"nope"}]}`,
	} {
		env := newExportEnv(t, Options{})
		syncOne(t, env.app, builtin("v1", themeA))
		id := env.newDocument("Acme")
		key := documentVersionKey{id, 1}
		revision := env.store.revisions[key]
		revision.ContentJSON = content
		env.store.revisions[key] = revision

		got, err := env.export(id, 0)
		if err == nil || got.DownloadURL != "" || env.renderer.callCount() != 0 || len(env.store.artifacts) != 0 {
			t.Errorf("%s: Export = %+v, %v after %d renders", name, got, err, env.renderer.callCount())
		}
	}
}

func TestExportStoresNothingWhenTheToolchainIsUnknown(t *testing.T) {
	env := newExportEnv(t, Options{})
	syncOne(t, env.app, builtin("v1", themeA))
	env.renderer.toolchainErr = errInjected

	got, err := env.export(env.newDocument("Acme"), 0)
	if !errors.Is(err, errInjected) || got.DownloadURL != "" || len(env.store.artifacts) != 0 {
		t.Errorf("Export = %+v, %v with %d artifacts", got, err, len(env.store.artifacts))
	}
}

func TestExportRefusesAStoredArtifactOverTheSizeCapWhenTheFileIsAsked(t *testing.T) {
	env := newExportEnv(t, Options{})
	syncOne(t, env.app, builtin("v1", themeA))
	id := env.newDocument("Acme")
	if _, err := env.export(id, 0); err != nil {
		t.Fatal(err)
	}
	for key, artifact := range env.store.artifacts {
		artifact.Bytes = make([]byte, domain.MaxArtifactBytes+1)
		env.store.artifacts[key] = artifact
	}

	got, err := env.app.Export(t.Context(), ExportRequest{UserID: env.auth.User.ID, DocumentID: id, IncludeFile: true})
	wantErrorCode(t, err, domain.CodeRenderFailed)
	if got.PDF != nil {
		t.Errorf("returned %d bytes with the refusal", len(got.PDF))
	}
}

func TestExportNeedsARendererAndASigningKey(t *testing.T) {
	env := newSaveEnv(t, Options{})
	env.app.renderer = nil
	if _, err := env.app.Export(t.Context(), ExportRequest{UserID: env.auth.User.ID, DocumentID: "d"}); err == nil {
		t.Error("exported without a renderer")
	}

	unloaded := newSaveEnv(t, Options{Renderer: &fakeRenderer{fonts: []domain.FontFamily{{Family: "Lato", Source: domain.FontBundled}}}})
	syncOne(t, unloaded.app, builtin("v1", themeA))
	saved, _ := unloaded.mustSave(createInput(""))
	got, err := unloaded.app.Export(t.Context(), ExportRequest{UserID: unloaded.auth.User.ID, DocumentID: saved.Document.ID})
	if err == nil || got.DownloadURL != "" {
		t.Errorf("Export without a signing key = %+v, %v", got, err)
	}
}

func TestDownloadRefusesASignedLinkWithUnusableClaims(t *testing.T) {
	env := newExportEnv(t, Options{})
	claims := linkClaims{User: env.auth.User.ID, Document: env.auth.User.ID, Version: 1, Format: domain.FormatPDF, Expires: env.now.Unix() + 60}
	for name, change := range map[string]func(c *linkClaims){
		"user not a UUID":     func(c *linkClaims) { c.User = "x" },
		"document not a UUID": func(c *linkClaims) { c.Document = "x" },
		"version zero":        func(c *linkClaims) { c.Version = 0 },
		"another format":      func(c *linkClaims) { c.Format = "docx" },
	} {
		bad := claims
		change(&bad)
		token, err := env.app.signLink(bad)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: error = %v, want not found", name, err)
		}
	}
	// Signed payloads that are not the claims object, and an unsigned one that is not base64.
	for name, token := range map[string]string{
		"not claims": "bm90IGpzb24." + env.app.sign("bm90IGpzb24"),
		"not base64": "!!." + env.app.sign("!!"),
	} {
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: error = %v, want not found", name, err)
		}
	}
}

func TestLoadSigningKeyRefusesAStoredKeyOfTheWrongSize(t *testing.T) {
	for _, stored := range []string{"c2hvcnQ=", "not base64!"} {
		store := newFakeStore()
		store.settings[signingKeySetting] = stored
		svc := New(store, &fakeHasher{})
		if err := svc.LoadSigningKey(t.Context()); err == nil || len(svc.signingKey) != 0 || store.settings[signingKeySetting] != stored {
			t.Errorf("%q: error = %v, key of %d bytes", stored, err, len(svc.signingKey))
		}
	}
}

func TestEntryDataMustBeOneJSONObject(t *testing.T) {
	svc, store, userID := newMember(t)
	session, work := memberSession(store, userID), sectionID(t, svc, userID, "work")
	for _, data := range []string{``, `[]`, `null`, `{} {}`} {
		_, err := svc.CreateProfileEntry(t.Context(), session, work, json.RawMessage(data), domain.DisplayFlags{})
		if de := wantErrorCode(t, err, "invalid_input"); de.Details[0].Field != "data" {
			t.Errorf("%q: details = %+v", data, de.Details)
		}
	}
	if len(store.profileEntries) != 0 {
		t.Errorf("a refused write stored %d entries", len(store.profileEntries))
	}
}

func TestSeedMemberRules(t *testing.T) {
	store := newFakeStore()
	svc := New(store, &fakeHasher{})
	if _, err := svc.CreateSeedMember(t.Context(), "short", false); !errors.Is(err, domain.ErrInvalidInput) || len(store.users) != 0 {
		t.Errorf("short password: %v with %d users", err, len(store.users))
	}
	if _, err := svc.CreateMember(t.Context(), "someone", memberPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSeedMember(t.Context(), memberPassword, false); !errors.Is(err, domain.ErrConflict) || len(store.users) != 1 {
		t.Errorf("with a member present: %v with %d users", err, len(store.users))
	}
	store.users["admin-demo"] = domain.User{ID: "admin-demo", Username: "demo", Role: domain.RoleAdmin}
	if _, err := svc.CreateSeedMember(t.Context(), memberPassword, true); !errors.Is(err, domain.ErrConflict) || len(store.users) != 2 {
		t.Errorf("admin named demo: %v with %d users", err, len(store.users))
	}
}

func TestUsernamesAreCheckedAndUnique(t *testing.T) {
	svc, store, _ := newMember(t)
	if _, err := svc.CreateMember(t.Context(), "No Spaces", memberPassword); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("invalid username: %v", err)
	}
	_, err := svc.CreateMember(t.Context(), "basicsmember", memberPassword)
	wantErrorCode(t, err, "conflict")
	_, _, err = svc.CreateAPITokenByUsername(t.Context(), "No Spaces", CreateTokenInput{})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("invalid token owner: %v", err)
	}
	if len(store.users) != 1 || len(store.apiTokens) != 0 {
		t.Errorf("stored %d users and %d tokens", len(store.users), len(store.apiTokens))
	}
}

func TestCreateAPITokenRejectsBadInput(t *testing.T) {
	svc, store, userID := newMember(t)
	never := -1 * svc.profileTokenTTL
	for name, in := range map[string]CreateTokenInput{
		"blank name":      {Name: " ", Scopes: []string{"read"}},
		"unknown scope":   {Name: "a", Scopes: []string{"everything"}},
		"negative expiry": {Name: "a", Scopes: []string{"read"}, ExpiresIn: &never},
	} {
		_, raw, err := svc.CreateAPIToken(t.Context(), userID, in)
		if err == nil || raw != "" || len(store.apiTokens) != 0 {
			t.Errorf("%s: CreateAPIToken = %q, %v", name, raw, err)
		}
	}
}

func TestOptionsSetTheLifetimesAndDefaultThem(t *testing.T) {
	defaults := New(newFakeStore(), &fakeHasher{})
	if defaults.SessionTTL() <= 0 || defaults.ProfileTokenTTL() <= 0 {
		t.Errorf("defaults = %v, %v", defaults.SessionTTL(), defaults.ProfileTokenTTL())
	}
	set := NewWithOptions(newFakeStore(), &fakeHasher{}, Options{SessionTTL: 2, ProfileTokenTTL: 3})
	if set.SessionTTL() != 2 || set.ProfileTokenTTL() != 3 {
		t.Errorf("set = %v, %v", set.SessionTTL(), set.ProfileTokenTTL())
	}
}
