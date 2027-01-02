package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	fixtureCoverDocumentID = "01960a40-2000-7000-8000-000000000811"
	fixtureCoverJDText     = "Acme Corp is hiring a Senior Data Engineer to own streaming ingestion.\n\nYou will build Kafka pipelines and mentor engineers."
)

func coverLetterFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/save_cover_letter/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// newCoverLetterEnv is newSaveEnv with the built-in cover-letter template installed too.
func newCoverLetterEnv(t *testing.T, opts Options) *saveEnv {
	t.Helper()
	env := newSaveEnv(t, opts)
	if _, err := env.app.SyncBuiltinTemplates(t.Context(), []domain.BuiltinTemplate{{
		Key: domain.BuiltinCoverLetterKey, Kind: domain.DocumentCoverLetter, Name: "Classic Letter",
		Source: []byte("cover-letter-v1"), DefaultTheme: []byte(themeA),
	}}); err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *saveEnv) saveCoverLetter(input string) (domain.SaveResumeResult, []byte, error) {
	e.t.Helper()
	raw, err := e.app.SaveCoverLetter(e.t.Context(), e.auth, []byte(input))
	if err != nil {
		return domain.SaveResumeResult{}, nil, err
	}
	var result domain.SaveResumeResult
	if err := json.Unmarshal(raw, &result); err != nil {
		e.t.Fatalf("result %s: %v", raw, err)
	}
	return result, raw, nil
}

func (e *saveEnv) mustSaveCoverLetter(input string) (domain.SaveResumeResult, []byte) {
	e.t.Helper()
	result, raw, err := e.saveCoverLetter(input)
	if err != nil {
		e.t.Fatalf("save cover letter %s: %v", input, err)
	}
	return result, raw
}

func (e *saveEnv) wantCoverLetterCode(input, code string) *domain.Error {
	e.t.Helper()
	before := fmt.Sprint(len(e.store.documents), len(e.store.revisions), len(e.store.idempotency))
	_, _, err := e.saveCoverLetter(input)
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != code {
		e.t.Fatalf("save cover letter %s = %v, want %s", input, err, code)
	}
	if after := fmt.Sprint(len(e.store.documents), len(e.store.revisions), len(e.store.idempotency)); after != before {
		e.t.Errorf("a refused cover-letter save wrote rows: %s -> %s", before, after)
	}
	return de
}

func coverCreate(extra string) string {
	return `{"schema_version":1,"title":"Acme Cover","company":"Acme Corp","role":"Engineer",` + extra + `"markdown":"Hello **team**."}`
}

func coverAppend(id string, version int, extra string) string {
	return fmt.Sprintf(`{"schema_version":1,"document_id":%q,"expected_version":%d,`, id, version) + extra + `"markdown":"Updated paragraph."}`
}

