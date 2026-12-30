package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	workSectionID = "01960a3e-8000-7a00-8000-000000000101"
	workEntryID   = "01960a3e-9000-7b00-8000-000000000201"
	highlightOne  = "01960a3e-a000-7c00-8000-000000000301"
	highlightTwo  = "01960a3e-a000-7c00-8000-000000000302"
)

type saveEnv struct {
	t     *testing.T
	app   *App
	store *fakeStore
	auth  AuthToken
	now   time.Time
}

func newSaveEnv(t *testing.T, opts Options) *saveEnv {
	t.Helper()
	store := newFakeStore()
	// Saves check the theme's fonts, so every environment renders with the bundled ones.
	if opts.Renderer == nil {
		renderer := &fakeRenderer{}
		for _, family := range domain.BundledFontFamilies {
			renderer.fonts = append(renderer.fonts, domain.FontFamily{Family: family, Source: domain.FontBundled})
		}
		opts.Renderer = renderer
	}
	env := &saveEnv{t: t, store: store, now: time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)}
	env.app = NewWithOptions(store, &fakeHasher{store: store}, opts)
	env.app.now = func() time.Time { return env.now }

	user := domain.User{ID: domain.NewID(), Username: "demo", Role: domain.RoleUser}
	token := domain.APIToken{
		ID: domain.NewID(), UserID: user.ID, Name: "Workstation", TokenHash: "hash", CreatedAt: env.now,
		Scopes: []domain.TokenScope{domain.ScopeRead, domain.ScopeDocumentsWrite},
	}
	store.users[user.ID] = user
	store.apiTokens[token.ID] = token
	env.auth = AuthToken{Token: token, User: user}

	store.profileBasics[user.ID] = domain.ProfileBasics{UserID: user.ID, Name: "Jordan Example", Title: "Data Engineer", Version: 1}
	store.profileSections[workSectionID] = domain.ProfileSection{ID: workSectionID, UserID: user.ID, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork}
	store.profileEntries[workEntryID] = domain.ProfileEntry{
		ID: workEntryID, UserID: user.ID, SectionID: workSectionID, EntryType: domain.EntryTypeWork,
		DisplayStyle: "full", Version: 3,
		Data: map[string]any{
			"name": "Example Robotics", "position": "Engineer", "startDate": "2022-03",
			"highlights": []any{
				map[string]any{"id": highlightOne, "text": "First."},
				map[string]any{"id": highlightTwo, "text": "Second."},
			},
		},
	}
	store.profileRevisions["rev"] = domain.ProfileRevision{ID: "01960a3e-e000-7000-8000-000000000701", UserID: user.ID, Version: 1}

	if _, err := env.app.SyncBuiltinTemplates(t.Context(), []domain.BuiltinTemplate{
		{Key: "resume-classic", Kind: domain.DocumentResume, Name: "Classic", Source: []byte("v1"), DefaultTheme: []byte(themeA)},
	}); err != nil {
		t.Fatal(err)
	}
	return env
}

func selectWork(highlights string) string {
	return `"content":{"sections":[{"section_id":"` + workSectionID + `","entries":[{"entry_id":"` + workEntryID + `"` + highlights + `}]}]}`
}

func createInput(extra string) string {
	return `{"schema_version":1,"title":"Acme","company":"Acme Corp",` + extra + selectWork("") + `}`
}

func (e *saveEnv) save(input string) (domain.SaveResumeResult, []byte, error) {
	e.t.Helper()
	raw, err := e.app.SaveResume(e.t.Context(), e.auth, []byte(input))
	if err != nil {
		return domain.SaveResumeResult{}, nil, err
	}
	var result domain.SaveResumeResult
	if err := json.Unmarshal(raw, &result); err != nil {
		e.t.Fatalf("result %s: %v", raw, err)
	}
	return result, raw, nil
}

func (e *saveEnv) mustSave(input string) (domain.SaveResumeResult, []byte) {
	e.t.Helper()
	result, raw, err := e.save(input)
	if err != nil {
		e.t.Fatalf("save %s: %v", input, err)
	}
	return result, raw
}

