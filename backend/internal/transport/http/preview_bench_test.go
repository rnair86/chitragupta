package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/typst"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	benchPages  = 3
	benchRuns   = 20
	benchTarget = 500 * time.Millisecond
)

// observedRenderer counts how many preview compiles start while an export waits for a worker.
type observedRenderer struct {
	domain.Renderer

	mu         sync.Mutex
	svgStarts  int
	fontChecks map[string]int // request ID to svgStarts when its fonts were checked
	overtaken  []int          // per export: preview compiles started while it waited
}

// Fonts is an export's last step before it joins the render queue.
func (r *observedRenderer) Fonts(ctx context.Context) ([]domain.FontFamily, error) {
	r.mu.Lock()
	r.fontChecks[requestIDFromContext(ctx)] = r.svgStarts
	r.mu.Unlock()
	return r.Renderer.Fonts(ctx)
}

func (r *observedRenderer) RenderSVG(ctx context.Context, in domain.RenderInput) ([]string, error) {
	r.mu.Lock()
	r.svgStarts++
	r.mu.Unlock()
	return r.Renderer.RenderSVG(ctx, in)
}

func (r *observedRenderer) RenderPDF(ctx context.Context, in domain.RenderInput) ([]byte, error) {
	r.mu.Lock()
	r.overtaken = append(r.overtaken, r.svgStarts-r.fontChecks[in.RequestID])
	r.mu.Unlock()
	return r.Renderer.RenderPDF(ctx, in)
}

func (r *observedRenderer) starts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.svgStarts
}

func (r *observedRenderer) takeOvertaken() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	taken := r.overtaken
	r.overtaken = nil
	return taken
}

// previewBench is an HTTP server that compiles with the real renderer and the default limits.
type previewBench struct {
	env      *authTestEnv
	server   *httptest.Server
	renderer *observedRenderer
	workRoot string // where the renderer creates its work folders
}

func newPreviewBench(t *testing.T) *previewBench {
	t.Helper()
	if os.Getenv("CHITRAGUPTA_PREVIEW_BENCH") != "1" {
		t.Skip("skipping: set CHITRAGUPTA_PREVIEW_BENCH=1 to measure previews")
	}
	config := benchRendererConfig(t)
	// Set after the helper is built, so only render work folders land here.
	workRoot := filepath.Join(t.TempDir(), "render")
	if err := os.Mkdir(workRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, workRoot)
	}

	b := &previewBench{env: newBrowserEnv(t, nil), workRoot: workRoot}
	b.renderer = &observedRenderer{Renderer: typst.New(config), fontChecks: map[string]int{}}
	toolchain, err := b.renderer.Toolchain(t.Context())
	if err != nil {
		t.Fatalf("Typst does not run in the sandbox: %v", err)
	}
	if toolchain.TypstVersion != "0.15.1" {
		benchToolMissing(t, "found Typst %s, need 0.15.1", toolchain.TypstVersion)
	}
	// Zero render options select the production defaults (design 11.5).
	b.env.app = app.NewWithOptions(b.env.store, b.env.hasher, app.Options{
		SessionTTL: 720 * time.Hour, LoginRate: 50, Renderer: b.renderer, BaseURL: testBase,
	})
	if err := b.env.app.LoadSigningKey(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.env.handler = NewHandler(Config{
		BaseURL: &url.URL{Scheme: "http", Host: "app.test:8090"},
		Version: "v0.1.0",
		Logger:  slog.New(slog.NewJSONHandler(io.Discard, nil)),
		App:     b.env.app,
		Ready:   b.env.store.Ready,
	})
	b.server = httptest.NewServer(b.env.handler)
	t.Cleanup(b.server.Close)
	// A starved request fails the test instead of hanging it.
	b.server.Client().Timeout = 20 * time.Second
	return b
}

func benchToolMissing(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("CHITRAGUPTA_REQUIRE_TYPST") == "1" {
		t.Fatalf("CHITRAGUPTA_REQUIRE_TYPST=1 but "+format, args...)
	}
	t.Skipf("skipping: "+format, args...)
}

