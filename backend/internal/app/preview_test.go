package app

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func previewBody(draftID, extra string) string {
	return `{"draft_id":"` + draftID + `","title":"Acme",` + extra + liveContent() + `}`
}

func onDocument(id, extra string) string {
	return `{"draft_id":"d","document_id":"` + id + `","base_version":1,"title":"Acme",` + extra + keptContent() + `}`
}

func (e *browserEnv) preview(ctx context.Context, body string) (PreviewResult, func(), error) {
	return e.app.PreviewResume(ctx, e.auth.User.ID, "req", []byte(body))
}

// previewed runs a preview that must succeed, releases it and returns what Typst was given.
func (e *browserEnv) previewed(body string) (PreviewResult, domain.RenderInput) {
	e.t.Helper()
	result, done, err := e.preview(e.t.Context(), body)
	if err != nil {
		e.t.Fatal(err)
	}
	done()
	return result, e.renderer.svgInputs[len(e.renderer.svgInputs)-1]
}

// exported saves nothing itself; it returns what Typst is given to export a saved revision.
func (e *browserEnv) exported(documentID string, version int) domain.RenderInput {
	e.t.Helper()
	if _, err := e.app.Export(e.t.Context(), ExportRequest{UserID: e.auth.User.ID, DocumentID: documentID, Version: version}); err != nil {
		e.t.Fatal(err)
	}
	return e.renderer.inputs[len(e.renderer.inputs)-1]
}

func sameInputs(t *testing.T, preview, export domain.RenderInput) {
	t.Helper()
	if string(preview.Source) != string(export.Source) || string(preview.Data) != string(export.Data) ||
		string(preview.Theme) != string(export.Theme) {
		t.Errorf("preview inputs differ from export:\n%s %s %s\n%s %s %s",
			preview.Source, preview.Data, preview.Theme, export.Source, export.Data, export.Theme)
	}
}

func TestPreviewResumeMatchesSaveAndExport(t *testing.T) {
	env := newBrowserEnv(t)
	if err := env.app.LoadSigningKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	const overrides = `"theme_overrides":{"page":{"paper":"a4"}},`
	before := env.store.storedState()
	result, input := env.previewed(previewBody("d", overrides))
	if after := env.store.storedState(); !reflect.DeepEqual(before, after) {
		t.Error("preview wrote rows")
	}
	if result.PageCount != 2 || !slices.Equal(result.Pages, []string{"<svg>1</svg>", "<svg>2</svg>"}) ||
		result.Template.Version != 1 || result.Template.BuiltinKey == nil || result.Template.Name != "Classic" ||
		string(result.Theme) != string(input.Theme) || string(result.TemplateDefaultTheme) != themeA ||
		input.RequestID != "req" {
		t.Errorf("result = %+v", result)
	}

	saved := must(t)(env.create(liveBody("k1", overrides)))
	sameInputs(t, input, env.exported(saved.Document.ID, 1))
}

