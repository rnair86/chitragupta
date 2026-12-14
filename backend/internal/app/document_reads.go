package app

import (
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

// GetDocument returns one of the member's documents with a revision's frozen content and every
// revision's metadata, all from one snapshot. version 0 is the latest.
func (a *App) GetDocument(ctx context.Context, userID, documentID string, version int) (domain.DocumentView, error) {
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
		if err := checkContentVersion(revision); err != nil {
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
		return nil
	})
	if err != nil {
		return domain.DocumentView{}, fmt.Errorf("reading document: %w", err)
	}
	return view, nil
}

// checkContentVersion holds stored content to its revision row (resume-content.v1 section 3). A
// disagreement is a fault of the data, so the error carries no code.
func checkContentVersion(revision domain.DocumentRevision) error {
	// A map, because a struct field would also match a key that differs only in case.
	var content map[string]json.RawMessage
	if err := json.Unmarshal([]byte(revision.ContentJSON), &content); err != nil {
		return fmt.Errorf("reading stored content: %w", err)
	}
	if string(content["content_schema_version"]) != strconv.Itoa(revision.ContentSchemaVersion) {
		// The stored value is left out: this error is logged.
		return fmt.Errorf("stored content does not have its revision's schema version %d",
			revision.ContentSchemaVersion)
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
