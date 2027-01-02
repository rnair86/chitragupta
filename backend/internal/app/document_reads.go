package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// ListDocuments returns the member's document heads, newest first.
func (a *App) ListDocuments(ctx context.Context, userID string) (domain.DocumentList, error) {
	list := domain.DocumentList{Documents: []domain.DocumentHead{}}
	err := a.store.View(ctx, func(r domain.Reader) error {
		documents, err := r.ListDocuments(ctx, userID)
		if err != nil {
			return err
		}
		templates := map[string]domain.Template{}
		for _, doc := range documents {
			template, ok := templates[doc.TemplateID]
			if !ok {
				if template, err = documentTemplate(ctx, r, doc); err != nil {
					return err
				}
				templates[doc.TemplateID] = template
			}
			list.Documents = append(list.Documents, documentHead(doc, template))
		}
		return nil
	})
	if err != nil {
		return domain.DocumentList{}, fmt.Errorf("listing documents: %w", err)
	}
	return list, nil
}

// ListDocumentsWithLatest is ListDocuments with each template's latest version.
func (a *App) ListDocumentsWithLatest(ctx context.Context, userID string) (domain.DocumentListWithLatest, error) {
	list := domain.DocumentListWithLatest{Documents: []domain.DocumentHeadWithLatest{}}
	err := a.store.View(ctx, func(r domain.Reader) error {
		documents, err := r.ListDocuments(ctx, userID)
		if err != nil {
			return err
		}
		templates := map[string]domain.Template{}
		latest := map[string]int{}
		for _, doc := range documents {
			template, ok := templates[doc.TemplateID]
			if !ok {
				if template, err = documentTemplate(ctx, r, doc); err != nil {
					return err
				}
				templates[doc.TemplateID] = template
				if latest[doc.TemplateID], err = latestTemplateVersion(ctx, r, doc.TemplateID); err != nil {
					return err
				}
			}
			list.Documents = append(list.Documents, headWithLatest(documentHead(doc, template), latest[doc.TemplateID]))
		}
		return nil
	})
	if err != nil {
		return domain.DocumentListWithLatest{}, fmt.Errorf("listing documents: %w", err)
	}
	return list, nil
}

// GetDocument returns one of the member's documents with a revision's frozen content and every
// revision's metadata, all from one snapshot. version 0 is the latest.
func (a *App) GetDocument(ctx context.Context, userID, documentID string, version int) (domain.DocumentView, error) {
	return a.readDocument(ctx, userID, documentID, version, nil)
}

// GetDocumentWithTheme is GetDocument with the REST-only fields of rest-routes.md section 11.3.
func (a *App) GetDocumentWithTheme(ctx context.Context, userID, documentID string, version int) (domain.DocumentViewWithTheme, error) {
	var out domain.DocumentViewWithTheme
	var pdf *domain.Artifact
	var latest int
	view, err := a.readDocument(ctx, userID, documentID, version,
		func(r domain.Reader, doc domain.Document, revision domain.DocumentRevision) error {
			var err error
			if latest, err = latestTemplateVersion(ctx, r, doc.TemplateID); err != nil {
				return err
			}
			defaults, err := r.TemplateVersion(ctx, revision.TemplateID, revision.TemplateVersion)
			if err != nil {
				return fmt.Errorf("reading the revision's template version: %v", err)
			}
			switch meta, err := r.ArtifactMetaByRevision(ctx, revision.ID, domain.FormatPDF); {
			case err == nil:
				pdf = &meta
			case !errors.Is(err, domain.ErrNotFound):
				return fmt.Errorf("reading the stored PDF: %w", err)
			}
			head := cmp.Or(doc.ThemeOverridesJSON, "{}")
			out.Document.ThemeOverrides = json.RawMessage(head)
			out.Revision.ThemeOverrides = json.RawMessage(cmp.Or(revision.ThemeOverridesJSON, head))
			out.Revision.TemplateDefaultTheme = json.RawMessage(defaults.DefaultThemeJSON)
			return nil
		})
	if err != nil {
		return domain.DocumentViewWithTheme{}, err
	}
	out.Document.DocumentHeadWithLatest = headWithLatest(view.Document.DocumentHead, latest)
	out.Document.JDText = view.Document.JDText
	out.Revision.RevisionDetail = view.Revision
	out.Revisions = view.Revisions
	// Outside the snapshot, because reading the toolchain may run Typst.
	out.Revision.ToolchainStale = pdf != nil && a.toolchainDiffers(ctx, *pdf)
	return out, nil
}

// toolchainDiffers reports whether a PDF was rendered by another toolchain. Without a working one
// there is nothing to compare, and reading a document must not fail for that.
func (a *App) toolchainDiffers(ctx context.Context, pdf domain.Artifact) bool {
	if a.renderer == nil {
		return false
	}
	current, err := a.renderer.Toolchain(ctx)
	return err == nil && (pdf.TypstVersion != current.TypstVersion || pdf.FontFingerprint != current.FontFingerprint)
}

func headWithLatest(head domain.DocumentHead, latest int) domain.DocumentHeadWithLatest {
	return domain.DocumentHeadWithLatest{
		DocumentHead: head,
		Template:     domain.TemplateRefWithLatest{TemplateRef: head.Template, LatestVersion: latest},
	}
}