func benchRendererConfig(t *testing.T) typst.Config {
	t.Helper()
	fonts := os.Getenv("BUNDLED_FONTS_DIR")
	if fonts == "" {
		fonts = "../../../../build/.cache/fonts"
	}
	fonts, err := filepath.Abs(fonts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("typst"); err != nil {
		benchToolMissing(t, "Typst is not on PATH: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fonts, "source-sans-3")); err != nil {
		benchToolMissing(t, "the bundled fonts are not in %s", fonts)
	}
	helper := filepath.Join(t.TempDir(), "helper.exe")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", helper, "../../sandbox/testhelper")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the test helper: %v\n%s", err, out)
	}
	return typst.Config{
		HelperPath: helper, FontDir: fonts, Proxy: typst.DefaultProxy,
		Timeout: typst.DefaultTimeout, MemoryBytes: typst.DefaultMemoryBytes,
	}
}

// benchMember is a member whose fictional resume fills three pages.
type benchMember struct {
	id      string
	cookie  *http.Cookie
	content string // browser draft content
}

func (b *previewBench) member(t *testing.T, username string) benchMember {
	t.Helper()
	ctx := t.Context()
	m := benchMember{}
	m.id, m.cookie = b.env.activeMember(t, username)
	if _, err := b.env.app.SaveSeedProfileBasics(ctx, m.id, app.BasicsInput{Name: "Alex Morgan", Title: "Software Engineer"}); err != nil {
		t.Fatal(err)
	}
	profile, err := b.env.app.GetProfile(ctx, m.id)
	if err != nil {
		t.Fatal(err)
	}
	entries := benchEntries()
	sections := []map[string]any{}
	for _, section := range profile.Sections {
		drafts := []map[string]any{}
		for _, data := range entries[section.Slug] {
			raw, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := b.env.app.CreateSeedProfileEntry(ctx, m.id, section.ID, raw)
			if err != nil {
				t.Fatalf("creating a %s entry: %v", section.Slug, err)
			}
			drafts = append(drafts, map[string]any{"entry_id": entry.ID, "refresh": true, "expected_entry": map[string]any{
				"display_style": entry.DisplayStyle, "is_featured": entry.IsFeatured, "data": entry.Data,
			}})
		}
		if len(drafts) > 0 {
			sections = append(sections, map[string]any{
				"section_id": section.ID, "refresh_title": true, "expected_section_title": section.Title, "entries": drafts,
			})
		}
	}
	content, err := json.Marshal(map[string]any{
		"basics": map[string]any{
			"refresh_contact": true,
			"expected_contact": map[string]any{"name": "Alex Morgan", "email": "", "phone": "",
				"location": map[string]any{}, "links": []any{}, "custom": map[string]any{}},
			"refresh_introduction":  true,
			"expected_introduction": map[string]any{"headline": "Software Engineer"},
		},
		"sections": sections,
	})
	if err != nil {
		t.Fatal(err)
	}
	m.content = string(content)
	return m
}

// benchEntries extends the seed profile's fictional career to three pages, by section slug.
func benchEntries() map[string][]map[string]any {
	highlights := func(texts ...string) []map[string]any {
		out := make([]map[string]any, len(texts))
		for i, text := range texts {
			out[i] = map[string]any{"text": text}
		}
		return out
	}
	entries := map[string][]map[string]any{
		"education": {
			{"institution": "Fictional State University", "area": "Computer Science", "studyType": "MSc", "startDate": "2008", "endDate": "2010"},
			{"institution": "Example College", "area": "Mathematics", "studyType": "BSc", "startDate": "2004", "endDate": "2008"},
		},
		"skills": {
			{"name": "Engineering", "keywords": []string{"Go", "SQL", "TypeScript", "Python"}},
			{"name": "Platforms", "keywords": []string{"Linux", "Containers", "Stream processing", "Observability"}},
		},
	}
	for i, company := range []string{"Northstar Labs", "Example Robotics", "Sample Analytics", "Placeholder Systems", "Imaginary Networks", "Demo Logistics", "Specimen Software"} {
		start := 2022 - 2*i
		entries["work"] = append(entries["work"], map[string]any{
			"name": company, "position": "Software Engineer", "location": "Springfield, IL",
			"startDate": fmt.Sprintf("%d-03", start), "endDate": fmt.Sprintf("%d-02", start+2),
			"summary": "Owned the data tools that " + company + " product teams used to plan, ship and measure their work.",
			"highlights": highlights(
				"Moved nightly batch reports to a streaming pipeline, so teams saw results within minutes instead of the next day.",
				"Cut the cost of the busiest storage cluster by removing duplicate copies and archiving data nobody had read in a year.",
				"Wrote the on-call guide and led the review after each incident, which halved repeat pages over two quarters.",
				"Mentored three engineers through their first production launches and ran the weekly design review.",
				"Replaced a hand-run release checklist with a pipeline that tests, signs and publishes every build.",
				"Added data quality checks at every hand-off, so a bad feed is held back before it reaches a customer report.",
				"Agreed service levels with four product teams and published a dashboard that shows how each one is tracking.",
				"Planned a storage migration that moved every fictional customer without downtime or a single lost record.",
			),
		})
	}
	for _, project := range []string{"Atlas", "Beacon", "Compass", "Drift", "Ember", "Fathom", "Grove", "Harbor"} {
		entries["projects"] = append(entries["projects"], map[string]any{
			"name": project, "description": "A fictional data catalog that keeps table owners, schemas and freshness in one place.",
			"highlights": highlights(
				"Designed the schema history so that every change can be traced to a review.",
				"Published a small command-line client used by every example team.",
				"Added search across owners, columns and descriptions, with results ranked by recent use.",
			),
		})
	}
	return entries
}

