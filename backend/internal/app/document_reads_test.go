package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (e *saveEnv) wantNotFound(userID, documentID string, version int, field string) {
	e.t.Helper()
	_, err := e.app.GetDocument(e.t.Context(), userID, documentID, version)
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != "not_found" || len(de.Details) != 1 || de.Details[0].Field != field {
		e.t.Errorf("GetDocument(%s, %d) = %v, want not_found on %s", documentID, version, err, field)
	}
}

func TestListDocumentsReturnsOnlyTheMembersHeads(t *testing.T) {
	env := newSaveEnv(t, Options{})
	first, _ := env.mustSave(createInput(""))
	env.now = env.now.Add(time.Minute)
	second, _ := env.mustSave(createInput(`"role":"Lead",`))

	got, err := env.app.ListDocuments(t.Context(), env.auth.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Documents) != 2 ||
		got.Documents[0].ID != second.Document.ID || got.Documents[1].ID != first.Document.ID {
		t.Fatalf("documents = %+v", got.Documents)
	}
	head := got.Documents[0]
	if head.Role != "Lead" || head.Template.Name != "Classic" || head.Template.BuiltinKey == nil ||
		*head.Template.BuiltinKey != "resume-classic" || head.UpdatedAt != "2026-12-13T15:01:00Z" {
		t.Errorf("head = %+v", head)
	}

	none, err := env.app.ListDocuments(t.Context(), domain.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(none); string(raw) != `{"documents":[]}` {
		t.Errorf("another member = %s", raw)
	}
}

func TestGetDocumentReturnsFrozenRevisions(t *testing.T) {
	env := newSaveEnv(t, Options{})
	created, _ := env.mustSave(createInput(`"jd_text":"Own ingestion.",`))
	id := created.Document.ID
	env.now = env.now.Add(time.Minute)
	env.mustSave(`{"schema_version":1,"document_id":"` + id + `","expected_version":1,"title":"Acme v2",` + selectWork("") + `}`)

	// A later profile edit never changes a saved revision.
	entry := env.store.profileEntries[workEntryID]
	entry.Data = map[string]any{"name": "Renamed", "position": "Engineer", "startDate": "2022-03"}
	env.store.profileEntries[workEntryID] = entry

	latest, err := env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Document.Version != 2 || latest.Document.Title != "Acme v2" || latest.Document.JDText != "Own ingestion." {
		t.Errorf("document = %+v", latest.Document)
	}
	if latest.Revision.Version != 2 || len(latest.Revisions) != 2 ||
		latest.Revisions[0].Version != 2 || latest.Revisions[1].Version != 1 {
		t.Fatalf("revision %d, list %+v", latest.Revision.Version, latest.Revisions)
	}
	if name := latest.Revision.APITokenName; name == nil || *name != "Workstation" {
		t.Errorf("token name = %v", name)
	}

	// An uppercase ID reads the same document.
	first, err := env.app.GetDocument(t.Context(), env.auth.User.ID, strings.ToUpper(id), 1)
	if err != nil {
		t.Fatal(err)
	}
	var content struct {
		Document struct {
			Title string `json:"title"`
		} `json:"document"`
		Sections []struct {
			Entries []struct {
				Data struct {
					Name string `json:"name"`
				} `json:"data"`
			} `json:"entries"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(first.Revision.Content, &content); err != nil {
		t.Fatal(err)
	}
	if content.Document.Title != "Acme" || content.Sections[0].Entries[0].Data.Name != "Example Robotics" {
		t.Errorf("content = %s", first.Revision.Content)
	}
	if !json.Valid(first.Revision.Theme) || string(first.Revision.Theme) == "" {
		t.Errorf("theme = %s", first.Revision.Theme)
	}

	env.wantNotFound(env.auth.User.ID, id, 3, "version")
	_, err = env.app.GetDocument(t.Context(), env.auth.User.ID, id, 3)
	var missing *domain.Error
	if !errors.As(err, &missing) || missing.Details[0].Message != "version 3 not found" {
		t.Errorf("missing version = %v", err)
	}
	env.wantNotFound(env.auth.User.ID, domain.NewID(), 0, "document_id")
	env.wantNotFound(domain.NewID(), id, 0, "document_id")
}

// Content that disagrees with its revision row about the schema version is a server fault.
func TestGetDocumentRejectsMismatchedContentVersion(t *testing.T) {
	env := newSaveEnv(t, Options{})
	created, _ := env.mustSave(createInput(""))
	for _, stored := range []string{`{"content_schema_version":2}`, `{"CONTENT_SCHEMA_VERSION":1}`, `{}`,
		`{"content_schema_version":"STORED-TEXT"}`, `{"content_schema_version":1,"sections":"not-a-list"}`, `{bad`} {
		for key, rev := range env.store.revisions {
			rev.ContentJSON = stored
			env.store.revisions[key] = rev
		}

		_, err := env.app.GetDocument(t.Context(), env.auth.User.ID, created.Document.ID, 0)
		wantInternalError(t, err)
		// The error is logged, so it must not repeat what was stored.
		if err != nil && strings.Contains(err.Error(), "STORED-TEXT") {
			t.Errorf("error repeats stored content: %v", err)
		}
	}
}

func wantInternalError(t *testing.T, err error) *domain.Error {
	t.Helper()
	var coded *domain.Error
	if err == nil || !errors.As(err, &coded) || coded.Code != "internal_error" ||
		coded.Message != "An unexpected error occurred" || len(coded.Details) != 0 {
		t.Fatalf("err = %v, want internal_error", err)
	}
	return coded
}

func TestGetDocumentReturnsCoverLetterContent(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	created, _ := env.mustSaveCoverLetter(coverCreate(""))
	id := created.Document.ID
	view, err := env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if view.Document.Kind != domain.DocumentCoverLetter || view.Document.Title != "Acme Cover" ||
		view.Document.Role != "Engineer" || view.Revision.Version != 1 ||
		view.Revision.ContentSchemaVersion != domain.CoverLetterSchemaVersion || len(view.Revisions) != 1 {
		t.Errorf("view = %+v", view)
	}
	content, err := domain.DecodeCoverLetterContent(view.Revision.Content, view.Revision.ContentSchemaVersion)
	if err != nil {
		t.Fatalf("content = %s: %v", view.Revision.Content, err)
	}
	if content.Markdown != "Hello **team**." || content.Document.Title != "Acme Cover" ||
		content.FrontMatter.SenderName != "" || len(content.Blocks) != 1 {
		t.Errorf("content = %+v", content)
	}
	if !json.Valid(view.Revision.Theme) || string(view.Revision.Theme) == "" {
		t.Errorf("theme = %s", view.Revision.Theme)
	}
}

func TestGetDocumentRejectsUnknownKindAndCorruptCoverLetter(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	created, _ := env.mustSaveCoverLetter(coverCreate(""))
	id := created.Document.ID
	key := documentVersionKey{id, 1}

	// A kind other than resume or cover_letter is never decoded as either.
	doc := env.store.documents[id]
	doc.Kind = "portfolio"
	env.store.documents[id] = doc
	_, err := env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0)
	wantInternalError(t, err)
	if strings.Contains(err.Error(), "portfolio") {
		t.Errorf("error repeats the stored kind: %v", err)
	}
	doc.Kind = domain.DocumentCoverLetter
	env.store.documents[id] = doc

	original := env.store.revisions[key]
	for name, stored := range map[string]string{
		"malformed json":     `{bad`,
		"non-canonical json": " " + original.ContentJSON,
		"wrong shape":        `{"content_schema_version":1}`,
		"unknown key":        strings.Replace(original.ContentJSON, `"markdown":`, `"leak":"SECRET-VALUE","markdown":`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			rev := original
			rev.ContentJSON = stored
			env.store.revisions[key] = rev
			_, err := env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0)
			wantInternalError(t, err)
			if strings.Contains(err.Error(), "SECRET-VALUE") {
				t.Errorf("error repeats stored content: %v", err)
			}
		})
	}

	// A resume revision with an unsupported column version is refused the same way.
	resumeEnv := newSaveEnv(t, Options{})
	resume, _ := resumeEnv.mustSave(createInput(""))
	resumeKey := documentVersionKey{resume.Document.ID, 1}
	storedResume := resumeEnv.store.revisions[resumeKey]
	storedResume.ContentSchemaVersion = 2
	storedResume.ContentJSON = strings.Replace(storedResume.ContentJSON, `"content_schema_version":1`, `"content_schema_version":2`, 1)
	resumeEnv.store.revisions[resumeKey] = storedResume
	_, err = resumeEnv.app.GetDocument(t.Context(), resumeEnv.auth.User.ID, resume.Document.ID, 0)
	wantInternalError(t, err)

	// Both the column and the body schema versions must be 1.
	for name, rev := range map[string]domain.DocumentRevision{
		"column version 2": func() domain.DocumentRevision {
			r := original
			r.ContentSchemaVersion = 2
			return r
		}(),
		"body version 2": func() domain.DocumentRevision {
			r := original
			r.ContentJSON = strings.Replace(r.ContentJSON, `"content_schema_version":1`, `"content_schema_version":2`, 1)
			return r
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			env.store.revisions[key] = rev
			_, err := env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0)
			wantInternalError(t, err)
		})
	}
	env.store.revisions[key] = original
	if _, err := env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0); err != nil {
		t.Errorf("restored revision = %v", err)
	}
}

func TestThemedReadsAddTemplateThemeAndToolchainFields(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	userID := env.auth.User.ID
	templateID := env.store.documents[id].TemplateID
	next := env.store.templateVersions[templateVersionKey{templateID, 1}]
	next.Version, next.DefaultThemeJSON = 2, themeB
	env.store.templateVersions[templateVersionKey{templateID, 2}] = next
	doc := env.store.documents[id]
	doc.ThemeOverridesJSON = `{"page":{"paper":"a4"}}`
	env.store.documents[id] = doc

	read := func() domain.DocumentViewWithTheme {
		t.Helper()
		view, err := env.app.GetDocumentWithTheme(t.Context(), userID, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	view := read()
	wantDefault, _ := domain.CanonicalTheme([]byte(themeA))
	gotDefault, err := domain.CanonicalTheme(view.Revision.TemplateDefaultTheme)
	if view.Document.Template.Version != 1 || view.Document.Template.LatestVersion != 2 ||
		string(view.Document.ThemeOverrides) != `{"page":{"paper":"a4"}}` || string(view.Revision.ThemeOverrides) != "{}" ||
		err != nil || gotDefault != wantDefault || view.Revision.ToolchainStale || len(view.Revisions) != 1 {
		t.Errorf("view = %+v", view)
	}

	// A revision from before overrides were stored reports the head's.
	legacy := env.store.revisions[documentVersionKey{id, 1}]
	legacy.ThemeOverridesJSON = ""
	env.store.revisions[documentVersionKey{id, 1}] = legacy
	if got := string(read().Revision.ThemeOverrides); got != `{"page":{"paper":"a4"}}` {
		t.Errorf("legacy overrides = %s", got)
	}

	list, err := env.app.ListDocumentsWithLatest(t.Context(), userID)
	if err != nil || len(list.Documents) != 1 || list.Documents[0].Template.LatestVersion != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	mcp, err := env.app.GetDocument(t.Context(), userID, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(mcp)
	for _, field := range []string{"latest_version", "theme_overrides", "template_default_theme", "toolchain_stale"} {
		if strings.Contains(string(raw), field) {
			t.Errorf("get_document gained %s", field)
		}
	}
}

func TestToolchainStaleComparesTheStoredPDF(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	if _, err := env.export(id, 0); err != nil {
		t.Fatal(err)
	}
	stale := func() bool {
		t.Helper()
		view, err := env.app.GetDocumentWithTheme(t.Context(), env.auth.User.ID, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return view.Revision.ToolchainStale
	}
	if stale() {
		t.Error("a PDF from this toolchain is stale")
	}
	revisionID := env.store.revisions[documentVersionKey{id, 1}].ID
	for key, artifact := range env.store.artifacts {
		if artifact.RevisionID != revisionID {
			continue
		}
		for _, change := range []func(*domain.Artifact){
			func(a *domain.Artifact) { a.FontFingerprint = "older" },
			func(a *domain.Artifact) { a.TypstVersion = "0.1.0" },
		} {
			older := artifact
			change(&older)
			env.store.artifacts[key] = older
			if !stale() {
				t.Errorf("artifact %s/%s is not stale", older.TypstVersion, older.FontFingerprint)
			}
		}
	}
	env.renderer.toolchainErr = errors.New("typst is gone")
	if stale() {
		t.Error("stale without a toolchain")
	}
	env.app.renderer = nil
	if stale() {
		t.Error("stale without a renderer")
	}
}