func (e *saveEnv) wantCode(input, code string) *domain.Error {
	e.t.Helper()
	before := fmt.Sprint(len(e.store.documents), len(e.store.revisions), len(e.store.idempotency))
	_, _, err := e.save(input)
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != code {
		e.t.Fatalf("save %s = %v, want %s", input, err, code)
	}
	if after := fmt.Sprint(len(e.store.documents), len(e.store.revisions), len(e.store.idempotency)); after != before {
		e.t.Errorf("a refused save wrote rows: %s -> %s", before, after)
	}
	return de
}

func TestSaveResumeCreateAppendAndCopy(t *testing.T) {
	env := newSaveEnv(t, Options{})
	created, _ := env.mustSave(createInput(`"role":"Engineer","jd_text":"Hiring.",`))
	head, rev := created.Document, created.Revision
	if created.Outcome != domain.OutcomeCreated || head.Version != 1 || head.Title != "Acme" || head.Role != "Engineer" ||
		head.Kind != domain.DocumentResume || head.UpdatedAt != "2026-12-13T15:00:00Z" {
		t.Errorf("head = %+v", head)
	}
	if head.Template.BuiltinKey == nil || *head.Template.BuiltinKey != "resume-classic" || head.Template.Name != "Classic" || head.Template.Version != 1 {
		t.Errorf("template = %+v", head.Template)
	}
	if rev.Version != 1 || rev.CreatedBy != "agent" || rev.ContentSchemaVersion != 1 ||
		rev.APITokenID == nil || *rev.APITokenID != env.auth.Token.ID ||
		rev.APITokenName == nil || *rev.APITokenName != "Workstation" ||
		rev.SourceProfileRevisionID == nil || *rev.SourceProfileRevisionID != "01960a3e-e000-7000-8000-000000000701" {
		t.Errorf("revision = %+v", rev)
	}
	stored := env.store.revisions[documentVersionKey{head.ID, 1}]
	wantTheme, _ := domain.CanonicalTheme([]byte(themeA))
	if stored.ThemeSnapshotJSON != wantTheme || !strings.Contains(stored.ContentJSON, `"text":"Second."`) {
		t.Errorf("stored = %+v", stored)
	}

	// A newer built-in version applies to new documents only.
	env.now = env.now.Add(time.Minute)
	if _, err := env.app.SyncBuiltinTemplates(t.Context(), []domain.BuiltinTemplate{
		{Key: "resume-classic", Kind: domain.DocumentResume, Name: "Classic", Source: []byte("v2"), DefaultTheme: []byte(themeA)},
	}); err != nil {
		t.Fatal(err)
	}
	appended, _ := env.mustSave(`{"schema_version":1,"document_id":"` + strings.ToUpper(head.ID) + `","expected_version":1,"role":"",` + selectWork(`,"highlight_ids":[]`) + `}`)
	if appended.Outcome != domain.OutcomeAppended || appended.Document.ID != head.ID || appended.Document.Version != 2 ||
		appended.Document.Title != "Acme" || appended.Document.Company != "Acme Corp" || appended.Document.Role != "" ||
		appended.Revision.Template.Version != 1 {
		t.Errorf("appended = %+v", appended)
	}
	if got := env.store.documents[head.ID]; got.JDText != "Hiring." || got.Version != 2 {
		t.Errorf("head after append = %+v", got)
	}
	if env.store.revisions[documentVersionKey{head.ID, 1}] != stored {
		t.Error("appending changed the earlier revision")
	}

	copied, _ := env.mustSave(`{"schema_version":1,"base_document_id":"` + head.ID + `","title":"Globex",` + selectWork("") + `}`)
	if copied.Outcome != domain.OutcomeCopied || copied.Document.ID == head.ID || copied.Document.Version != 1 ||
		copied.Document.Company != "" || copied.Document.Template.Version != 1 {
		t.Errorf("copied = %+v", copied)
	}
	if got := env.store.documents[copied.Document.ID]; got.JDText != "" {
		t.Errorf("copy took the base's jd_text: %q", got.JDText)
	}
	if got := env.store.documents[head.ID]; got.Version != 2 {
		t.Errorf("copy changed the base: %+v", got)
	}

	// Equal content still appends.
	again, _ := env.mustSave(`{"schema_version":1,"document_id":"` + copied.Document.ID + `","expected_version":1,` + selectWork("") + `}`)
	if again.Document.Version != 2 {
		t.Errorf("identical content did not append: %+v", again.Document)
	}
}