func TestSaveCoverLetterCreateFromFixture(t *testing.T) {
	env := newCoverLetterEnv(t, Options{IdempotencyTTL: time.Hour})
	input := coverLetterFixture(t, "create.json")
	created, firstRaw := env.mustSaveCoverLetter(input)
	head, rev := created.Document, created.Revision

	if created.Outcome != domain.OutcomeCreated || head.Kind != domain.DocumentCoverLetter || head.Version != 1 ||
		head.Title != "Acme Corp - Senior Data Engineer Cover Letter" || head.Company != "Acme Corp" ||
		head.Role != "Senior Data Engineer" || head.UpdatedAt != "2026-12-13T15:00:00Z" {
		t.Errorf("head = %+v", head)
	}
	if head.Template.BuiltinKey == nil || *head.Template.BuiltinKey != domain.BuiltinCoverLetterKey ||
		head.Template.Name != "Classic Letter" || head.Template.Version != 1 {
		t.Errorf("template = %+v", head.Template)
	}
	if rev.Version != 1 || rev.ContentSchemaVersion != domain.CoverLetterSchemaVersion || rev.CreatedBy != domain.CreatedByAgent ||
		rev.APITokenID == nil || *rev.APITokenID != env.auth.Token.ID ||
		rev.APITokenName == nil || *rev.APITokenName != "Workstation" ||
		rev.SourceProfileRevisionID != nil {
		t.Errorf("revision = %+v, want nil source_profile_revision_id", rev)
	}
	stored := env.store.revisions[documentVersionKey{head.ID, 1}]
	content, err := domain.DecodeCoverLetterContent([]byte(stored.ContentJSON), stored.ContentSchemaVersion)
	if err != nil {
		t.Fatalf("stored content: %v\n%s", err, stored.ContentJSON)
	}
	if content.Document != (domain.ContentDocument{
		Title: "Acme Corp - Senior Data Engineer Cover Letter", Company: "Acme Corp", Role: "Senior Data Engineer",
	}) {
		t.Errorf("frozen document = %+v", content.Document)
	}
	if content.FrontMatter.RecipientName != "José García" || len(content.Blocks) == 0 {
		t.Errorf("frozen content = %+v", content)
	}
	if stored.ContentSchemaVersion != domain.CoverLetterSchemaVersion || stored.ThemeOverridesJSON != "{}" ||
		stored.SourceProfileRevisionID != "" || stored.TemplateID != head.Template.ID || stored.TemplateVersion != 1 {
		t.Errorf("stored revision = %+v", stored)
	}
	if got := env.store.documents[head.ID]; got.JDText != fixtureCoverJDText || got.Kind != domain.DocumentCoverLetter {
		t.Errorf("head row = %+v", got)
	}

	// A repeated key replays the original bytes and writes nothing.
	_, replay := env.mustSaveCoverLetter(input)
	if string(replay) != string(firstRaw) {
		t.Errorf("replay = %s\nwant %s", replay, firstRaw)
	}
	if len(env.store.documents) != 1 || len(env.store.revisions) != 1 || len(env.store.idempotency) != 1 {
		t.Errorf("replay wrote rows: %d documents, %d revisions, %d keys",
			len(env.store.documents), len(env.store.revisions), len(env.store.idempotency))
	}
}

