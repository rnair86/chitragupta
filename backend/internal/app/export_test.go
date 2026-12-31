package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type fakeRenderer struct {
	mu     sync.Mutex
	calls  int
	inputs []domain.RenderInput
	// render runs for every compile; the default returns a PDF numbered by call.
	render       func(call int, in domain.RenderInput) ([]byte, error)
	toolchainErr error
	fonts        []domain.FontFamily
	fontsErr     error
	fontCalls    int
	// svg answers RenderSVG; the default returns two pages.
	svg       func(ctx context.Context, in domain.RenderInput) ([]string, error)
	svgInputs []domain.RenderInput
}

func (r *fakeRenderer) RenderPDF(_ context.Context, in domain.RenderInput) ([]byte, error) {
	r.mu.Lock()
	r.calls++
	call := r.calls
	r.inputs = append(r.inputs, in)
	render := r.render
	r.mu.Unlock()
	if render != nil {
		return render(call, in)
	}
	return []byte(fmt.Sprintf("%%PDF-call-%d", call)), nil
}

func (r *fakeRenderer) RenderSVG(ctx context.Context, in domain.RenderInput) ([]string, error) {
	r.mu.Lock()
	r.svgInputs = append(r.svgInputs, in)
	svg := r.svg
	r.mu.Unlock()
	if svg != nil {
		return svg(ctx, in)
	}
	return []string{"<svg>1</svg>", "<svg>2</svg>"}, nil
}

func (r *fakeRenderer) Toolchain(context.Context) (domain.Toolchain, error) {
	if r.toolchainErr != nil {
		return domain.Toolchain{}, r.toolchainErr
	}
	return domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"}, nil
}

func (r *fakeRenderer) Fonts(context.Context) ([]domain.FontFamily, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fontCalls++
	if r.fontsErr != nil {
		return nil, r.fontsErr
	}
	return r.fonts, nil
}

func (r *fakeRenderer) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

type exportEnv struct {
	*saveEnv
	renderer *fakeRenderer
}

func newExportEnv(t *testing.T, opts Options) *exportEnv {
	t.Helper()
	renderer := &fakeRenderer{fonts: []domain.FontFamily{{Family: "Lato", Source: domain.FontBundled}}}
	opts.Renderer = renderer
	opts.BaseURL = "http://chitragupta.test:8090"
	env := &exportEnv{saveEnv: newSaveEnv(t, opts), renderer: renderer}
	if err := env.app.LoadSigningKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *exportEnv) export(documentID string, version int) (ExportResult, error) {
	return e.app.Export(e.t.Context(), ExportRequest{UserID: e.auth.User.ID, DocumentID: documentID, Version: version})
}

func (e *exportEnv) newDocument(title string) string {
	e.t.Helper()
	result, _ := e.mustSave(fmt.Sprintf(`{"schema_version":1,"title":%q,%s}`, title, selectWork("")))
	// The save read the fonts too; callers count what export reads.
	e.renderer.mu.Lock()
	e.renderer.fontCalls = 0
	e.renderer.mu.Unlock()
	return result.Document.ID
}

func tokenOf(t *testing.T, url string) string {
	t.Helper()
	_, token, ok := strings.Cut(url, "/dl/")
	if !ok {
		t.Fatalf("download_url %q has no /dl/", url)
	}
	return token
}

func wantErrorCode(t *testing.T, err error, code string) *domain.Error {
	t.Helper()
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return de
}

