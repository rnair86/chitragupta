package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// ExportRequest asks for a saved revision as a PDF. Version 0 is the latest.
type ExportRequest struct {
	UserID      string
	DocumentID  string
	Version     int
	IncludeFile bool
	// RequestID correlates the compile subprocess's logs with the request.
	RequestID string
}

// ExportResult is the shared answer of MCP render_document and the REST export
// (render_document.v1 sections 2.3 and 3). PDF is set only with IncludeFile.
type ExportResult struct {
	DocumentID  string
	Version     int
	Format      string
	DownloadURL string
	ExpiresAt   time.Time
	SizeBytes   int64
	SHA256      string
	Filename    string
	PDF         []byte
}

// Download is a stored PDF ready to serve.
type Download struct {
	PDF      []byte
	Filename string
	// Release frees the transfer slot; call it once the response has been written.
	Release func()
}

// exportSource is what the first read snapshot of an export hands on.
type exportSource struct {
	document domain.Document
	revision domain.DocumentRevision
	content  exportContent
	artifact domain.Artifact
	stored   bool
	template string
}

type exportContent struct {
	resume      *domain.ResumeContent
	coverLetter *domain.CoverLetterContent
}

func exportInternalError(cause string) error {
	return fmt.Errorf("%s: %w", cause, &domain.Error{Code: "internal_error", Message: "An unexpected error occurred"})
}

func decodeExportContent(kind domain.DocumentKind, rev domain.DocumentRevision) (exportContent, error) {
	switch kind {
	case domain.DocumentResume:
		if rev.ContentSchemaVersion != domain.ContentSchemaVersion {
			return exportContent{}, exportInternalError("unsupported resume content schema version")
		}
		if err := checkContentVersion(rev); err != nil {
			return exportContent{}, fmt.Errorf("%w: %w", err, &domain.Error{Code: "internal_error", Message: "An unexpected error occurred"})
		}
		var content domain.ResumeContent
		if err := json.Unmarshal([]byte(rev.ContentJSON), &content); err != nil {
			return exportContent{}, exportInternalError("reading stored resume content")
		}
		return exportContent{resume: &content}, nil
	case domain.DocumentCoverLetter:
		content, err := domain.DecodeCoverLetterContent([]byte(rev.ContentJSON), rev.ContentSchemaVersion)
		if err != nil {
			return exportContent{}, err
		}
		return exportContent{coverLetter: &content}, nil
	default:
		return exportContent{}, exportInternalError("unsupported document kind")
	}
}

// Export runs render_document.v1 section 1 steps 2 and 4 to 8. The caller has already passed
// authentication and validated the input.
func (a *App) Export(ctx context.Context, req ExportRequest) (ExportResult, error) {
	if err := a.AllowRender(ctx, req.UserID); err != nil {
		return ExportResult{}, err
	}
	return a.ExportAdmitted(ctx, req)
}

// ExportAdmitted is Export for a caller that already spent the member's token with AllowRender,
// so the limiter can run before the input is parsed without charging the call twice.
func (a *App) ExportAdmitted(ctx context.Context, req ExportRequest) (ExportResult, error) {
	if a.renderer == nil {
		return ExportResult{}, errors.New("exporting: no renderer is configured")
	}
	src, err := a.exportSource(ctx, req)
	if err != nil {
		return ExportResult{}, err
	}
	artifact := src.artifact
	if !src.stored {
		if artifact, err = a.compile(ctx, src, req.RequestID); err != nil {
			return ExportResult{}, err
		}
	}
	expires := linkExpiry(a.now(), a.linkTTL)
	token, err := a.signLink(linkClaims{
		User: src.document.UserID, Document: src.document.ID, Version: src.revision.Version,
		Format: domain.FormatPDF, Expires: expires.Unix(),
	})
	if err != nil {
		return ExportResult{}, fmt.Errorf("exporting: %w", err)
	}
	result := ExportResult{
		DocumentID: src.document.ID, Version: src.revision.Version, Format: domain.FormatPDF,
		DownloadURL: a.baseURL + "/dl/" + token, ExpiresAt: time.Unix(expires.Unix(), 0).UTC(),
		SizeBytes: artifact.Size, SHA256: artifact.SHA256, Filename: revisionFilename(src.document.Kind, src.revision),
	}
	if req.IncludeFile {
		if len(artifact.Bytes) > domain.MaxArtifactBytes {
			return ExportResult{}, domain.RenderFailed(domain.RenderOutputTooLarge)
		}
		result.PDF = artifact.Bytes
	}
	return result, nil
}