func TestSaveCoverLetterAppendKeepsAndClearsMetadata(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	created, _ := env.mustSaveCoverLetter(coverLetterFixture(t, "create.json"))
	id := created.Document.ID
	firstStored := env.store.revisions[documentVersionKey{id, 1}]

	appended, _ := env.mustSaveCoverLetter(strings.Replace(
		coverLetterFixture(t, "append.json"), fixtureCoverDocumentID, id, 1))
	if appended.Outcome != domain.OutcomeAppended || appended.Document.ID != id || appended.Document.Version != 2 ||
		appended.Document.Title != created.Document.Title || appended.Document.Company != "Acme Corp" ||
		appended.Document.Role != "Senior Data Engineer" || appended.Document.Template.Version != 1 ||
		appended.Revision.Template.Version != 1 || appended.Revision.SourceProfileRevisionID != nil {
		t.Errorf("appended = %+v", appended)
	}
	const wantOverrides = `{"fonts":{"body":"Inter","heading":"Inter","size_pt":10.5},"colors":{"accent":"#1e3a5f"}}`
	wantTheme, err := domain.MergeThemeWithFonts(themeA, wantOverrides, domain.BundledFontFamilies, true)
	if err != nil {
		t.Fatal(err)
	}
	second := env.store.revisions[documentVersionKey{id, 2}]
	if second.ThemeOverridesJSON != wantOverrides || second.ThemeSnapshotJSON != wantTheme ||
		second.SourceProfileRevisionID != "" {
		t.Errorf("second revision = %+v\nwant theme %s", second, wantTheme)
	}
	head := env.store.documents[id]
	if head.JDText != fixtureCoverJDText {
		t.Errorf("append dropped jd_text: %q", head.JDText)
	}
	if env.store.revisions[documentVersionKey{id, 1}] != firstStored {
		t.Error("appending changed the earlier revision")
	}

	// Omitted fields keep the current head; "" clears company, role and jd_text.
	cleared, _ := env.mustSaveCoverLetter(coverAppend(id, 2, `"company":"","role":"","jd_text":"",`))
	if cleared.Outcome != domain.OutcomeAppended || cleared.Document.Version != 3 ||
		cleared.Document.Title != created.Document.Title || cleared.Document.Company != "" || cleared.Document.Role != "" {
		t.Errorf("cleared = %+v", cleared)
	}
	head = env.store.documents[id]
	if head.JDText != "" || head.ThemeOverridesJSON != wantOverrides {
		t.Errorf("head after clearing = %+v", head)
	}
	third := env.store.revisions[documentVersionKey{id, 3}]
	content, err := domain.DecodeCoverLetterContent([]byte(third.ContentJSON), third.ContentSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if content.Document != (domain.ContentDocument{Title: created.Document.Title}) || content.Markdown != "Updated paragraph." {
		t.Errorf("frozen content = %+v", content)
	}
	if third.ThemeOverridesJSON != wantOverrides {
		t.Errorf("omitted theme overrides were not kept: %s", third.ThemeOverridesJSON)
	}

	// A supplied title replaces the head's on append.
	retitled, _ := env.mustSaveCoverLetter(coverAppend(id, 3, `"title":"  New Title  ",`))
	if retitled.Document.Title != "New Title" || retitled.Document.Version != 4 {
		t.Errorf("retitled = %+v", retitled)
	}
}

func TestSaveCoverLetterCopyInheritsTemplateAndThemeDefaults(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	const overrides = `{"colors":{"accent":"#123456"}}`
	base, _ := env.mustSaveCoverLetter(coverCreate(`"jd_text":"Keep me on the base.","theme_overrides":` + overrides + `,`))
	baseID := base.Document.ID

	// A newer built-in version applies to new cover letters, not to a copy of an older one.
	if _, err := env.app.SyncBuiltinTemplates(t.Context(), []domain.BuiltinTemplate{{
		Key: domain.BuiltinCoverLetterKey, Kind: domain.DocumentCoverLetter, Name: "Classic Letter",
		Source: []byte("cover-letter-v2"), DefaultTheme: []byte(themeA),
	}}); err != nil {
		t.Fatal(err)
	}

	copied, _ := env.mustSaveCoverLetter(`{"schema_version":1,"base_document_id":"` + baseID + `","title":"Globex","markdown":"Hello team."}`)
	if copied.Outcome != domain.OutcomeCopied || copied.Document.ID == baseID || copied.Document.Version != 1 ||
		copied.Document.Kind != domain.DocumentCoverLetter || copied.Document.Title != "Globex" ||
		copied.Document.Company != "" || copied.Document.Role != "" || copied.Document.Template.Version != 1 ||
		copied.Revision.Template.Version != 1 || copied.Revision.SourceProfileRevisionID != nil {
		t.Errorf("copied = %+v", copied)
	}
	copyHead := env.store.documents[copied.Document.ID]
	if copyHead.JDText != "" || copyHead.ThemeOverridesJSON != overrides {
		t.Errorf("copy head = %+v, want empty jd_text and the base's overrides", copyHead)
	}
	copyRev := env.store.revisions[documentVersionKey{copied.Document.ID, 1}]
	wantSnapshot, err := domain.MergeThemeWithFonts(themeA, overrides, domain.BundledFontFamilies, false)
	if err != nil {
		t.Fatal(err)
	}
	if copyRev.ThemeOverridesJSON != overrides || copyRev.ThemeSnapshotJSON != wantSnapshot {
		t.Errorf("copy revision = %+v, want theme snapshot %s", copyRev, wantSnapshot)
	}
	content, err := domain.DecodeCoverLetterContent([]byte(copyRev.ContentJSON), copyRev.ContentSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if content.Document != (domain.ContentDocument{Title: "Globex"}) {
		t.Errorf("copy frozen document = %+v", content.Document)
	}
	if got := env.store.documents[baseID]; got.Version != 1 || got.JDText != "Keep me on the base." || got.ThemeOverridesJSON != overrides {
		t.Errorf("copy changed the base: %+v", got)
	}

	// Explicit metadata and overrides replace the copy's defaults; {} clears.
	explicit, _ := env.mustSaveCoverLetter(`{"schema_version":1,"base_document_id":"` + baseID + `","title":"Initech",` +
		`"company":"Initech","role":"Lead","jd_text":"New JD","theme_overrides":{},"markdown":"Hello."}`)
	explicitHead := env.store.documents[explicit.Document.ID]
	if explicitHead.Company != "Initech" || explicitHead.Role != "Lead" || explicitHead.JDText != "New JD" || explicitHead.ThemeOverridesJSON != "{}" {
		t.Errorf("explicit copy head = %+v", explicitHead)
	}
	replaced, _ := env.mustSaveCoverLetter(`{"schema_version":1,"base_document_id":"` + baseID + `","title":"Umbrella",` +
		`"theme_overrides":{"colors":{"accent":"#654321"}},"markdown":"Hello."}`)
	if got := env.store.documents[replaced.Document.ID].ThemeOverridesJSON; got != `{"colors":{"accent":"#654321"}}` {
		t.Errorf("replaced overrides = %s", got)
	}
}

func TestSaveCoverLetterIdempotencyAndCrossToolReuse(t *testing.T) {
	env := newCoverLetterEnv(t, Options{IdempotencyTTL: time.Hour})
	input := coverCreate(`"idempotency_key":"cl-1",`)
	first, firstRaw := env.mustSaveCoverLetter(input)

	env.now = env.now.Add(59 * time.Minute)
	env.mustSaveCoverLetter(coverAppend(first.Document.ID, 1, ""))
	_, replay := env.mustSaveCoverLetter(input)
	reordered := `{"markdown":"Hello **team**.","role":"Engineer","company":"Acme Corp","title":"Acme Cover",` +
		`"idempotency_key":"cl-1","schema_version":1}`
	_, replayReordered := env.mustSaveCoverLetter(reordered)
	if string(replay) != string(firstRaw) || string(replayReordered) != string(firstRaw) {
		t.Errorf("replay = %s\n%s\nwant %s", replay, replayReordered, firstRaw)
	}
	env.wantCoverLetterCode(strings.Replace(input, `"Acme Cover"`, `"Acme Cover "`, 1), "idempotency_key_reused")

	// A key used by save_resume is refused, and a cover-letter key is refused by save_resume.
	const sharedKey = `"idempotency_key":"shared-key",`
	env.mustSave(createInput(sharedKey))
	env.wantCoverLetterCode(coverCreate(sharedKey), "idempotency_key_reused")
	env.mustSaveCoverLetter(coverCreate(`"idempotency_key":"cover-only-key",`))
	env.wantCode(createInput(`"idempotency_key":"cover-only-key",`), "idempotency_key_reused")

	// Another token has its own keys.
	other := env.auth
	other.Token.ID, other.Token.TokenHash = domain.NewID(), "other"
	env.store.apiTokens[other.Token.ID] = other.Token
	mine := env.auth
	env.auth = other
	if got, _ := env.mustSaveCoverLetter(coverCreate(`"idempotency_key":"cl-1",`)); got.Document.ID == first.Document.ID {
		t.Error("another token replayed this token's key")
	}
	env.auth = mine

	// A failed call stores nothing, so its key runs again.
	bad := coverAppend(first.Document.ID, 99, `"idempotency_key":"k-fail",`)
	env.wantCoverLetterCode(bad, "conflict")
	env.mustSaveCoverLetter(coverAppend(first.Document.ID, 2, `"idempotency_key":"k-fail",`))
}

func TestSaveCoverLetterRechecksTheTokenBeforeReplay(t *testing.T) {
	changes := map[string]func(env *saveEnv, now time.Time){
		"revoked": func(env *saveEnv, now time.Time) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.RevokedAt = &now
			env.store.apiTokens[token.ID] = token
		},
		"scope missing": func(env *saveEnv, _ time.Time) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.Scopes = []domain.TokenScope{domain.ScopeRead}
			env.store.apiTokens[token.ID] = token
		},
		"owner disabled": func(env *saveEnv, now time.Time) {
			user := env.store.users[env.auth.User.ID]
			user.DisabledAt = &now
			env.store.users[user.ID] = user
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			env := newCoverLetterEnv(t, Options{})
			input := coverCreate(`"idempotency_key":"cl-1",`)
			env.mustSaveCoverLetter(input)
			change(env, env.now)
			before := fmt.Sprint(len(env.store.documents), len(env.store.revisions))
			if _, _, err := env.saveCoverLetter(input); !errors.Is(err, domain.ErrForbidden) {
				t.Errorf("save = %v, want ErrForbidden", err)
			}
			if after := fmt.Sprint(len(env.store.documents), len(env.store.revisions)); after != before {
				t.Errorf("a revoked write changed rows: %s -> %s", before, after)
			}
		})
	}
}