func (m benchMember) preview(draftID string) string {
	return fmt.Sprintf(`{"draft_id":%q,"title":"Three page resume","content":%s}`, draftID, m.content)
}

type benchAnswer struct {
	status int
	body   []byte
	took   time.Duration // from sending the request to reading the whole response
}

func (b *previewBench) post(m benchMember, path, body string) (benchAnswer, error) {
	req, err := http.NewRequest(http.MethodPost, b.server.URL+path, strings.NewReader(body))
	if err != nil {
		return benchAnswer{}, err
	}
	req.Host = "app.test:8090"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testBase)
	req.Header.Set(memberHeaderName, m.id)
	req.AddCookie(m.cookie)
	start := time.Now()
	res, err := b.server.Client().Do(req)
	if err != nil {
		return benchAnswer{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return benchAnswer{status: res.StatusCode, body: data, took: time.Since(start)}, err
}

// mustPreview requires a complete three-page answer.
func (b *previewBench) mustPreview(t *testing.T, m benchMember, draftID string) benchAnswer {
	t.Helper()
	got, err := b.post(m, "/api/v1/documents/preview", m.preview(draftID))
	if err != nil {
		t.Fatal(err)
	}
	var answer previewAnswer
	if err := json.Unmarshal(got.body, &answer); err != nil || got.status != http.StatusOK {
		t.Fatalf("preview = %d %.300s", got.status, got.body)
	}
	if answer.PageCount != benchPages || len(answer.Pages) != benchPages {
		t.Fatalf("page_count = %d with %d pages, want %d", answer.PageCount, len(answer.Pages), benchPages)
	}
	for i, page := range answer.Pages {
		if !strings.HasPrefix(page, "<svg") {
			t.Fatalf("page %d is not an SVG: %.40q", i+1, page)
		}
	}
	return got
}

// saveDocuments saves n resumes, each of which compiles on its first export.
func (b *previewBench) saveDocuments(t *testing.T, m benchMember, n int) []string {
	t.Helper()
	ids := make([]string, n)
	for i := range ids {
		got, err := b.post(m, "/api/v1/documents", fmt.Sprintf(`{"request_key":"bench-%d","title":"Resume %d","content":%s}`, i, i, m.content))
		if err != nil {
			t.Fatal(err)
		}
		var saved domain.SaveResumeResult
		if err := json.Unmarshal(got.body, &saved); err != nil || got.status != http.StatusCreated {
			t.Fatalf("save = %d %.300s", got.status, got.body)
		}
		ids[i] = saved.Document.ID
	}
	return ids
}

func (b *previewBench) mustExport(t *testing.T, m benchMember, documentID string) time.Duration {
	t.Helper()
	got, err := b.post(m, "/api/v1/documents/"+documentID+"/export", `{}`)
	if err != nil || got.status != http.StatusOK {
		t.Fatalf("export = %d %.300s, %v", got.status, got.body, err)
	}
	return got.took
}

// percentile is the nearest-rank percentile: p95 of 20 is the 19th smallest.
func percentile(durations []time.Duration, p int) time.Duration {
	sorted := slices.Sorted(slices.Values(durations))
	return sorted[(len(sorted)*p+99)/100-1]
}

func logLatency(t *testing.T, name string, durations []time.Duration) {
	t.Helper()
	t.Logf("%s: n=%d p50=%v p95=%v max=%v", name, len(durations),
		percentile(durations, 50).Round(time.Millisecond/10), percentile(durations, 95).Round(time.Millisecond/10),
		slices.Max(durations).Round(time.Millisecond/10))
}

// assertNothingLeft waits for cancelled compiles to end, then requires no work folder and, on
// Linux, no child process: the helper becomes Typst there, so a compile is a direct child.
func (b *previewBench) assertNothingLeft(t *testing.T) {
	t.Helper()
	var folders []os.DirEntry
	var children []string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var err error
		if folders, err = os.ReadDir(b.workRoot); err != nil {
			t.Fatal(err)
		}
		children = childProcesses(t)
		if len(folders)+len(children) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("left behind: %d work folders, child processes %q", len(folders), children)
			return
		}
	}
	if runtime.GOOS == "linux" {
		t.Log("left behind: 0 work folders, 0 child processes")
	} else {
		t.Log("left behind: 0 work folders (child processes are only checked on Linux)")
	}
}