// exportSource reads the document, the revision and any stored artifact in one snapshot. On a
// miss it also reads the template source, so the compile needs no second read.
func (a *App) exportSource(ctx context.Context, req ExportRequest) (exportSource, error) {
	var src exportSource
	err := a.store.View(ctx, func(r domain.Reader) error {
		var err error
		id := strings.ToLower(req.DocumentID)
		if src.document, err = r.DocumentByID(ctx, req.UserID, id); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return missingDocument("document_id", req.DocumentID+" not found", err)
			}
			return err
		}
		version := req.Version
		if version == 0 {
			version = src.document.Version
		}
		if src.revision, err = r.DocumentRevision(ctx, req.UserID, src.document.ID, version); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return missingDocument("version", fmt.Sprintf("version %d not found", version), err)
			}
			return err
		}
		if src.content, err = decodeExportContent(src.document.Kind, src.revision); err != nil {
			return err
		}
		src.artifact, err = r.ArtifactByRevision(ctx, src.revision.ID, domain.FormatPDF)
		if err == nil {
			src.stored = true
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		tv, err := r.TemplateVersion(ctx, src.revision.TemplateID, src.revision.TemplateVersion)
		if err != nil {
			return fmt.Errorf("reading the revision's template: %v", err)
		}
		if src.template, err = r.TemplateSource(ctx, tv.SourceHash); err != nil {
			return fmt.Errorf("reading the template source: %v", err)
		}
		return nil
	})
	if err != nil {
		return exportSource{}, fmt.Errorf("exporting: %w", err)
	}
	return src, nil
}

// checkFrozenThemeFonts verifies an uncached revision's frozen fonts exist before entering the
// render queue, so Typst never silently substitutes another font and stores a wrong-font PDF.
func (a *App) checkFrozenThemeFonts(ctx context.Context, theme string) error {
	body, heading, err := domain.ThemeFontFamilies([]byte(theme))
	if err != nil {
		return fmt.Errorf("reading the frozen theme: %w", err)
	}
	fonts, err := a.renderer.Fonts(ctx)
	if err != nil {
		return fmt.Errorf("discovering fonts: %w", err)
	}
	available := make(map[string]struct{}, len(fonts))
	for _, font := range fonts {
		available[font.Family] = struct{}{}
	}
	for _, family := range []string{body, heading} {
		if _, ok := available[family]; !ok {
			return domain.RenderFailedMissingFont(family)
		}
	}
	return nil
}

// compile renders a revision outside any transaction and keeps whichever artifact was stored
// first, so concurrent callers all return the same bytes.
func (a *App) compile(ctx context.Context, src exportSource, requestID string) (domain.Artifact, error) {
	if err := a.checkFrozenThemeFonts(ctx, src.revision.ThemeSnapshotJSON); err != nil {
		return domain.Artifact{}, fmt.Errorf("exporting: %w", err)
	}
	var (
		data []byte
		err  error
	)
	switch src.document.Kind {
	case domain.DocumentResume:
		data, err = domain.TemplateData(*src.content.resume)
	case domain.DocumentCoverLetter:
		data, err = domain.CoverLetterTemplateData(*src.content.coverLetter)
	default:
		err = exportInternalError("unsupported document kind")
	}
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("exporting: %w", err)
	}
	release, err := a.admission.acquireExport(ctx)
	if err != nil {
		return domain.Artifact{}, err
	}
	defer release()

	pdf, err := a.renderer.RenderPDF(ctx, domain.RenderInput{
		Source: []byte(src.template), Data: data, Theme: []byte(src.revision.ThemeSnapshotJSON),
		CreatedAt: src.revision.CreatedAt, RequestID: requestID,
	})
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("exporting: %w", err)
	}
	if len(pdf) > domain.MaxArtifactBytes {
		return domain.Artifact{}, domain.RenderFailed(domain.RenderOutputTooLarge)
	}
	toolchain, err := a.renderer.Toolchain(ctx)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("exporting: %w", err)
	}
	artifact := domain.NewArtifact(src.revision.ID, pdf, toolchain, a.now().UTC())
	if err := a.store.InTx(ctx, func(tx domain.Tx) error { return tx.SaveArtifact(ctx, artifact) }); err != nil {
		return domain.Artifact{}, fmt.Errorf("exporting: %w", err)
	}
	stored, err := a.store.ArtifactByRevision(ctx, src.revision.ID, domain.FormatPDF)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("exporting: reading back the stored artifact: %w", err)
	}
	return stored, nil
}