// latestTemplateVersion is a server fault if missing, so the sentinel is not passed on.
func latestTemplateVersion(ctx context.Context, r domain.Reader, templateID string) (int, error) {
	latest, err := r.LatestTemplateVersion(ctx, templateID)
	if err != nil {
		return 0, fmt.Errorf("reading the latest template version: %v", err)
	}
	return latest.Version, nil
}

// readDocument is GetDocument. extra, if set, reads more from the same snapshot.
func (a *App) readDocument(ctx context.Context, userID, documentID string, version int,
	extra func(domain.Reader, domain.Document, domain.DocumentRevision) error,
) (domain.DocumentView, error) {
	var view domain.DocumentView
	err := a.store.View(ctx, func(r domain.Reader) error {
		doc, err := r.DocumentByID(ctx, userID, strings.ToLower(documentID))
		if errors.Is(err, domain.ErrNotFound) {
			return missingDocument("document_id", documentID+" not found", err)
		}
		if err != nil {
			return err
		}
		if version == 0 {
			version = doc.Version
		}
		revision, err := r.DocumentRevision(ctx, userID, doc.ID, version)
		if errors.Is(err, domain.ErrNotFound) {
			return missingDocument("version", fmt.Sprintf("version %d not found", version), err)
		}
		if err != nil {
			return err
		}
		if _, err := decodeStoredContent(doc.Kind, revision); err != nil {
			return err
		}
		revisions, err := r.ListDocumentRevisions(ctx, userID, doc.ID)
		if err != nil {
			return err
		}
		template, err := documentTemplate(ctx, r, doc)
		if err != nil {
			return err
		}
		view.Document = domain.DocumentDetail{DocumentHead: documentHead(doc, template), JDText: doc.JDText}
		view.Revision = domain.RevisionDetail{
			RevisionMeta: revisionMeta(revision),
			Content:      json.RawMessage(revision.ContentJSON),
			Theme:        json.RawMessage(revision.ThemeSnapshotJSON),
		}
		for _, rev := range revisions {
			view.Revisions = append(view.Revisions, revisionMeta(rev))
		}
		if extra != nil {
			return extra(r, doc, revision)
		}
		return nil
	})
	if err != nil {
		return domain.DocumentView{}, fmt.Errorf("reading document: %w", err)
	}
	return view, nil
}

// decodedContent is a revision's frozen content decoded by the document's kind.
type decodedContent struct {
	resume      *domain.ResumeContent
	coverLetter *domain.CoverLetterContent
}

// decodeStoredContent holds stored content to its revision row and decodes it by the document's
// kind (cover-letter-content.v1 section 4). Any disagreement is a fault of the data, so it is
// internal_error and never repeats stored content.
func decodeStoredContent(kind domain.DocumentKind, revision domain.DocumentRevision) (decodedContent, error) {
	switch kind {
	case domain.DocumentResume:
		if revision.ContentSchemaVersion != domain.ContentSchemaVersion {
			return decodedContent{}, exportInternalError("unsupported resume content schema version")
		}
		if err := checkContentVersion(revision); err != nil {
			return decodedContent{}, err
		}
		var content domain.ResumeContent
		if err := json.Unmarshal([]byte(revision.ContentJSON), &content); err != nil {
			return decodedContent{}, exportInternalError("reading stored resume content")
		}
		return decodedContent{resume: &content}, nil
	case domain.DocumentCoverLetter:
		content, err := domain.DecodeCoverLetterContent([]byte(revision.ContentJSON), revision.ContentSchemaVersion)
		if err != nil {
			return decodedContent{}, err
		}
		return decodedContent{coverLetter: &content}, nil
	default:
		return decodedContent{}, exportInternalError("unsupported document kind")
	}
}

// checkContentVersion holds stored content to its revision row (resume-content.v1 section 3). A
// disagreement is a fault of the data, so the error carries internal_error.
func checkContentVersion(revision domain.DocumentRevision) error {
	// A map, because a struct field would also match a key that differs only in case.
	var content map[string]json.RawMessage
	if err := json.Unmarshal([]byte(revision.ContentJSON), &content); err != nil {
		return exportInternalError("reading stored content")
	}
	if string(content["content_schema_version"]) != strconv.Itoa(revision.ContentSchemaVersion) {
		// The stored value is left out: this error is logged.
		return exportInternalError(fmt.Sprintf("stored content does not have its revision's schema version %d",
			revision.ContentSchemaVersion))
	}
	return nil
}

// documentTemplate reads the template a head is on. A missing one is a fault, not the caller's
// not_found, so the sentinel is not passed on.
func documentTemplate(ctx context.Context, r domain.Reader, doc domain.Document) (domain.Template, error) {
	template, err := r.TemplateByID(ctx, doc.TemplateID)
	if err != nil {
		return domain.Template{}, fmt.Errorf("reading the document's template: %v", err)
	}
	return template, nil
}

func missingDocument(field, message string, err error) error {
	return fmt.Errorf("reading the document: %w %w", err, &domain.Error{
		Code:    "not_found",
		Message: "Some IDs were not found",
		Details: []domain.Detail{{Field: field, Message: message}},
	})
}
