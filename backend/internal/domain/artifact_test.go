package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestFontFamilyJSONAndSources(t *testing.T) {
	for source, want := range map[domain.FontSource]string{
		domain.FontBundled: `{"family":"Fictional Sans","source":"bundled"}`,
		domain.FontCustom:  `{"family":"Fictional Serif","source":"custom"}`,
	} {
		family := "Fictional Sans"
		if source == domain.FontCustom {
			family = "Fictional Serif"
		}
		got, err := json.Marshal(domain.FontFamily{Family: family, Source: source})
		if err != nil || string(got) != want {
			t.Errorf("FontFamily %q = %s, %v; want %s", source, got, err, want)
		}
	}
}

func TestNewArtifactRecordsTheDigestSizeAndToolchain(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	got := domain.NewArtifact("rev-1", []byte("abc"), domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"}, at)
	// SHA-256 of "abc" from FIPS 180-2, appendix B.1.
	const digest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got.SHA256 != digest || got.Size != 3 || got.Format != domain.FormatPDF || string(got.Bytes) != "abc" ||
		got.RevisionID != "rev-1" || got.TypstVersion != "0.15.1" || got.FontFingerprint != "fp" || !got.CreatedAt.Equal(at) {
		t.Errorf("artifact = %+v", got)
	}
}

func TestRenderFailedCarriesOnlyTheCategory(t *testing.T) {
	got := domain.RenderFailed(domain.RenderTimeout)
	if got.Code != domain.CodeRenderFailed || len(got.Details) != 1 || got.Details[0].Category != "timeout" ||
		got.Details[0].Field != "" || got.Details[0].Message != "" {
		t.Errorf("error = %+v", got)
	}
}

func TestRenderFailedMissingFontNamesTheFamily(t *testing.T) {
	got := domain.RenderFailedMissingFont("Garamond Custom")
	if got.Code != domain.CodeRenderFailed || got.Message != "The document could not be rendered" || len(got.Details) != 1 {
		t.Fatalf("error = %+v", got)
	}
	detail := got.Details[0]
	if detail.Category != "missing_font" || detail.Message != `font family "Garamond Custom" is not available` ||
		detail.Field != "" || detail.Index != nil || detail.RetryAfterS != nil {
		t.Errorf("detail = %+v", detail)
	}
}

func TestRenderFailedMissingFontSerializesTheContractDetail(t *testing.T) {
	got := domain.RenderFailedMissingFont("Garamond Custom")
	raw, err := json.Marshal(got.Details[0])
	want := `{"category":"missing_font","message":"font family \"Garamond Custom\" is not available"}`
	if err != nil || string(raw) != want {
		t.Errorf("detail JSON = %s, %v; want %s", raw, err, want)
	}
}

func TestDownloadBusyAsksForARetryOfAtLeastASecond(t *testing.T) {
	got := domain.DownloadBusy(0)
	if got.Code != domain.CodeBusy || got.Message != "Too many downloads in progress. Try again shortly" ||
		got.Details[0].RetryAfterS == nil || *got.Details[0].RetryAfterS != 1 {
		t.Errorf("error = %+v", got)
	}
}