func TestPreviewResumeOfASavedRevision(t *testing.T) {
	for name, tt := range map[string]struct {
		extra   string
		legacy  bool
		version int
		paper   string
	}{
		"unchanged reuses the frozen theme":   {version: 1, paper: "us-letter"},
		"new template version keeps the base": {extra: `"template_version":2,`, version: 2, paper: "a4"},
		"legacy base falls back to the head":  {extra: `"template_version":1,`, legacy: true, version: 1, paper: "a4"},
		"legacy base unchanged":               {legacy: true, version: 1, paper: "us-letter"},
		"empty overrides clear":               {extra: `"theme_overrides":{},`, version: 1, paper: "us-letter"},
		"supplied overrides replace":          {extra: `"theme_overrides":{"page":{"paper":"a4"}},`, version: 1, paper: "a4"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newBrowserEnv(t)
			if err := env.app.LoadSigningKey(t.Context()); err != nil {
				t.Fatal(err)
			}
			id := must(t)(env.create(liveBody("k1", ""))).Document.ID
			// The head has since moved to template version 2 with its own overrides.
			env.restyle(id)
			latest := env.store.templateVersions[templateVersionKey{env.store.documents[id].TemplateID, 2}]
			latest.DefaultThemeJSON = themeB
			env.store.templateVersions[templateVersionKey{env.store.documents[id].TemplateID, 2}] = latest
			if tt.legacy {
				legacy := env.revision(id, 1)
				legacy.ThemeOverridesJSON = ""
				env.store.revisions[documentVersionKey{id, 1}] = legacy
			}
			before := env.store.storedState()

			result, input := env.previewed(onDocument(id, tt.extra))
			if !reflect.DeepEqual(before, env.store.storedState()) {
				t.Error("preview wrote rows")
			}
			wantDefault := themeA
			if tt.version == 2 {
				wantDefault = themeB
			}
			if result.Template.Version != tt.version || !strings.Contains(string(input.Theme), `"paper":"`+tt.paper+`"`) ||
				string(result.TemplateDefaultTheme) != wantDefault {
				t.Errorf("template %d, theme %s, default %s", result.Template.Version, input.Theme, result.TemplateDefaultTheme)
			}

			saved := must(t)(env.copy(id, `{"request_key":"k2","base_version":1,"title":"Acme",`+tt.extra+keptContent()+`}`))
			sameInputs(t, input, env.exported(saved.Document.ID, 1))
		})
	}
}

func TestPreviewResumeRefusals(t *testing.T) {
	missing := domain.NewID()
	for name, tt := range map[string]struct {
		body     func(env *browserEnv, id string) string
		sentinel error
		code     string
		field    string
	}{
		"unknown document": {func(*browserEnv, string) string { return onDocument(missing, "") }, domain.ErrNotFound, "not_found", "document_id"},
		"not a resume": {func(env *browserEnv, id string) string {
			doc := env.store.documents[id]
			doc.Kind = domain.DocumentKind("cover_letter")
			env.store.documents[id] = doc
			return onDocument(id, "")
		}, domain.ErrInvalidInput, "invalid_input", "document_id"},
		"unknown base version": {func(_ *browserEnv, id string) string {
			return strings.Replace(onDocument(id, ""), `"base_version":1`, `"base_version":9`, 1)
		}, domain.ErrNotFound, "not_found", "base_version"},
		"unknown template version": {func(_ *browserEnv, id string) string { return onDocument(id, `"template_version":9,`) },
			domain.ErrNotFound, "not_found", "template_version"},
		"unavailable font": {func(*browserEnv, string) string {
			return previewBody("d", `"theme_overrides":{"fonts":{"body":"Garamond Custom"}},`)
		}, domain.ErrInvalidInput, "invalid_input", "theme_overrides.fonts.body"},
		"inherited font was removed": {func(env *browserEnv, id string) string {
			env.renderer.fonts = []domain.FontFamily{{Family: "Inter"}}
			return onDocument(id, "")
		}, domain.ErrInvalidInput, "invalid_input", "theme.fonts.body"},
		"stale source": {func(env *browserEnv, _ string) string {
			entry := env.store.profileEntries[workEntryID]
			entry.Data = map[string]any{"name": "Changed", "position": "Changed", "startDate": "2022-03"}
			env.store.profileEntries[workEntryID] = entry
			return previewBody("d", "")
		}, domain.ErrConflict, "conflict", "content.sections[0].entries[0]"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newBrowserEnv(t)
			id := must(t)(env.create(liveBody("k1", ""))).Document.ID
			_, done, err := env.preview(t.Context(), tt.body(env, id))
			var de *domain.Error
			if !errors.Is(err, tt.sentinel) || !errors.As(err, &de) || de.Code != tt.code || de.Details[0].Field != tt.field {
				t.Errorf("err = %v %+v, want %s on %s", err, de, tt.code, tt.field)
			}
			if done != nil || len(env.renderer.svgInputs) != 0 {
				t.Error("a refused preview compiled")
			}
		})
	}
}