func TestSaveCoverLetterRateLimitIsSharedWithWrites(t *testing.T) {
	env := newCoverLetterEnv(t, Options{WriteRate: 2})
	env.mustSave(createInput(""))
	env.mustSaveCoverLetter(coverCreate(`"idempotency_key":"cl-1",`))
	// Replays count, and the refusal comes before the input is read.
	got := env.wantCoverLetterCode(`{"schema_version":2}`, "rate_limited")
	if len(got.Details) != 1 || got.Details[0].RetryAfterS == nil || *got.Details[0].RetryAfterS < 1 {
		t.Errorf("details = %+v", got.Details)
	}
}

func TestSaveCoverLetterTargetErrors(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	created, _ := env.mustSaveCoverLetter(coverCreate(""))
	id := created.Document.ID

	stale := env.wantCoverLetterCode(coverAppend(id, 2, ""), "conflict")
	if len(stale.Details) != 1 || stale.Details[0].Field != "expected_version" ||
		stale.Details[0].Message != "document changed since you loaded it" {
		t.Errorf("conflict = %+v", stale.Details)
	}
	unknown := domain.NewID()
	missing := env.wantCoverLetterCode(coverAppend(unknown, 1, ""), "not_found")
	if len(missing.Details) != 1 || missing.Details[0].Field != "document_id" || missing.Details[0].Message != unknown+" not found" {
		t.Errorf("not found = %+v", missing.Details)
	}
	copyMissing := env.wantCoverLetterCode(`{"schema_version":1,"base_document_id":"`+unknown+`","title":"T","markdown":"Hi."}`, "not_found")
	if len(copyMissing.Details) != 1 || copyMissing.Details[0].Field != "base_document_id" {
		t.Errorf("copy not found = %+v", copyMissing.Details)
	}

	// Another member's cover letter reads as unknown.
	foreign := env.store.documents[id]
	foreign.ID, foreign.UserID = domain.NewID(), domain.NewID()
	env.store.documents[foreign.ID] = foreign
	foreignErr := env.wantCoverLetterCode(coverAppend(foreign.ID, 1, ""), "not_found")
	if foreignErr.Details[0].Field != "document_id" {
		t.Errorf("foreign = %+v", foreignErr.Details)
	}
	foreignCopy := env.wantCoverLetterCode(`{"schema_version":1,"base_document_id":"`+foreign.ID+`","title":"T","markdown":"Hi."}`, "not_found")
	if foreignCopy.Details[0].Field != "base_document_id" {
		t.Errorf("foreign copy = %+v", foreignCopy.Details)
	}

	// A resume ID is refused as the wrong kind for both targets.
	resume, _ := env.mustSave(createInput(""))
	kind := env.wantCoverLetterCode(coverAppend(resume.Document.ID, 1, ""), "invalid_input")
	if len(kind.Details) != 1 || kind.Details[0].Field != "document_id" || kind.Details[0].Message != "is not a cover letter" {
		t.Errorf("kind = %+v", kind.Details)
	}
	copyKind := env.wantCoverLetterCode(`{"schema_version":1,"base_document_id":"`+resume.Document.ID+`","title":"T","markdown":"Hi."}`, "invalid_input")
	if len(copyKind.Details) != 1 || copyKind.Details[0].Field != "base_document_id" || copyKind.Details[0].Message != "is not a cover letter" {
		t.Errorf("copy kind = %+v", copyKind.Details)
	}
}