// The new revision keeps the overrides it was themed with, which a later head change cannot alter.
func TestSaveResumeStoresTheHeadsThemeOverridesOnTheRevision(t *testing.T) {
	env := newSaveEnv(t, Options{})
	created, _ := env.mustSave(createInput(""))
	id := created.Document.ID
	first := env.store.revisions[documentVersionKey{id, 1}]
	if first.ThemeOverridesJSON != "{}" || first.RequestKey != "" || first.RequestHash != "" {
		t.Errorf("new revision = %+v, want empty overrides and no retry key", first)
	}

	head := env.store.documents[id]
	head.ThemeOverridesJSON = `{"colors":{"accent":"#123456"}}`
	env.store.documents[id] = head
	env.mustSave(`{"schema_version":1,"document_id":"` + id + `","expected_version":1,` + selectWork("") + `}`)
	copied, _ := env.mustSave(`{"schema_version":1,"base_document_id":"` + id + `","title":"Globex",` + selectWork("") + `}`)
	for name, key := range map[string]documentVersionKey{"append": {id, 2}, "copy": {copied.Document.ID, 1}} {
		if got := env.store.revisions[key].ThemeOverridesJSON; got != head.ThemeOverridesJSON {
			t.Errorf("%s overrides = %q, want the head's", name, got)
		}
	}
}

func TestSaveResumeAppliesThemeOverridesWholeObject(t *testing.T) {
	renderer := &fakeRenderer{}
	for _, family := range append(domain.BundledFontFamilies, "Newsreader") {
		renderer.fonts = append(renderer.fonts, domain.FontFamily{Family: family, Source: domain.FontBundled})
	}
	env := newSaveEnv(t, Options{Renderer: renderer})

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
	created, _ := env.mustSave(createInput(`"theme_overrides":` + first + `,`))
	id := created.Document.ID
	check("create set", id, 1, first)

	env.mustSave(`{"schema_version":1,"document_id":"` + id + `","expected_version":1,` + selectWork("") + `}`)
	check("append omit keeps", id, 2, first)

	copiedKeep, _ := env.mustSave(`{"schema_version":1,"base_document_id":"` + id + `","title":"Copy Keep",` + selectWork("") + `}`)
	check("copy omit copies base", copiedKeep.Document.ID, 1, first)

	const second = `{"colors":{"accent":"#224466"}}`
	env.mustSave(`{"schema_version":1,"document_id":"` + id + `","expected_version":2,"theme_overrides":` + second + `,` + selectWork("") + `}`)
	check("append replace", id, 3, second)

	env.mustSave(`{"schema_version":1,"document_id":"` + id + `","expected_version":3,"theme_overrides":{},` + selectWork("") + `}`)
	check("append clear", id, 4, "{}")

	copiedReplace, _ := env.mustSave(`{"schema_version":1,"base_document_id":"` + copiedKeep.Document.ID + `","title":"Copy Replace","theme_overrides":` + second + `,` + selectWork("") + `}`)
	check("copy replace", copiedReplace.Document.ID, 1, second)

	copiedClear, _ := env.mustSave(`{"schema_version":1,"base_document_id":"` + copiedKeep.Document.ID + `","title":"Copy Clear","theme_overrides":{},` + selectWork("") + `}`)
	check("copy clear", copiedClear.Document.ID, 1, "{}")

	createdEmpty, _ := env.mustSave(createInput(`"theme_overrides":{},`))
	check("create clear", createdEmpty.Document.ID, 1, "{}")
}