func TestPreviewResumeReportsFailures(t *testing.T) {
	// Fail each store call of a new and of an existing draft in turn.
	for _, existing := range []bool{false, true} {
		setup := func() (*browserEnv, string) {
			env := newBrowserEnv(t)
			if !existing {
				return env, previewBody("d", "")
			}
			id := must(t)(env.create(liveBody("k1", ""))).Document.ID
			return env, onDocument(id, `"template_version":1,`)
		}
		env, body := setup()
		env.store.faults = &faults{}
		env.previewed(body)
		calls := len(env.store.faults.calls)
		if calls < 4 {
			t.Fatalf("only %d store calls", calls)
		}
		for failAt := 1; failAt <= calls; failAt++ {
			env, body := setup()
			env.store.faults = &faults{failAt: failAt}
			// A missing built-in row is a broken install, so that cause is not wrapped.
			if _, _, err := env.preview(t.Context(), body); err == nil || !strings.Contains(err.Error(), errInjected.Error()) {
				t.Fatalf("call %d: err = %v", failAt, err)
			}
		}
	}

	boom := errors.New("boom")
	env := newBrowserEnv(t)
	env.renderer.fontsErr = boom
	if _, _, err := env.preview(t.Context(), previewBody("d", "")); !errors.Is(err, boom) {
		t.Errorf("fonts: %v", err)
	}
	if _, _, err := env.preview(t.Context(), `{}`); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("parse: %v", err)
	}
}

func TestPreviewResumeHoldsItsSlotUntilDone(t *testing.T) {
	env := newBrowserEnv(t)
	var held []func()
	for _, draft := range []string{"a", "b"} {
		_, done, err := env.preview(t.Context(), previewBody(draft, ""))
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, done)
	}
	var de *domain.Error
	if _, _, err := env.preview(t.Context(), previewBody("c", "")); !errors.As(err, &de) || de.Code != domain.CodeBusy {
		t.Fatalf("third preview: %v", err)
	}
	held[0]()
	_, done, err := env.preview(t.Context(), previewBody("c", ""))
	if err != nil {
		t.Fatal(err)
	}
	done()
	held[1]()
}

func TestPreviewResumeFreesItsSlotWhenTheCompileFails(t *testing.T) {
	env := newBrowserEnv(t)
	env.renderer.svg = func(context.Context, domain.RenderInput) ([]string, error) {
		return nil, domain.RenderFailed(domain.RenderTimeout)
	}
	for i := range maxUserPreviews + 1 {
		var de *domain.Error
		_, done, err := env.preview(t.Context(), previewBody("d", ""))
		if done != nil || !errors.As(err, &de) || de.Code != domain.CodeRenderFailed {
			t.Fatalf("preview %d: %v", i, err)
		}
	}
}

func TestPreviewResumeSupersededByANewerDraft(t *testing.T) {
	env := newBrowserEnv(t)
	started := make(chan struct{})
	first := true
	env.renderer.svg = func(ctx context.Context, _ domain.RenderInput) ([]string, error) {
		if first {
			first = false
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []string{"<svg/>"}, nil
	}
	older := make(chan error, 1)
	go func() {
		_, _, err := env.preview(t.Context(), previewBody("d", ""))
		older <- err
	}()
	<-started
	_, done, err := env.preview(t.Context(), previewBody("d", ""))
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var de *domain.Error
	if err := <-older; !errors.As(err, &de) || de.Code != "conflict" || de.Details[0].Field != "draft_id" {
		t.Errorf("older preview: %v", err)
	}
}

func TestPreviewResumeClassifiesTemplateReadFailures(t *testing.T) {
	// A template row that must exist but does not is an internal error, never a client 404.
	env := newBrowserEnv(t)
	env.store.templateSources = map[string]string{}
	if _, _, err := env.preview(t.Context(), previewBody("d", "")); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing source: err = %v", err)
	}

	env = newBrowserEnv(t)
	env.store.faults = &faults{}
	env.previewed(previewBody("d", ""))
	failAt := slices.Index(env.store.faults.calls, "TemplateSource") + 1
	env = newBrowserEnv(t)
	env.store.faults = &faults{failAt: failAt}
	if _, _, err := env.preview(t.Context(), previewBody("d", "")); !errors.Is(err, errInjected) {
		t.Errorf("failed read: err = %v", err)
	}
}