func TestSaveCoverLetterThemeOverridesWholeObjectAndFonts(t *testing.T) {
	renderer := &fakeRenderer{}
	for _, family := range append(domain.BundledFontFamilies, "Newsreader") {
		renderer.fonts = append(renderer.fonts, domain.FontFamily{Family: family, Source: domain.FontBundled})
	}
	env := newCoverLetterEnv(t, Options{Renderer: renderer})

	check := func(label, id string, version int, wantOverrides string) {
		t.Helper()
		wantSnap, err := domain.MergeThemeWithFonts(themeA, wantOverrides, append(domain.BundledFontFamilies, "Newsreader"), true)
		if err != nil {
			t.Fatalf("%s: merging expected theme: %v", label, err)
		}
		doc := env.store.documents[id]
		rev := env.store.revisions[documentVersionKey{id, version}]
		if doc.ThemeOverridesJSON != wantOverrides || rev.ThemeOverridesJSON != wantOverrides || rev.ThemeSnapshotJSON != wantSnap {
			t.Errorf("%s:\n doc overrides = %s\n rev overrides = %s\n want          = %s\n rev snap      = %s\n want snap     = %s",
				label, doc.ThemeOverridesJSON, rev.ThemeOverridesJSON, wantOverrides, rev.ThemeSnapshotJSON, wantSnap)
		}
	}

	const first = `{"fonts":{"body":"Newsreader"},"colors":{"accent":"#1e3a5f"},"layout":{"company_grouping":true}}`
	created, _ := env.mustSaveCoverLetter(coverCreate(`"theme_overrides":` + first + `,`))
	id := created.Document.ID
	check("create set", id, 1, first)

	env.mustSaveCoverLetter(coverAppend(id, 1, ""))
	check("append omit keeps", id, 2, first)

	copiedKeep, _ := env.mustSaveCoverLetter(`{"schema_version":1,"base_document_id":"` + id + `","title":"Copy Keep","markdown":"Hi."}`)
	check("copy omit copies base", copiedKeep.Document.ID, 1, first)

	const second = `{"colors":{"accent":"#224466"}}`
	env.mustSaveCoverLetter(coverAppend(id, 2, `"theme_overrides":`+second+`,`))
	check("append replace", id, 3, second)

	env.mustSaveCoverLetter(coverAppend(id, 3, `"theme_overrides":{},`))
	check("append clear", id, 4, "{}")

	createdEmpty, _ := env.mustSaveCoverLetter(coverCreate(`"theme_overrides":{},`))
	check("create clear", createdEmpty.Document.ID, 1, "{}")

	// Removing the custom font does not break a replay of the original save.
	replayInput := coverCreate(`"idempotency_key":"font-replay","theme_overrides":{"fonts":{"body":"Newsreader"}},`)
	_, firstRaw := env.mustSaveCoverLetter(replayInput)
	renderer.fonts = renderer.fonts[:len(domain.BundledFontFamilies)]
	if _, replay := env.mustSaveCoverLetter(replayInput); string(replay) != string(firstRaw) {
		t.Errorf("replay after font removal = %s, want %s", replay, firstRaw)
	}

	// Inherited missing font is reported on theme.fonts.body before any write.
	inherited := env.wantCoverLetterCode(coverAppend(copiedKeep.Document.ID, 1, ""), "invalid_input")
	if len(inherited.Details) != 1 || inherited.Details[0].Field != "theme.fonts.body" ||
		!strings.Contains(inherited.Details[0].Message, "Newsreader") {
		t.Errorf("inherited missing font = %+v", inherited.Details)
	}
	// Supplied missing font is reported on theme_overrides.fonts.body.
	supplied := env.wantCoverLetterCode(coverCreate(`"theme_overrides":{"fonts":{"body":"Garamond Custom"}},`), "invalid_input")
	if len(supplied.Details) != 1 || supplied.Details[0].Field != "theme_overrides.fonts.body" ||
		supplied.Details[0].Message != `font family "Garamond Custom" is not available` {
		t.Errorf("supplied missing font = %+v", supplied.Details)
	}
}

