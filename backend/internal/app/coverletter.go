package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// SaveCoverLetter runs steps 2 to 9 of save_cover_letter.v1 section 2.3 and returns the compact JSON
// of the result. A replayed idempotency key returns the bytes stored by the original call.
func (a *App) SaveCoverLetter(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	if err := a.allowWrite(auth.User.ID); err != nil {
		return nil, err
	}
	req, err := domain.ParseSaveCoverLetter(args)
	if err != nil {
		return nil, err
	}

	// Read before the transaction, which must not wait on a subprocess. A failure is reported only
	// if the key is new, so a replay does not depend on the renderer.
	fonts, fontsErr := a.fontFamilies(ctx)
	var response []byte
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		now := a.now().UTC()
		token, err := a.verifyWriter(ctx, tx, auth, domain.ScopeDocumentsWrite, now)
		if err != nil {
			return err
		}
		record := domain.IdempotencyRecord{
			APITokenID: token.ID, Key: req.IdempotencyKey, Tool: domain.SaveCoverLetterTool, RequestHash: req.RequestHash,
		}
		response, err = a.keyedWrite(ctx, tx, record, now, func() ([]byte, error) {
			if fontsErr != nil {
				return nil, fontsErr
			}
			result, err := a.appendCoverLetter(ctx, tx, token, req, fonts, now)
			if err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(result)
			if err != nil {
				return nil, fmt.Errorf("encoding the result: %w", err)
			}
			return encoded, nil
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("saving cover letter: %w", err)
	}
	return response, nil
}

// appendCoverLetter resolves the target, freezes the parsed content with the head's metadata and
// writes one revision with its head.
func (a *App) appendCoverLetter(ctx context.Context, tx domain.Tx, token domain.APIToken, req domain.SaveCoverLetterRequest, fonts []string, now time.Time) (domain.SaveResumeResult, error) {
	var none domain.SaveResumeResult
	doc, outcome, err := coverLetterTarget(ctx, tx, token.UserID, req)
	if err != nil {
		return none, err
	}
	// An omitted field keeps the head's value, which is "" ({} for theme overrides) on a new document.
	replace(&doc.Title, req.Title)
	replace(&doc.Company, req.Company)
	replace(&doc.Role, req.Role)
	replace(&doc.JDText, req.JDText)
	replace(&doc.ThemeOverridesJSON, req.ThemeOverrides)
	doc.Version++
	doc.UpdatedAt = now.Truncate(time.Millisecond)

	// Step 8: validate merged theme fonts before storing anything.
	theme, err := themeSnapshot(ctx, tx, doc, fonts, req.ThemeOverrides != nil)
	if err != nil {
		return none, err
	}

	content := req.Content
	content.Document = domain.ContentDocument{Title: doc.Title, Company: doc.Company, Role: doc.Role}
	contentJSON, err := domain.EncodeCoverLetterContent(content)
	if err != nil {
		return none, err
	}

	template, err := tx.TemplateByID(ctx, doc.TemplateID)
	if err != nil {
		return none, fmt.Errorf("reading the document's template: %v", err)
	}

	revision := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: doc.ID, Version: doc.Version,
		ContentJSON: contentJSON, ContentSchemaVersion: domain.CoverLetterSchemaVersion,
		TemplateID: doc.TemplateID, TemplateVersion: doc.TemplateVersion, ThemeSnapshotJSON: theme,
		SourceProfileRevisionID: "", CreatedBy: domain.CreatedByAgent,
		APITokenID: token.ID, CreatedAt: doc.UpdatedAt,
		ThemeOverridesJSON: doc.ThemeOverridesJSON,
	}
	write := tx.CreateDocument
	if outcome == domain.OutcomeAppended {
		write = tx.UpdateDocument
	}
	if err := write(ctx, doc); err != nil {
		return none, err
	}
	if err := tx.CreateDocumentRevision(ctx, revision); err != nil {
		return none, err
	}
	return saveResult(outcome, doc, revision, template, token), nil
}

// coverLetterTarget returns the head the new revision goes on, at the version it has now (0 when new).
func coverLetterTarget(ctx context.Context, tx domain.Tx, userID string, req domain.SaveCoverLetterRequest) (domain.Document, domain.SaveOutcome, error) {
	fresh := domain.Document{ID: domain.NewID(), UserID: userID, Kind: domain.DocumentCoverLetter, ThemeOverridesJSON: "{}"}
	switch {
	case req.DocumentID != "":
		doc, err := ownedCoverLetter(ctx, tx, userID, "document_id", req.DocumentID)
		if err != nil {
			return domain.Document{}, "", err
		}
		if doc.Version != req.ExpectedVersion {
			return domain.Document{}, "", staleDocument(doc.Version)
		}
		return doc, domain.OutcomeAppended, nil
	case req.BaseDocumentID != "":
		base, err := ownedCoverLetter(ctx, tx, userID, "base_document_id", req.BaseDocumentID)
		if err != nil {
			return domain.Document{}, "", err
		}
		fresh.TemplateID, fresh.TemplateVersion = base.TemplateID, base.TemplateVersion
		fresh.ThemeOverridesJSON = base.ThemeOverridesJSON
		return fresh, domain.OutcomeCopied, nil
	default:
		var err error
		if fresh.TemplateID, fresh.TemplateVersion, err = builtinCoverLetterTemplate(ctx, tx); err != nil {
			return domain.Document{}, "", err
		}
		return fresh, domain.OutcomeCreated, nil
	}
}

// builtinCoverLetterTemplate is the template and latest version a new cover letter starts on. A
// missing row is a broken install, so its cause is not wrapped into a 404.
func builtinCoverLetterTemplate(ctx context.Context, r domain.Reader) (string, int, error) {
	template, err := r.TemplateByBuiltinKey(ctx, domain.BuiltinCoverLetterKey)
	if err != nil {
		return "", 0, fmt.Errorf("reading the built-in cover letter template: %v", err)
	}
	latest, err := r.LatestTemplateVersion(ctx, template.ID)
	if err != nil {
		return "", 0, fmt.Errorf("reading the built-in cover letter template version: %v", err)
	}
	return template.ID, latest.Version, nil
}

// ownedCoverLetter reads one of the member's cover letters. Unknown and foreign IDs read the same.
func ownedCoverLetter(ctx context.Context, r domain.Reader, userID, field, id string) (domain.Document, error) {
	doc, err := r.DocumentByID(ctx, userID, strings.ToLower(id))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Document{}, fmt.Errorf("reading the target document: %w %w", err, &domain.Error{
			Code:    "not_found",
			Message: "Some IDs were not found",
			Details: []domain.Detail{{Field: field, Message: id + " not found"}},
		})
	}
	if err != nil {
		return domain.Document{}, fmt.Errorf("reading the target document: %w", err)
	}
	if doc.Kind != domain.DocumentCoverLetter {
		return domain.Document{}, domain.InvalidField(field, nil, "is not a cover letter")
	}
	return doc, nil
}
