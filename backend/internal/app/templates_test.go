package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type templateVersionKey struct {
	templateID string
	version    int
}

func (s *fakeStore) TemplateByBuiltinKey(_ context.Context, key string) (domain.Template, error) {
	if err := s.faults.hit("TemplateByBuiltinKey"); err != nil {
		return *new(domain.Template), err
	}
	for _, t := range s.templates {
		if t.BuiltinKey == key {
			return t, nil
		}
	}
	return domain.Template{}, domain.ErrNotFound
}

func (s *fakeStore) LatestTemplateVersion(_ context.Context, templateID string) (domain.TemplateVersion, error) {
	if err := s.faults.hit("LatestTemplateVersion"); err != nil {
		return *new(domain.TemplateVersion), err
	}
	var latest domain.TemplateVersion
	for key, v := range s.templateVersions {
		if key.templateID == templateID && v.Version > latest.Version {
			latest = v
		}
	}
	if latest.Version == 0 {
		return domain.TemplateVersion{}, domain.ErrNotFound
	}
	return latest, nil
}

func (s *fakeStore) TemplateVersion(_ context.Context, templateID string, version int) (domain.TemplateVersion, error) {
	if err := s.faults.hit("TemplateVersion"); err != nil {
		return *new(domain.TemplateVersion), err
	}
	v, ok := s.templateVersions[templateVersionKey{templateID, version}]
	if !ok {
		return domain.TemplateVersion{}, domain.ErrNotFound
	}
	return v, nil
}

func (s *fakeStore) TemplateSource(_ context.Context, hash string) (string, error) {
	if err := s.faults.hit("TemplateSource"); err != nil {
		return *new(string), err
	}
	source, ok := s.templateSources[hash]
	if !ok {
		return "", domain.ErrNotFound
	}
	return source, nil
}

func (s *fakeStore) TemplateByID(_ context.Context, id string) (domain.Template, error) {
	if err := s.faults.hit("TemplateByID"); err != nil {
		return *new(domain.Template), err
	}
	t, ok := s.templates[id]
	if !ok {
		return domain.Template{}, domain.ErrNotFound
	}
	return t, nil
}

func (s *fakeStore) CreateTemplate(_ context.Context, t domain.Template) error {
	if err := s.faults.hit("CreateTemplate"); err != nil {
		return err
	}
	s.templates[t.ID] = t
	return nil
}

func (s *fakeStore) SaveTemplateSource(_ context.Context, hash, source string) error {
	if err := s.faults.hit("SaveTemplateSource"); err != nil {
		return err
	}
	if _, ok := s.templateSources[hash]; !ok {
		s.templateSources[hash] = source
	}
	return nil
}

func (s *fakeStore) CreateTemplateVersion(_ context.Context, v domain.TemplateVersion) error {
	if err := s.faults.hit("CreateTemplateVersion"); err != nil {
		return err
	}
	key := templateVersionKey{v.TemplateID, v.Version}
	if _, ok := s.templateVersions[key]; ok {
		return domain.ErrConflict
	}
	s.templateVersions[key] = v
	return nil
}

func (s *fakeStore) DeleteUserTemplates(context.Context, string) error {
	return s.faults.hit("DeleteUserTemplates")
}

const themeA = `{"theme_version":1,"page":{"paper":"us-letter","margins_mm":{"top":15,"right":16,"bottom":15,"left":16}},` +
	`"fonts":{"body":"Lato","heading":"Lato","size_pt":10.5},"colors":{"text":"#1a1a1a","accent":"#1f4e79"},"layout":{"company_grouping":false}}`

const themeB = `{"theme_version":1,"page":{"paper":"a4","margins_mm":{"top":15,"right":16,"bottom":15,"left":16}},` +
	`"fonts":{"body":"Lato","heading":"Lato","size_pt":10.5},"colors":{"text":"#1a1a1a","accent":"#1f4e79"},"layout":{"company_grouping":false}}`

func builtin(source, theme string) domain.BuiltinTemplate {
	return domain.BuiltinTemplate{
		Key: "resume-classic", Kind: domain.DocumentResume, Name: "Classic",
		Source: []byte(source), DefaultTheme: []byte(theme),
	}
}

func syncOne(t *testing.T, a *App, b domain.BuiltinTemplate) []InstalledTemplate {
	t.Helper()
	installed, err := a.SyncBuiltinTemplates(t.Context(), []domain.BuiltinTemplate{b})
	if err != nil {
		t.Fatal(err)
	}
	return installed
}