func TestSaveCoverLetterFontListFailureWritesNothing(t *testing.T) {
	renderer := &fakeRenderer{}
	for _, family := range domain.BundledFontFamilies {
		renderer.fonts = append(renderer.fonts, domain.FontFamily{Family: family, Source: domain.FontBundled})
	}
	env := newCoverLetterEnv(t, Options{Renderer: renderer})
	renderer.fontsErr = errors.New("typst fonts unavailable")
	if _, _, err := env.saveCoverLetter(coverCreate(`"idempotency_key":"k",`)); err == nil {
		t.Fatal("save succeeded without a font list")
	}
	if len(env.store.documents) != 0 || len(env.store.revisions) != 0 {
		t.Errorf("partial write: %d documents, %d revisions", len(env.store.documents), len(env.store.revisions))
	}
	renderer.fontsErr = nil
	env.mustSaveCoverLetter(coverCreate(`"idempotency_key":"k",`))
}

func TestSaveCoverLetterRejectsMarkdownWithLineNumbers(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	cases := map[string]struct{ markdown, message string }{
		"heading": {"Hello.\n\n# Heading", "line 3: headings are not supported in cover letters"},
		"table":   {"| A | B |\n| - | - |", "line 1: tables are not supported in cover letters"},
		"yaml":    {"---\nsender_name: |\n---\nBody.", "line 2: remove YAML block marker from 'sender_name' (use indented continuation lines for address fields)"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			input := fmt.Sprintf(`{"schema_version":1,"title":"T","markdown":%q}`, tc.markdown)
			got := env.wantCoverLetterCode(input, "invalid_input")
			if len(got.Details) != 1 || got.Details[0].Field != "markdown" || got.Details[0].Message != tc.message {
				t.Errorf("details = %+v, want markdown %q", got.Details, tc.message)
			}
		})
	}

	created, _ := env.mustSaveCoverLetter(coverCreate(""))
	badInput := fmt.Sprintf(`{"schema_version":1,"document_id":%q,"expected_version":1,"markdown":"# Bad"}`, created.Document.ID)
	bad := env.wantCoverLetterCode(badInput, "invalid_input")
	if len(bad.Details) != 1 || bad.Details[0].Field != "markdown" || bad.Details[0].Message != "line 1: headings are not supported in cover letters" {
		t.Errorf("append details = %+v", bad.Details)
	}
	if got := env.store.documents[created.Document.ID]; got.Version != 1 {
		t.Errorf("invalid append changed the head: %+v", got)
	}
}