func TestSaveResumeValidatesMergedFontsAfterReplayAndBeforeReferences(t *testing.T) {
	renderer := &fakeRenderer{}
	for _, family := range append(domain.BundledFontFamilies, "Newsreader") {
		renderer.fonts = append(renderer.fonts, domain.FontFamily{Family: family, Source: domain.FontBundled})
	}
	env := newSaveEnv(t, Options{Renderer: renderer, IdempotencyTTL: time.Hour})

	input := createInput(`"idempotency_key":"k-font","theme_overrides":{"fonts":{"body":"Newsreader"}},`)
	created, firstRaw := env.mustSave(input)

	// Remove the custom font after the save.
	renderer.fonts = renderer.fonts[:len(domain.BundledFontFamilies)]

	// Step 6 replays the stored result without failing step 7's font check.
	_, replayed := env.mustSave(input)
	if string(replayed) != string(firstRaw) {
		t.Fatalf("replay = %s, want %s", replayed, firstRaw)
	}

	// Step 7 rejects inherited missing font BEFORE step 8 reference resolution.
	unknownSection := domain.NewID()
	inherited := env.wantCode(`{"schema_version":1,"document_id":"`+created.Document.ID+`","expected_version":1,"content":{"sections":[{"section_id":"`+unknownSection+`","entries":[]}]}}`, "invalid_input")
	if len(inherited.Details) != 1 || inherited.Details[0].Field != "theme.fonts.body" || !strings.Contains(inherited.Details[0].Message, "Newsreader") {
		t.Errorf("inherited missing font = %+v, want theme.fonts.body naming Newsreader", inherited.Details)
	}

	// Step 7 rejects supplied missing font on theme_overrides.fonts.body.
	supplied := env.wantCode(createInput(`"theme_overrides":{"fonts":{"body":"Garamond Custom"}},`), "invalid_input")
	if len(supplied.Details) != 1 || supplied.Details[0].Field != "theme_overrides.fonts.body" || supplied.Details[0].Message != `font family "Garamond Custom" is not available` {
		t.Errorf("supplied missing font = %+v", supplied.Details)
	}
}

func TestSaveResumeTargetErrors(t *testing.T) {
	env := newSaveEnv(t, Options{})
	created, _ := env.mustSave(createInput(""))
	appendTo := func(id string, version int) string {
		return fmt.Sprintf(`{"schema_version":1,"document_id":%q,"expected_version":%d,%s}`, id, version, selectWork(""))
	}

	stale := env.wantCode(appendTo(created.Document.ID, 2), "conflict")
	if len(stale.Details) != 1 || stale.Details[0].Field != "expected_version" || stale.Details[0].Message != "document changed since you loaded it" {
		t.Errorf("conflict = %+v", stale.Details)
	}
	unknown := domain.NewID()
	missing := env.wantCode(appendTo(unknown, 1), "not_found")
	if missing.Details[0].Field != "document_id" || missing.Details[0].Message != unknown+" not found" {
		t.Errorf("not found = %+v", missing.Details)
	}

	foreign := env.store.documents[created.Document.ID]
	foreign.ID, foreign.UserID = domain.NewID(), domain.NewID()
	env.store.documents[foreign.ID] = foreign
	got := env.wantCode(`{"schema_version":1,"title":"T","base_document_id":"`+foreign.ID+`","content":{"sections":[{"section_id":"`+unknown+`","entries":[]}]}}`, "not_found")
	if len(got.Details) != 1 || got.Details[0].Field != "base_document_id" {
		t.Errorf("target is reported before references: %+v", got.Details)
	}

	letter := env.store.documents[created.Document.ID]
	letter.ID, letter.Kind = domain.NewID(), domain.DocumentCoverLetter
	env.store.documents[letter.ID] = letter
	kind := env.wantCode(appendTo(letter.ID, 1), "invalid_input")
	if kind.Details[0].Message != "is not a resume" {
		t.Errorf("kind = %+v", kind.Details)
	}
}