func TestExportStoresTheFirstRenderAndReusesIt(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme Corp - Senior Data Engineer")

	first, err := env.export(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := env.export(id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if env.renderer.callCount() != 1 {
		t.Errorf("compiled %d times, want 1", env.renderer.callCount())
	}
	if first.SHA256 != second.SHA256 || first.SizeBytes != second.SizeBytes || first.Version != 1 || first.Format != "pdf" {
		t.Errorf("first %+v, second %+v", first, second)
	}
	if first.Filename != "Acme-Corp-Senior-Data-Engineer.pdf" {
		t.Errorf("filename = %q", first.Filename)
	}
	if !strings.HasPrefix(first.DownloadURL, "http://chitragupta.test:8090/dl/") {
		t.Errorf("download_url = %q", first.DownloadURL)
	}
	if want := env.now.Add(DefaultLinkTTL); !first.ExpiresAt.Equal(want) {
		t.Errorf("expires_at = %v, want %v", first.ExpiresAt, want)
	}
	if first.PDF != nil {
		t.Error("the PDF came back without include_file")
	}

	a, err := env.app.Download(t.Context(), tokenOf(t, first.DownloadURL))
	if err != nil {
		t.Fatal(err)
	}
	b, err := env.app.Download(t.Context(), tokenOf(t, second.DownloadURL))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.PDF, b.PDF) || string(a.PDF) != "%PDF-call-1" || a.Filename != first.Filename {
		t.Errorf("downloads = %q / %q, name %q", a.PDF, b.PDF, a.Filename)
	}
}

func TestExportRefusesUnavailableFrozenFontsBeforeRendering(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		heading string
		want    string
	}{
		{"body missing", "Garamond Custom", "Lato", "Garamond Custom"},
		{"heading missing", "Lato", "Garamond Custom", "Garamond Custom"},
		{"body checked before heading", "Missing Body", "Missing Heading", "Missing Body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newExportEnv(t, Options{})
			id := env.newDocument("Acme")
			revision := env.store.revisions[documentVersionKey{id, 1}]
			revision.ThemeSnapshotJSON = strings.NewReplacer(
				`"body":"Lato"`, `"body":"`+tc.body+`"`,
				`"heading":"Lato"`, `"heading":"`+tc.heading+`"`,
			).Replace(themeA)
			env.store.revisions[documentVersionKey{id, 1}] = revision

			got, err := env.export(id, 0)
			de := wantErrorCode(t, err, domain.CodeRenderFailed)
			if got.DownloadURL != "" || len(de.Details) != 1 ||
				de.Details[0].Category != string(domain.RenderMissingFont) ||
				de.Details[0].Message != fmt.Sprintf("font family %q is not available", tc.want) {
				t.Errorf("Export = %+v, error %+v", got, de)
			}
			if env.renderer.callCount() != 0 || len(env.store.artifacts) != 0 {
				t.Errorf("missing font reached RenderPDF %d times or stored artifacts: %d", env.renderer.callCount(), len(env.store.artifacts))
			}
			if env.renderer.fontCalls != 1 {
				t.Errorf("renderer Fonts called %d times, want 1", env.renderer.fontCalls)
			}
			if workersInUseCount(env.app.admission) != 0 {
				t.Errorf("a missing-font refusal held %d render workers", workersInUseCount(env.app.admission))
			}
		})
	}
}

func TestExportRefusesAnUncachedMissingFontBeforeTheFullQueue(t *testing.T) {
	env := newExportEnv(t, Options{RenderWorkers: 1, RenderQueue: 1})
	id := env.newDocument("Acme")
	revision := env.store.revisions[documentVersionKey{id, 1}]
	revision.ThemeSnapshotJSON = strings.Replace(themeA, `"body":"Lato"`, `"body":"Garamond Custom"`, 1)
	env.store.revisions[documentVersionKey{id, 1}] = revision

	held := acquirePreviewOK(t, env.app.admission, env.auth.User.ID, "hold-worker")
	queuedCtx, cancel := context.WithCancel(t.Context())
	queued := startExport(queuedCtx, env.app.admission)
	defer func() {
		cancel()
		if res := waitExport(t, queued); res.err == nil {
			t.Error("queued export was admitted instead of cancelled")
		} else if res.release != nil {
			res.release()
		}
		held.ReleaseWorker()
		held.Done()
	}()
	waitForAdmission(t, "an export waiting in the full export queue", func() bool {
		return env.app.admission.waiting() == 1
	})

	_, err := env.export(id, 0)
	de := wantErrorCode(t, err, domain.CodeRenderFailed)
	if len(de.Details) != 1 || de.Details[0].Category != string(domain.RenderMissingFont) ||
		de.Details[0].Message != `font family "Garamond Custom" is not available` {
		t.Errorf("full-queue missing-font details = %+v", de.Details)
	}
	if env.renderer.callCount() != 0 || len(env.store.artifacts) != 0 {
		t.Errorf("compiled %d times with %d stored artifacts", env.renderer.callCount(), len(env.store.artifacts))
	}
	if env.renderer.fontCalls != 1 {
		t.Errorf("renderer Fonts called %d times, want 1", env.renderer.fontCalls)
	}
}