// downloadRetryAfterS is the delay offered when every transfer slot is taken.
const downloadRetryAfterS = 5

// Download serves a signed link (render_document.v1 section 4.2). Every rejection is the bare
// ErrNotFound, so nothing says which check failed. Only an eligible link can get a busy answer.
func (a *App) Download(ctx context.Context, token string) (Download, error) {
	claims, err := a.verifyLink(token)
	if err != nil {
		return Download{}, err
	}
	if a.now().Unix() >= claims.Expires {
		return Download{}, domain.ErrNotFound
	}
	// The live checks come first and read no PDF, so a link that fails them is a 404 whether or not
	// every slot is taken. Only an eligible download takes a slot, and the bytes load behind it.
	var doc domain.Document
	var revision domain.DocumentRevision
	err = a.store.View(ctx, func(r domain.Reader) error {
		user, err := r.UserByID(ctx, claims.User)
		if err != nil {
			return err
		}
		if user.DisabledAt != nil {
			return domain.ErrNotFound
		}
		if doc, err = r.DocumentByID(ctx, claims.User, claims.Document); err != nil {
			return err
		}
		if revision, err = r.DocumentRevision(ctx, claims.User, claims.Document, claims.Version); err != nil {
			return err
		}
		_, err = r.ArtifactMetaByRevision(ctx, revision.ID, claims.Format)
		return err
	})
	if errors.Is(err, domain.ErrNotFound) {
		return Download{}, domain.ErrNotFound
	}
	if err != nil {
		return Download{}, fmt.Errorf("serving a download: %w", err)
	}
	select {
	case a.transfers <- struct{}{}:
	default:
		return Download{}, domain.DownloadBusy(downloadRetryAfterS)
	}
	release := sync.OnceFunc(func() { <-a.transfers })
	artifact, err := a.store.ArtifactByRevision(ctx, revision.ID, claims.Format)
	if errors.Is(err, domain.ErrNotFound) {
		release()
		return Download{}, domain.ErrNotFound
	}
	if err != nil {
		release()
		return Download{}, fmt.Errorf("serving a download: %w", err)
	}
	return Download{PDF: artifact.Bytes, Filename: revisionFilename(doc.Kind, revision), Release: release}, nil
}

// revisionFilename names the file from the revision's frozen title, never the head's.
func revisionFilename(kind domain.DocumentKind, revision domain.DocumentRevision) string {
	var content struct {
		Document struct {
			Title string `json:"title"`
		} `json:"document"`
	}
	_ = json.Unmarshal([]byte(revision.ContentJSON), &content)
	return domain.PDFFilenameForKind(kind, content.Document.Title)
}

// AllowRender spends one export token for the member (render_document.v1 section 1 step 2).
// Every call counts, including one that later fails validation, so a transport charges it
// before parsing and then calls ExportAdmitted.
func (a *App) AllowRender(_ context.Context, userID string) error {
	if ok, retryAfter := a.renderThrottle.Allow(userID); !ok {
		return domain.RateLimited(retryAfter)
	}
	return nil
}