func TestSaveResumeIdempotency(t *testing.T) {
	env := newSaveEnv(t, Options{IdempotencyTTL: time.Hour})
	input := createInput(`"idempotency_key":"k1",`)
	first, firstRaw := env.mustSave(input)

	env.now = env.now.Add(59 * time.Minute)
	env.mustSave(`{"schema_version":1,"document_id":"` + first.Document.ID + `","expected_version":1,` + selectWork("") + `}`)
	_, replay := env.mustSave(input)
	reordered := `{` + selectWork("") + `,"company":"Acme Corp","title":"Acme","idempotency_key":"k1","schema_version":1}`
	_, replayReordered := env.mustSave(reordered)
	if string(replay) != string(firstRaw) || string(replayReordered) != string(firstRaw) {
		t.Errorf("replay = %s\n%s\nwant %s", replay, replayReordered, firstRaw)
	}
	if len(env.store.documents) != 1 || len(env.store.revisions) != 2 {
		t.Errorf("replays wrote: %d documents, %d revisions", len(env.store.documents), len(env.store.revisions))
	}
	env.wantCode(strings.Replace(input, `"Acme"`, `"Acme "`, 1), "idempotency_key_reused")

	// The key is checked before expected_version: a retried append replays instead of conflicting.
	appendInput := `{"schema_version":1,"idempotency_key":"k2","document_id":"` + first.Document.ID + `","expected_version":2,` + selectWork("") + `}`
	_, appended := env.mustSave(appendInput)
	_, retried := env.mustSave(appendInput)
	if string(appended) != string(retried) {
		t.Errorf("retried append = %s", retried)
	}

	// Another token has its own keys.
	other := env.auth
	other.Token.ID, other.Token.TokenHash = domain.NewID(), "other"
	env.store.apiTokens[other.Token.ID] = other.Token
	mine := env.auth
	env.auth = other
	if got, _ := env.mustSave(input); got.Document.ID == first.Document.ID {
		t.Error("another token replayed this token's key")
	}
	env.auth = mine

	// A record of exactly the TTL counts as absent and is replaced.
	env.now = recordedAt(env, "k1").Add(time.Hour)
	expired, expiredRaw := env.mustSave(input)
	if expired.Document.ID == first.Document.ID {
		t.Error("an expired key replayed")
	}
	_, after := env.mustSave(input)
	if string(after) != string(expiredRaw) {
		t.Errorf("the replacing record did not replay: %s", after)
	}

	// A failed call stores nothing, so the same key runs again.
	bad := `{"schema_version":1,"idempotency_key":"k3","document_id":"` + first.Document.ID + `","expected_version":99,` + selectWork("") + `}`
	env.wantCode(bad, "conflict")
	env.mustSave(strings.Replace(bad, `"expected_version":99`, `"expected_version":3`, 1))
}

func recordedAt(env *saveEnv, key string) time.Time {
	return env.store.idempotency[idempotencyKey{env.auth.Token.ID, key}].CreatedAt
}

func TestSaveResumeConcurrentSameKey(t *testing.T) {
	env := newSaveEnv(t, Options{})
	input := createInput(`"idempotency_key":"k",`)
	results := make([]string, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			raw, err := env.app.SaveResume(context.Background(), env.auth, []byte(input))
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

func TestSaveResumeRollsBackWhenTheLastWriteFails(t *testing.T) {
	env := newSaveEnv(t, Options{})
	boom := errors.New("disk full")
	env.store.failIdempotencySave = boom
	if _, _, err := env.save(createInput(`"idempotency_key":"k",`)); !errors.Is(err, boom) {
		t.Fatalf("save = %v", err)
	}
	if len(env.store.documents) != 0 || len(env.store.revisions) != 0 {
		t.Errorf("partial write: %d documents, %d revisions", len(env.store.documents), len(env.store.revisions))
	}
}

func TestSaveResumeRateLimit(t *testing.T) {
	env := newSaveEnv(t, Options{WriteRate: 2})
	env.mustSave(createInput(`"idempotency_key":"k",`))
	env.mustSave(createInput(`"idempotency_key":"k",`))
	// Replays count, and the refusal comes before the input is read.
	got := env.wantCode(`{"schema_version":2}`, "rate_limited")
	if len(got.Details) != 1 || got.Details[0].RetryAfterS == nil || *got.Details[0].RetryAfterS < 1 {
		t.Errorf("details = %+v", got.Details)
	}
}

func TestSaveResumeRechecksTheToken(t *testing.T) {
	for name, change := range map[string]func(env *saveEnv){
		"revoked": func(env *saveEnv) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.RevokedAt = &env.now
			env.store.apiTokens[token.ID] = token
		},
		"scope missing": func(env *saveEnv) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.Scopes = []domain.TokenScope{domain.ScopeRead}
			env.store.apiTokens[token.ID] = token
		},
		"owner disabled": func(env *saveEnv) {
			user := env.store.users[env.auth.User.ID]
			user.DisabledAt = &env.now
			env.store.users[user.ID] = user
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newSaveEnv(t, Options{})
			change(env)
			if _, _, err := env.save(createInput("")); !errors.Is(err, domain.ErrForbidden) {
				t.Errorf("save = %v, want ErrForbidden", err)
			}
			if len(env.store.documents) != 0 {
				t.Error("a refused token wrote a document")
			}
		})
	}
}