// childProcesses lists this process's children, zombies included, as "comm state".
func childProcesses(t *testing.T) []string {
	t.Helper()
	if runtime.GOOS != "linux" {
		return nil
	}
	stats, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil || len(stats) == 0 {
		t.Fatalf("reading /proc: %d processes, %v", len(stats), err)
	}
	var children []string
	for _, path := range stats {
		stat, err := os.ReadFile(path)
		if err != nil {
			continue // it exited since the listing
		}
		// "pid (comm) state ppid ...", where comm may itself hold spaces and parentheses.
		end := bytes.LastIndexByte(stat, ')')
		fields := strings.Fields(string(stat[end+1:]))
		if fields[1] == strconv.Itoa(os.Getpid()) {
			children = append(children, string(stat[bytes.IndexByte(stat, '(')+1:end])+" "+fields[0])
		}
	}
	return children
}

// TestPreviewTimingBenchmark is the Phase 11 exit check (rest-routes.md section 11.4). It needs an
// idle machine and no race detector, so it only runs in its own CI step.
func TestPreviewTimingBenchmark(t *testing.T) {
	b := newPreviewBench(t)
	m := b.member(t, "previewer")
	warmUp := b.mustPreview(t, m, "draft")
	t.Logf("warm-up: %v, response of %d KiB", warmUp.took.Round(time.Millisecond/10), len(warmUp.body)>>10)
	runs := make([]time.Duration, benchRuns)
	for i := range runs {
		runs[i] = b.mustPreview(t, m, "draft").took
	}
	logLatency(t, "sequential previews", runs)
	if p95 := percentile(runs, 95); p95 >= benchTarget {
		t.Errorf("p95 = %v, want under %v; runs %v", p95, benchTarget, runs)
	}
	b.assertNothingLeft(t)
}

// TestPreviewContentionAndChurn measures what previews cost other requests. Latencies depend on the
// runner, so they are logged; scheduling order, answers and clean-up are asserted.
func TestPreviewContentionAndChurn(t *testing.T) {
	b := newPreviewBench(t)
	victim := b.member(t, "victim")
	documents := b.saveDocuments(t, victim, 15)
	idle, saturated, churned := documents[:5], documents[5:10], documents[10:]

	var exports, previews []time.Duration
	for _, id := range idle {
		exports = append(exports, b.mustExport(t, victim, id))
		previews = append(previews, b.mustPreview(t, victim, "victim").took)
	}
	logLatency(t, "idle exports", exports)
	logLatency(t, "idle previews", previews)

	t.Run("exports overtake a full preview queue", func(t *testing.T) { b.measureSaturation(t, victim, saturated) })
	t.Run("replacing drafts in a tight loop", func(t *testing.T) { b.measureChurn(t, victim, churned) })
}