func latestVersion(t *testing.T, store *fakeStore) domain.TemplateVersion {
	t.Helper()
	tmpl, err := store.TemplateByBuiltinKey(t.Context(), "resume-classic")
	if err != nil {
		t.Fatal(err)
	}
	v, err := store.LatestTemplateVersion(t.Context(), tmpl.ID)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSyncBuiltinTemplatesInstallsThenReuses(t *testing.T) {
	store := newFakeStore()
	a := New(store, &fakeHasher{})
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }

	installed := syncOne(t, a, builtin("source A", themeA))
	if len(installed) != 1 || installed[0] != (InstalledTemplate{Key: "resume-classic", Version: 1}) {
		t.Fatalf("first sync installed %+v", installed)
	}
	tmpl, err := store.TemplateByBuiltinKey(t.Context(), "resume-classic")
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Template{ID: tmpl.ID, BuiltinKey: "resume-classic", Kind: domain.DocumentResume, Name: "Classic", Visibility: domain.TemplateShared}
	if tmpl.ID == "" || tmpl != want {
		t.Errorf("template = %+v", tmpl)
	}
	v1 := latestVersion(t, store)
	if v1.Version != 1 || v1.DefaultThemeJSON != themeA || v1.CreatedAt != now || len(v1.SourceHash) != 64 {
		t.Errorf("version 1 = %+v", v1)
	}
	if source, err := store.TemplateSource(t.Context(), v1.SourceHash); err != nil || source != "source A" {
		t.Errorf("stored source = %q, %v", source, err)
	}

	// A restart with the same bundle, even with the theme reformatted, changes nothing.
	for _, theme := range []string{themeA, "{\n  " + themeA[1:]} {
		if installed := syncOne(t, a, builtin("source A", theme)); len(installed) != 0 {
			t.Errorf("restart installed %+v", installed)
		}
	}
	if len(store.templates) != 1 || len(store.templateVersions) != 1 || len(store.templateSources) != 1 {
		t.Errorf("rows after restart: %d templates, %d versions, %d sources", len(store.templates), len(store.templateVersions), len(store.templateSources))
	}
}

func TestSyncBuiltinTemplatesAppendsOnChange(t *testing.T) {
	store := newFakeStore()
	a := New(store, &fakeHasher{})
	syncOne(t, a, builtin("source A", themeA))
	v1 := latestVersion(t, store)

	for i, step := range []struct {
		name, source, theme string
		sources             int
	}{
		{"changed source", "source B", themeA, 2},
		{"changed theme", "source B", themeB, 2},
		// A -> B -> A: the stored bytes of A are reused by a new version.
		{"source back to A", "source A", themeA, 2},
	} {
		installed := syncOne(t, a, builtin(step.source, step.theme))
		want := i + 2
		if len(installed) != 1 || installed[0].Version != want {
			t.Fatalf("%s installed %+v, want version %d", step.name, installed, want)
		}
		latest := latestVersion(t, store)
		if latest.Version != want || latest.DefaultThemeJSON != step.theme {
			t.Errorf("%s: latest = %+v", step.name, latest)
		}
		if source, err := store.TemplateSource(t.Context(), latest.SourceHash); err != nil || source != step.source {
			t.Errorf("%s: source = %q, %v", step.name, source, err)
		}
		if len(store.templateSources) != step.sources {
			t.Errorf("%s: %d sources stored, want %d", step.name, len(store.templateSources), step.sources)
		}
	}
	if latestVersion(t, store).SourceHash != v1.SourceHash {
		t.Error("A -> B -> A does not reference the original source row")
	}
	if got, err := store.TemplateVersion(t.Context(), v1.TemplateID, 1); err != nil || got != v1 {
		t.Errorf("version 1 changed: %+v, %v", got, err)
	}
	if len(store.templates) != 1 {
		t.Errorf("%d templates, want 1", len(store.templates))
	}
}

func TestSyncBuiltinTemplatesRejectsABadBundleWithoutWriting(t *testing.T) {
	good := builtin("source A", themeA)
	other := func(change func(*domain.BuiltinTemplate)) domain.BuiltinTemplate {
		b := builtin("source C", themeA)
		b.Key = "letter-classic"
		change(&b)
		return b
	}
	cases := map[string]domain.BuiltinTemplate{
		"bad theme":    other(func(b *domain.BuiltinTemplate) { b.DefaultTheme = []byte(`{}`) }),
		"empty source": other(func(b *domain.BuiltinTemplate) { b.Source = nil }),
		"empty key":    other(func(b *domain.BuiltinTemplate) { b.Key = "" }),
		"empty name":   other(func(b *domain.BuiltinTemplate) { b.Name = "" }),
		"unknown kind": other(func(b *domain.BuiltinTemplate) { b.Kind = "letter" }),
		"repeated key": good,
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			store := newFakeStore()
			a := New(store, &fakeHasher{})
			_, err := a.SyncBuiltinTemplates(t.Context(), []domain.BuiltinTemplate{good, bad})
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Errorf("err = %v, want ErrInvalidInput", err)
			}
			if len(store.templates)+len(store.templateVersions)+len(store.templateSources) != 0 {
				t.Error("a rejected bundle wrote rows")
			}
		})
	}
}