func TestSaveCoverLetterRollsBackWhenTheLastWriteFails(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	boom := errors.New("disk full")
	env.store.failIdempotencySave = boom
	if _, _, err := env.saveCoverLetter(coverCreate(`"idempotency_key":"k",`)); !errors.Is(err, boom) {
		t.Fatalf("save = %v", err)
	}
	if len(env.store.documents) != 0 || len(env.store.revisions) != 0 {
		t.Errorf("partial write: %d documents, %d revisions", len(env.store.documents), len(env.store.revisions))
	}
}

func TestSaveCoverLetterConcurrentSameKey(t *testing.T) {
	env := newCoverLetterEnv(t, Options{})
	input := coverCreate(`"idempotency_key":"k",`)
	results := make([]string, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			raw, err := env.app.SaveCoverLetter(context.Background(), env.auth, []byte(input))
			if err != nil {
				t.Errorf("save: %v", err)
			}
			results[i] = string(raw)
		})
	}
	wg.Wait()
	for _, r := range results {
		if r != results[0] {
			t.Fatalf("results differ: %s\n%s", r, results[0])
		}
	}
	if len(env.store.documents) != 1 || len(env.store.revisions) != 1 {
		t.Errorf("%d documents, %d revisions, want 1 each", len(env.store.documents), len(env.store.revisions))
	}
}
