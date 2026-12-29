package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestListFontsReturnsTheRenderersFamilies(t *testing.T) {
	env := newExportEnv(t, Options{})
	want := []domain.FontFamily{
		{Family: "Bundled Sans", Source: domain.FontBundled},
		{Family: "Custom Serif", Source: domain.FontCustom},
	}
	env.renderer.fonts = want
	got, err := env.app.ListFonts(t.Context())
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("ListFonts = %+v, %v; want %+v", got, err, want)
	}
	if env.renderer.fontCalls != 1 {
		t.Errorf("renderer called %d times, want 1", env.renderer.fontCalls)
	}
}

func TestListFontsNeedsARenderer(t *testing.T) {
	_, err := New(nil, nil).ListFonts(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no renderer") {
		t.Errorf("ListFonts without a renderer = %v, want a no-renderer error", err)
	}
}

func TestListFontsReturnsRendererFailures(t *testing.T) {
	env := newExportEnv(t, Options{})
	failure := errors.New("font discovery failed")
	env.renderer.fontsErr = failure
	if _, err := env.app.ListFonts(t.Context()); !errors.Is(err, failure) {
		t.Errorf("ListFonts error = %v, want %v", err, failure)
	}
}