// measureSaturation keeps three members at their cap of two previews, which fills both workers and
// the preview queue of four, and exports into that load.
func (b *previewBench) measureSaturation(t *testing.T, exporter benchMember, documents []string) {
	const members, drafts, workers = 3, 2, app.DefaultRenderWorkers
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		statuses = map[int]int{}
		previews []time.Duration
		inFlight atomic.Int32
	)
	stop := make(chan struct{})
	stopLoad := sync.OnceFunc(func() {
		close(stop)
		wg.Wait()
	})
	defer stopLoad()
	for i := range members {
		m := b.member(t, fmt.Sprintf("busy-%d", i))
		for draft := range drafts {
			wg.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
					}
					inFlight.Add(1)
					got, err := b.post(m, "/api/v1/documents/preview", m.preview(strconv.Itoa(draft)))
					inFlight.Add(-1)
					if err != nil {
						t.Errorf("preview: %v", err)
						return
					}
					mu.Lock()
					statuses[got.status]++
					if got.status == http.StatusOK {
						previews = append(previews, got.took)
					}
					mu.Unlock()
					if got.status == http.StatusServiceUnavailable {
						// An export holding a worker leaves room for five of the six previews.
						time.Sleep(5 * time.Millisecond)
					}
				}
			})
		}
	}
	for started, deadline := b.renderer.starts(), time.Now().Add(20*time.Second); b.renderer.starts() < started+20; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("previews never saturated the workers")
		}
	}

	b.renderer.takeOvertaken()
	var exports []time.Duration
	// Previews in flight beyond the two that can compile, as the clients see them.
	var beyondWorkers []int
	for _, id := range documents {
		beyondWorkers = append(beyondWorkers, int(inFlight.Load())-workers)
		exports = append(exports, b.mustExport(t, exporter, id))
	}
	overtaken := b.renderer.takeOvertaken()
	stopLoad()
	if len(previews) == 0 {
		t.Fatalf("no saturating preview succeeded: %v", statuses)
	}

	logLatency(t, "exports while previews saturate the workers", exports)
	logLatency(t, "saturating previews", previews)
	t.Logf("saturating preview answers by status: %v", statuses)
	t.Logf("previews in flight beyond the workers when each export was sent: %v; previews started before it: %v", beyondWorkers, overtaken)
	if slices.Sort(beyondWorkers); beyondWorkers[len(beyondWorkers)/2] <= workers {
		t.Errorf("previews in flight beyond the workers = %v, too few to show that exports overtake them", beyondWorkers)
	}
	// Each worker can pass to a preview in the instant before the export queues. First come, first
	// served would let every waiting preview start first.
	if len(overtaken) != len(documents) || slices.Max(overtaken) > workers {
		t.Errorf("previews started before each of %d exports = %v, want at most %d", len(documents), overtaken, workers)
	}
	for status := range statuses {
		if status != http.StatusOK && status != http.StatusServiceUnavailable {
			t.Errorf("a saturating preview answered %d", status)
		}
	}
	b.assertNothingLeft(t)
}

// measureChurn is one member replacing both of their drafts with no pause at all, over the six
// connections a browser opens to one host, while another member previews and exports. The editor
// waits 300 ms between previews.
func (b *previewBench) measureChurn(t *testing.T, victim benchMember, documents []string) {
	const connections = 6
	churner := b.member(t, "churner")
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		statuses = map[int]int{}
	)
	started, begin := b.renderer.starts(), time.Now()
	stop := make(chan struct{})
	stopLoad := sync.OnceFunc(func() {
		close(stop)
		wg.Wait()
	})
	defer stopLoad()
	for i := range connections {
		body := churner.preview([]string{"a", "b"}[i%2])
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				got, err := b.post(churner, "/api/v1/documents/preview", body)
				if err != nil {
					t.Errorf("preview: %v", err)
					return
				}
				mu.Lock()
				statuses[got.status]++
				mu.Unlock()
			}
		})
	}

	time.Sleep(500 * time.Millisecond)
	b.renderer.takeOvertaken()
	var exports, previews []time.Duration
	for _, id := range documents {
		exports = append(exports, b.mustExport(t, victim, id))
		for range 4 {
			previews = append(previews, b.mustPreview(t, victim, "victim").took)
		}
	}
	overtaken := b.renderer.takeOvertaken()
	stopLoad()
	elapsed := time.Since(begin)

	logLatency(t, "another member's exports during churn", exports)
	logLatency(t, "another member's previews during churn", previews)
	total := 0
	for _, n := range statuses {
		total += n
	}
	t.Logf("churn: %d requests in %v, answers by status %v, %d preview compiles started, previews started before each export %v",
		total, elapsed.Round(time.Millisecond), statuses, b.renderer.starts()-started-len(previews), overtaken)
	if statuses[http.StatusConflict] == 0 {
		t.Errorf("no preview was superseded: %v", statuses)
	}
	for status := range statuses {
		if status != http.StatusOK && status != http.StatusConflict && status != http.StatusServiceUnavailable {
			t.Errorf("a churning preview answered %d", status)
		}
	}
	b.assertNothingLeft(t)
	// The churner's slots came back too.
	for _, draft := range []string{"a", "b"} {
		b.mustPreview(t, churner, draft)
	}
}