func TestCleanupExpiredIdempotencyKeys(t *testing.T) {
	env := newSaveEnv(t, Options{IdempotencyTTL: time.Hour})
	for i := range 1201 {
		key := fmt.Sprint(i)
		env.store.idempotency[idempotencyKey{"t", key}] = domain.IdempotencyRecord{APITokenID: "t", Key: key, CreatedAt: env.now.Add(-time.Hour)}
	}
	env.store.idempotency[idempotencyKey{"t", "fresh"}] = domain.IdempotencyRecord{APITokenID: "t", Key: "fresh", CreatedAt: env.now}

	n, err := env.app.CleanupExpiredIdempotencyKeys(t.Context())
	if err != nil || n != 1201 {
		t.Fatalf("cleaned %d, %v", n, err)
	}
	if fmt.Sprint(env.store.pruneBatches) != "[500 500 201]" || len(env.store.idempotency) != 1 {
		t.Errorf("batches = %v, left %d", env.store.pruneBatches, len(env.store.idempotency))
	}
}

// Storage keeps timestamps in milliseconds, so a record can look up to 1 ms older than it is.
func TestIdempotencyKeyLivesForItsWholeTTL(t *testing.T) {
	env := newSaveEnv(t, Options{IdempotencyTTL: time.Hour})
	env.now = env.now.Add(900 * time.Microsecond)
	input := createInput(`"idempotency_key":"k1",`)
	_, first := env.mustSave(input)

	env.now = env.now.Add(time.Hour - 500*time.Microsecond)
	if n, err := env.app.CleanupExpiredIdempotencyKeys(t.Context()); err != nil || n != 0 {
		t.Errorf("cleanup removed %d, %v", n, err)
	}
	if _, replay := env.mustSave(input); string(replay) != string(first) {
		t.Errorf("replay = %s\nwant %s", replay, first)
	}

	// Saved on a millisecond boundary, the key is gone just after its TTL.
	env.now = env.now.Truncate(time.Second)
	aligned := createInput(`"idempotency_key":"k2",`)
	_, original := env.mustSave(aligned)
	env.now = env.now.Add(time.Hour + 500*time.Microsecond)
	if _, again := env.mustSave(aligned); string(again) == string(original) {
		t.Error("the key replayed after its TTL")
	}
}

// The versions come from the rows loadProfile read, and the overrides reach the stored revision.
func TestSaveResumeFreezesOverridesWithTheirSource(t *testing.T) {
	env := newSaveEnv(t, Options{})
	section := env.store.profileSections[workSectionID]
	section.Version = 4
	env.store.profileSections[workSectionID] = section

	input := `{"schema_version":1,"title":"Acme","content":{"headline_override":"Lead","sections":[{"section_id":"` + workSectionID +
		`","title_override":"Experience","entries":[{"entry_id":"` + workEntryID + `","display_style":"compact",` +
		`"field_overrides":{"position":"Principal"},"highlight_overrides":[{"id":"` + highlightTwo + `","text":"Rewritten."}]}]}]}}`
	created, _ := env.mustSave(input)
	stored := env.store.revisions[documentVersionKey{created.Document.ID, 1}].ContentJSON
	for _, want := range []string{
		`"basics_version":1`, `"section_version":4`,
		`"overrides":{"headline":"Lead"}`, `"source":{"headline":"Data Engineer"}`,
		`"overrides":{"title":"Experience"}`, `"source":{"title":"Work"}`,
		`"source":{"display_style":"full","fields":{"position":"Engineer"},"highlights":[{"id":"` + highlightTwo + `","text":"Second."}]}`,
	} {
		if !strings.Contains(stored, want) {
			t.Errorf("content is missing %s: %s", want, stored)
		}
	}
	if got := env.store.profileEntries[workEntryID].Data["position"]; got != "Engineer" {
		t.Errorf("the save changed the profile: %v", got)
	}

	env.wantCode(`{"schema_version":1,"title":"T",`+selectWork(`,"is_featured":true`)+`}`, "invalid_input")
}
