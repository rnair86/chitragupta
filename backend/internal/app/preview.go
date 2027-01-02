package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// PreviewResult is the POST /documents/preview answer (rest-routes.md section 11.1). Pages holds
// one SVG document per page. TemplateDefaultTheme is the selected template version's default
// theme without the document's overrides.
type PreviewResult struct {
	Pages                []string
	PageCount            int
	Theme                json.RawMessage
	TemplateDefaultTheme json.RawMessage
	Template             domain.TemplateRef
}

// previewSource is what one read snapshot resolves a preview draft to.
type previewSource struct {
	content      domain.ResumeContent
	theme        string
	defaultTheme string
	source       string
	template     domain.TemplateRef
}

// PreviewResume compiles an unsaved browser draft to SVG pages without writing anything. On
// success the caller must call done once the response is written, which frees the member's
// preview slot.
func (a *App) PreviewResume(ctx context.Context, userID, requestID string, body []byte) (PreviewResult, func(), error) {
	var none PreviewResult
	req, err := domain.ParseBrowserPreview(body)
	if err != nil {
		return none, nil, err
	}
	// Read before the snapshot, which must not wait on a subprocess.
	fonts, err := a.fontFamilies(ctx)
	if err != nil {
		return none, nil, fmt.Errorf("previewing: %w", err)
	}
	var src previewSource
	err = a.store.View(ctx, func(r domain.Reader) error {
		src, err = resolvePreview(ctx, r, userID, req, fonts)
		return err
	})
	if err != nil {
		return none, nil, fmt.Errorf("previewing: %w", err)
	}
	data, err := domain.TemplateData(src.content)
	if err != nil {
		return none, nil, fmt.Errorf("previewing: %w", err)
	}

	lease, err := a.admission.acquirePreview(ctx, userID, req.DraftID)
	if err != nil {
		return none, nil, err
	}
	pages, err := a.renderer.RenderSVG(lease.Context(), domain.RenderInput{
		Source: []byte(src.source), Data: data, Theme: []byte(src.theme),
		CreatedAt: a.now().UTC().Truncate(time.Millisecond), RequestID: requestID,
	})
	// Releasing the worker also ends the window in which a newer draft can supersede this one.
	lease.ReleaseWorker()
	if errors.Is(context.Cause(lease.Context()), errPreviewSuperseded) {
		err = domain.PreviewSuperseded()
	}
	if err != nil {
		lease.Done()
		return none, nil, fmt.Errorf("previewing: %w", err)
	}
	return PreviewResult{
			Pages: pages, PageCount: len(pages), Theme: json.RawMessage(src.theme),
			TemplateDefaultTheme: json.RawMessage(src.defaultTheme), Template: src.template,
		},
		lease.Done, nil
}

// resolvePreview gives a draft the content, template and theme that saving it would freeze.
func resolvePreview(ctx context.Context, r domain.Reader, userID string, req domain.BrowserPreview, fonts []string) (previewSource, error) {
	var none previewSource
	var doc domain.Document
	var base domain.DocumentRevision
	var baseContent *domain.ResumeContent
	var err error
	if req.DocumentID == "" {
		if doc.TemplateID, doc.TemplateVersion, err = builtinTemplate(ctx, r, domain.BuiltinResumeKey, "resume"); err != nil {
			return none, err
		}
	} else {
		if doc, err = ownedDocument(ctx, r, userID, domain.DocumentResume, "resume", "document_id", req.DocumentID); err != nil {
			return none, err
		}
		base, err = r.DocumentRevision(ctx, userID, doc.ID, req.BaseVersion)
		if errors.Is(err, domain.ErrNotFound) {
			return none, missingDocument("base_version", fmt.Sprintf("version %d not found", req.BaseVersion), err)
		}
		if err != nil {
			return none, fmt.Errorf("reading the base revision: %w", err)
		}
		if err := json.Unmarshal([]byte(base.ContentJSON), &baseContent); err != nil {
			return none, fmt.Errorf("decoding the base revision: %w", err)
		}
		doc.TemplateID, doc.TemplateVersion = base.TemplateID, cmp.Or(req.TemplateVersion, base.TemplateVersion)
		doc.ThemeOverridesJSON = cmp.Or(base.ThemeOverridesJSON, doc.ThemeOverridesJSON)
	}

	version, err := r.TemplateVersion(ctx, doc.TemplateID, doc.TemplateVersion)
	if errors.Is(err, domain.ErrNotFound) && req.TemplateVersion != 0 {
		return none, missingDocument("template_version", fmt.Sprintf("version %d not found", req.TemplateVersion), err)
	}
	if err != nil {
		return none, brokenInstall("reading the template version", err)
	}
	template, err := r.TemplateByID(ctx, doc.TemplateID)
	if err != nil {
		return none, brokenInstall("reading the document's template", err)
	}
	source, err := r.TemplateSource(ctx, version.SourceHash)
	if err != nil {
		return none, brokenInstall("reading the template source", err)
	}

	profile, err := loadDraftProfile(ctx, r, userID, req.Content)
	if err != nil {
		return none, err
	}
	resolved, _, err := domain.ResolveBrowserDraft(profile, req.Content, baseContent,
		domain.ContentDocument{Title: req.Title, Company: req.Company, Role: req.Role})
	if err != nil {
		return none, err
	}
	// Export reads content back from its stored form, so the preview renders that form too.
	stored, err := resolved.CanonicalJSON()
	if err != nil {
		return none, err
	}
	var content domain.ResumeContent
	if err := json.Unmarshal(stored, &content); err != nil {
		return none, fmt.Errorf("decoding the resolved content: %w", err)
	}

	if req.ThemeOverrides != nil {
		doc.ThemeOverridesJSON = *req.ThemeOverrides
	}
	// Without a change to the look, a save from a revision keeps its frozen theme.
	var theme string
	if req.DocumentID != "" && req.ThemeOverrides == nil && req.TemplateVersion == 0 {
		theme = base.ThemeSnapshotJSON
		err = domain.ValidateThemeFonts(theme, fonts, nil)
	} else {
		doc.ThemeOverridesJSON = cmp.Or(doc.ThemeOverridesJSON, "{}")
		theme, err = domain.MergeThemeWithFonts(version.DefaultThemeJSON, doc.ThemeOverridesJSON, fonts, req.ThemeOverrides != nil)
	}
	if err != nil {
		return none, err
	}
	return previewSource{
		content: content, theme: theme, defaultTheme: version.DefaultThemeJSON, source: source,
		template: documentHead(doc, template).Template,
	}, nil
}

// brokenInstall wraps a failed read of a row that must exist. A missing one is an internal error,
// so its cause is not wrapped into a 404; any other cause keeps its identity.
func brokenInstall(doing string, err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("%s: %v", doing, err)
	}
	return fmt.Errorf("%s: %w", doing, err)
}