func TestExportStoredArtifactBypassesTheFrozenFontCheck(t *testing.T) {
	env := newExportEnv(t, Options{})
	env.renderer.fonts = []domain.FontFamily{{Family: "Custom Serif", Source: domain.FontCustom}, {Family: "Lato", Source: domain.FontBundled}}
	id := env.newDocument("Acme")
	revision := env.store.revisions[documentVersionKey{id, 1}]
	revision.ThemeSnapshotJSON = strings.NewReplacer(
		`"body":"Lato"`, `"body":"Custom Serif"`,
		`"heading":"Lato"`, `"heading":"Custom Serif"`,
	).Replace(themeA)
	env.store.revisions[documentVersionKey{id, 1}] = revision

	first, err := env.export(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	env.renderer.fonts = []domain.FontFamily{{Family: "Lato", Source: domain.FontBundled}}
	second, err := env.export(id, 0)
	if err != nil {
		t.Fatalf("stored artifact with removed custom font: %v", err)
	}
	if first.SHA256 != second.SHA256 || env.renderer.callCount() != 1 || env.renderer.fontCalls != 1 {
		t.Errorf("first %+v second %+v, compiles %d, font checks %d", first, second, env.renderer.callCount(), env.renderer.fontCalls)
	}
	if len(env.store.artifacts) != 1 {
		t.Errorf("stored artifacts = %d, want 1", len(env.store.artifacts))
	}
}

func TestExportPropagatesFontDiscoveryFailuresAndBadFrozenThemes(t *testing.T) {
	t.Run("font discovery error", func(t *testing.T) {
		env := newExportEnv(t, Options{})
		id := env.newDocument("Acme")
		env.renderer.fontsErr = errInjected
		_, err := env.export(id, 0)
		if !errors.Is(err, errInjected) || env.renderer.callCount() != 0 || len(env.store.artifacts) != 0 {
			t.Errorf("error = %v, compiles %d, artifacts %d", err, env.renderer.callCount(), len(env.store.artifacts))
		}
	})
	for name, theme := range map[string]string{
		"malformed frozen theme":     `{`,
		"frozen theme without fonts": `{"theme_version":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			env := newExportEnv(t, Options{})
			id := env.newDocument("Acme")
			revision := env.store.revisions[documentVersionKey{id, 1}]
			revision.ThemeSnapshotJSON = theme
			env.store.revisions[documentVersionKey{id, 1}] = revision
			_, err := env.export(id, 0)
			if err == nil || errors.Is(err, domain.ErrInvalidInput) ||
				env.renderer.callCount() != 0 || len(env.store.artifacts) != 0 {
				t.Errorf("error = %v, compiles %d, artifacts %d", err, env.renderer.callCount(), len(env.store.artifacts))
			}
		})
	}
}

func TestExportFeedsTheRendererTheRevisionAndItsTime(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	if _, err := env.export(id, 0); err != nil {
		t.Fatal(err)
	}
	in := env.renderer.inputs[0]
	if string(in.Source) != "v1" || string(in.Theme) != themeA || !in.CreatedAt.Equal(env.now) {
		t.Errorf("input source %q theme %q at %v", in.Source, in.Theme, in.CreatedAt)
	}
	if !strings.Contains(string(in.Data), `"template_data_version":1`) || !strings.Contains(string(in.Data), `"title":"Acme"`) {
		t.Errorf("data = %s", in.Data)
	}
}

func TestExportReturnsThePDFOnlyWhenAsked(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	got, err := env.app.Export(t.Context(), ExportRequest{UserID: env.auth.User.ID, DocumentID: id, IncludeFile: true})
	if err != nil || string(got.PDF) != "%PDF-call-1" {
		t.Fatalf("Export = %q, %v", got.PDF, err)
	}
}

func TestConcurrentColdExportsAgreeOnTheFirstStoredBytes(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	var arrived sync.WaitGroup
	arrived.Add(2)
	env.renderer.render = func(call int, _ domain.RenderInput) ([]byte, error) {
		arrived.Done()
		arrived.Wait() // both compile before either stores
		return []byte(fmt.Sprintf("%%PDF-call-%d", call)), nil
	}
	results := make([]ExportResult, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			var err error
			if results[i], err = env.app.Export(t.Context(), ExportRequest{UserID: env.auth.User.ID, DocumentID: id, IncludeFile: true}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if env.renderer.callCount() != 2 {
		t.Fatalf("compiled %d times, want 2", env.renderer.callCount())
	}
	if !bytes.Equal(results[0].PDF, results[1].PDF) || results[0].SHA256 != results[1].SHA256 {
		t.Errorf("bytes differ: %q vs %q", results[0].PDF, results[1].PDF)
	}
}

func TestExportRateLimitCountsEveryCallAndGivesTheDelay(t *testing.T) {
	env := newExportEnv(t, Options{RenderRate: 2})
	id := env.newDocument("Acme")
	for range 2 {
		if _, err := env.export(id, 0); err != nil { // the second is a stored hit, and still counts
			t.Fatal(err)
		}
	}
	_, err := env.export(id, 0)
	de := wantErrorCode(t, err, "rate_limited")
	if len(de.Details) != 1 || de.Details[0].RetryAfterS == nil || *de.Details[0].RetryAfterS < 1 {
		t.Errorf("details = %+v", de.Details)
	}
}

func TestExportOnlyReachesTheOwnersSavedRevisions(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	if _, err := env.app.Export(t.Context(), ExportRequest{UserID: domain.NewID(), DocumentID: id}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("foreign document = %v, want not_found", err)
	}
	_, err := env.export(id, 9)
	if de := wantErrorCode(t, err, "not_found"); de.Details[0].Field != "version" {
		t.Errorf("details = %+v", de.Details)
	}
	_, err = env.export(domain.NewID(), 0)
	if de := wantErrorCode(t, err, "not_found"); de.Details[0].Field != "document_id" {
		t.Errorf("details = %+v", de.Details)
	}
	if env.renderer.callCount() != 0 {
		t.Error("a refused export compiled")
	}
}

func TestFailedRenderStoresNothingAndFreesItsSlot(t *testing.T) {
	env := newExportEnv(t, Options{RenderWorkers: 1, RenderQueue: 1})
	id := env.newDocument("Acme")
	env.renderer.render = func(int, domain.RenderInput) ([]byte, error) {
		return nil, domain.RenderFailed(domain.RenderTimeout)
	}
	for range 3 { // a leaked slot would turn the third into busy
		_, err := env.export(id, 0)
		if de := wantErrorCode(t, err, "render_failed"); de.Details[0].Category != "timeout" {
			t.Errorf("details = %+v", de.Details)
		}
	}
	env.renderer.render = nil
	if _, err := env.export(id, 0); err != nil {
		t.Fatalf("after failures: %v", err)
	}
}

func TestFullQueueRefusesMissesButNotStoredHits(t *testing.T) {
	env := newExportEnv(t, Options{RenderWorkers: 1, RenderQueue: 1})
	stored, one, two, three := env.newDocument("A"), env.newDocument("B"), env.newDocument("C"), env.newDocument("D")
	if _, err := env.export(stored, 0); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}, 4), make(chan struct{})
	env.renderer.render = func(call int, _ domain.RenderInput) ([]byte, error) {
		started <- struct{}{}
		<-release
		return []byte(fmt.Sprintf("%%PDF-call-%d", call)), nil
	}
	var wg sync.WaitGroup
	for _, id := range []string{one, two} {
		wg.Go(func() {
			if _, err := env.export(id, 0); err != nil {
				t.Error(err)
			}
		})
		if id == one {
			<-started // one is running; two will wait
		} else {
			for env.app.admission.waiting() != 1 {
				time.Sleep(time.Millisecond)
			}
		}
	}

	_, err := env.export(three, 0)
	de := wantErrorCode(t, err, "busy")
	if de.Details[0].RetryAfterS == nil {
		t.Errorf("details = %+v", de.Details)
	}
	if _, err := env.export(stored, 0); err != nil {
		t.Errorf("a stored hit while the queue is full: %v", err)
	}
	close(release)
	wg.Wait()
}

func TestCancelledWaitFreesTheQueue(t *testing.T) {
	env := newExportEnv(t, Options{RenderWorkers: 1, RenderQueue: 1})
	one, two := env.newDocument("A"), env.newDocument("B")
	started, release := make(chan struct{}, 2), make(chan struct{})
	env.renderer.render = func(call int, _ domain.RenderInput) ([]byte, error) {
		started <- struct{}{}
		<-release
		return []byte("%PDF"), nil
	}
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = env.export(one, 0) })
	<-started
	ctx, cancel := context.WithCancel(t.Context())
	var waited atomic.Bool
	wg.Go(func() {
		_, err := env.app.Export(ctx, ExportRequest{UserID: env.auth.User.ID, DocumentID: two})
		waited.Store(errors.Is(err, context.Canceled))
	})
	for env.app.admission.waiting() != 1 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	for env.app.admission.waiting() != 0 {
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	if !waited.Load() {
		t.Error("the cancelled export did not return context.Canceled")
	}
}

func TestDownloadRejectsEveryBadLinkTheSameWay(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	good, err := env.export(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, good.DownloadURL)
	payload, signature, _ := strings.Cut(token, ".")

	flip := func(s string) string {
		if s[0] == 'A' {
			return "B" + s[1:]
		}
		return "A" + s[1:]
	}
	cases := map[string]string{
		"tampered signature": payload + "." + flip(signature),
		"tampered payload":   flip(payload) + "." + signature,
		"no dot":             payload,
		"empty signature":    payload + ".",
		"empty payload":      "." + signature,
		"extra segment":      token + ".x",
		"padded":             token + "=",
		"garbage":            "!!!.???",
		"empty":              "",
	}
	for name, bad := range cases {
		if _, err := env.app.Download(t.Context(), bad); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := env.app.Download(t.Context(), token); err != nil {
		t.Fatalf("the good link failed: %v", err)
	}

	t.Run("expired at the exact second", func(t *testing.T) {
		env.now = good.ExpiresAt
		defer func() { env.now = good.ExpiresAt.Add(-DefaultLinkTTL) }()
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
		env.now = good.ExpiresAt.Add(-time.Second)
		if _, err := env.app.Download(t.Context(), token); err != nil {
			t.Errorf("one second before expiry: %v", err)
		}
	})
	t.Run("disabled user", func(t *testing.T) {
		user := env.store.users[env.auth.User.ID]
		disabled := env.now
		user.DisabledAt = &disabled
		env.store.users[user.ID] = user
		defer func() { user.DisabledAt = nil; env.store.users[user.ID] = user }()
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("document no longer the user's", func(t *testing.T) {
		doc := env.store.documents[id]
		env.store.documents[id] = domain.Document{ID: id, UserID: domain.NewID()}
		defer func() { env.store.documents[id] = doc }()
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("artifact missing", func(t *testing.T) {
		saved := env.store.artifacts
		env.store.artifacts = map[artifactKey]domain.Artifact{}
		defer func() { env.store.artifacts = saved }()
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestRotatedKeyInvalidatesLinksAfterRestart(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	link, err := env.export(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, link.DownloadURL)

	restart := func() *App {
		next := NewWithOptions(env.store, &fakeHasher{}, Options{Renderer: env.renderer, BaseURL: "http://chitragupta.test:8090"})
		next.now = func() time.Time { return env.now }
		if err := next.LoadSigningKey(t.Context()); err != nil {
			t.Fatal(err)
		}
		return next
	}
	if _, err := restart().Download(t.Context(), token); err != nil {
		t.Fatalf("a restart without rotation dropped the link: %v", err)
	}
	if err := env.app.RotateSigningKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.Download(t.Context(), token); err != nil {
		t.Errorf("rotation took effect before the restart: %v", err)
	}
	if _, err := restart().Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("after the restart: %v, want ErrNotFound", err)
	}
}

func TestSigningKeyIsRandomBase64OfThirtyTwoBytes(t *testing.T) {
	env := newExportEnv(t, Options{})
	raw, err := env.store.Setting(t.Context(), "signing_key")
	if err != nil {
		t.Fatal(err)
	}
	other := newExportEnv(t, Options{})
	rawOther, _ := other.store.Setting(t.Context(), "signing_key")
	if raw == rawOther || len(raw) != 44 {
		t.Errorf("keys %q and %q", raw, rawOther)
	}
}

func TestDownloadRejectsANoncanonicalSignatureSpelling(t *testing.T) {
	env := newExportEnv(t, Options{})
	result, err := env.export(env.newDocument("Acme"), 0)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, result.DownloadURL)
	if _, err := env.app.Download(env.t.Context(), token); err != nil {
		t.Fatalf("the genuine link: %v", err)
	}
	// RawURLEncoding skips CR and LF, so these decode to the same MAC bytes.
	for _, spelled := range []string{token + "\n", strings.Replace(token, ".", ".\r\n", 1)} {
		if _, err := env.app.Download(env.t.Context(), spelled); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%q: err = %v, want not found", spelled, err)
		}
	}
}

func TestExportGetsTheWorkerAheadOfQueuedPreviewsThroughTheApp(t *testing.T) {
	env := newExportEnv(t, Options{RenderWorkers: 1, RenderQueue: 1})
	id := env.newDocument("Acme")
	user := env.auth.User.ID

	// One preview owns the only worker and a second fills the preview queue (floor(1/2) -> 1).
	running := acquirePreviewOK(t, env.app.admission, user, "tab-1")
	queuedCh := startPreview(t.Context(), env.app.admission, user, "tab-2")
	waitForAdmission(t, "second preview queued", func() bool {
		return previewWaiterCount(env.app.admission) == 1
	})

	started, finish := make(chan struct{}), make(chan struct{})
	env.renderer.render = func(int, domain.RenderInput) ([]byte, error) {
		close(started)
		<-finish
		return []byte("%PDF-export-ahead-of-preview"), nil
	}
	type exportOutcome struct {
		result ExportResult
		err    error
	}
	exportCh := make(chan exportOutcome, 1)
	go func() {
		result, err := env.app.Export(t.Context(), ExportRequest{UserID: user, DocumentID: id})
		exportCh <- exportOutcome{result: result, err: err}
	}()
	waitForAdmission(t, "export accepted beside a full preview queue", func() bool {
		return env.app.admission.waiting() == 1
	})

	running.ReleaseWorker()
	select {
	case <-started:
	case <-time.After(admissionTestTimeout):
		t.Fatal("export did not acquire the freed worker")
	}
	select {
	case res := <-queuedCh:
		t.Fatalf("queued preview acquired the worker before the export: %+v", res)
	default:
	}
	if got := previewWaiterCount(env.app.admission); got != 1 {
		t.Fatalf("preview waiters while export compiles = %d, want 1", got)
	}

	close(finish)
	var outcome exportOutcome
	select {
	case outcome = <-exportCh:
	case <-time.After(admissionTestTimeout):
		t.Fatal("export did not finish")
	}
	if outcome.err != nil || outcome.result.SHA256 == "" || outcome.result.Version != 1 {
		t.Fatalf("export outcome = %+v", outcome)
	}

	queued := waitPreview(t, queuedCh)
	if queued.err != nil || queued.lease == nil {
		t.Fatalf("queued preview after the export = %+v", queued)
	}
	if err := queued.lease.Context().Err(); err != nil {
		t.Fatalf("queued preview was cancelled: %v", context.Cause(queued.lease.Context()))
	}
	running.Done()
	queued.lease.ReleaseWorker()
	queued.lease.Done()
	waitForAdmission(t, "admission idle", func() bool { return workersInUseCount(env.app.admission) == 0 })
	assertIdleAdmission(t, env.app.admission)
}

func TestExportPassesTheRequestIDToTheRenderer(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	_, err := env.app.Export(env.t.Context(), ExportRequest{UserID: env.auth.User.ID, DocumentID: id, RequestID: "req-123"})
	if err != nil {
		t.Fatal(err)
	}
	if got := env.renderer.inputs[0].RequestID; got != "req-123" {
		t.Errorf("RequestID = %q", got)
	}
}

func TestExportRefusesAnOversizedRenderBeforeStoringOrEmbedding(t *testing.T) {
	env := newExportEnv(t, Options{})
	id := env.newDocument("Acme")
	env.renderer.render = func(int, domain.RenderInput) ([]byte, error) {
		return make([]byte, domain.MaxArtifactBytes+1), nil
	}
	_, err := env.app.Export(env.t.Context(), ExportRequest{UserID: env.auth.User.ID, DocumentID: id, IncludeFile: true})
	if de := wantErrorCode(t, err, "render_failed"); de.Details[0].Category != string(domain.RenderOutputTooLarge) {
		t.Errorf("details = %+v", de.Details)
	}
	env.renderer.render = nil
	if _, err := env.export(id, 0); err != nil {
		t.Fatalf("nothing oversized may have been stored: %v", err)
	}
	if env.renderer.callCount() != 2 {
		t.Errorf("compiles = %d, want 2 (the oversized result was not stored)", env.renderer.callCount())
	}
}

func TestAllowRenderThenExportAdmittedSpendsOneToken(t *testing.T) {
	env := newExportEnv(t, Options{RenderRate: 2})
	id := env.newDocument("Acme")
	user := env.auth.User.ID
	for range 2 {
		if err := env.app.AllowRender(env.t.Context(), user); err != nil {
			t.Fatal(err)
		}
		if _, err := env.app.ExportAdmitted(env.t.Context(), ExportRequest{UserID: user, DocumentID: id}); err != nil {
			t.Fatal(err)
		}
	}
	wantErrorCode(t, env.app.AllowRender(env.t.Context(), user), "rate_limited")
}

func TestDownloadsShareABoundedNumberOfTransferSlots(t *testing.T) {
	env := newExportEnv(t, Options{DownloadSlots: 1})
	result, err := env.export(env.newDocument("Acme"), 0)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, result.DownloadURL)
	first, err := env.app.Download(env.t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	// An unverifiable link never reaches the slots, so it cannot be used to probe or fill them.
	if _, err := env.app.Download(env.t.Context(), token+"x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("bad link while busy: %v", err)
	}
	_, err = env.app.Download(env.t.Context(), token)
	if de := wantErrorCode(t, err, "busy"); de.Details[0].RetryAfterS == nil {
		t.Errorf("details = %+v", de.Details)
	}
	first.Release()
	second, err := env.app.Download(env.t.Context(), token)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	second.Release()
}

func TestSaturatedSlotsDoNotTellRejectedLinksFromForgedOnes(t *testing.T) {
	env := newExportEnv(t, Options{DownloadSlots: 1})
	id := env.newDocument("Acme")
	result, err := env.export(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, result.DownloadURL)
	held, err := env.app.Download(env.t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()

	t.Run("disabled owner", func(t *testing.T) {
		user := env.store.users[env.auth.User.ID]
		disabled := env.now
		user.DisabledAt = &disabled
		env.store.users[user.ID] = user
		defer func() { user.DisabledAt = nil; env.store.users[user.ID] = user }()
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("artifact missing", func(t *testing.T) {
		saved := env.store.artifacts
		env.store.artifacts = map[artifactKey]domain.Artifact{}
		defer func() { env.store.artifacts = saved }()
		if _, err := env.app.Download(t.Context(), token); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("eligible link", func(t *testing.T) {
		_, err := env.app.Download(t.Context(), token)
		wantErrorCode(t, err, "busy")
	})
}
