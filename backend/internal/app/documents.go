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

// SaveResume runs steps 2 to 9 of save_resume.v1 section 2.7 and returns the compact JSON of the
// result. A replayed idempotency key returns the bytes stored by the original call.
func (a *App) SaveResume(ctx context.Context, auth AuthToken, args []byte) ([]byte, error) {
	if err := a.allowWrite(auth.User.ID); err != nil {
		return nil, err
	}
	req, err := domain.ParseSaveResume(args)
	if err != nil {
		return nil, err
	}

	var response []byte
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		now := a.now().UTC()
		token, err := a.verifyWriter(ctx, tx, auth, domain.ScopeDocumentsWrite, now)
		if err != nil {
			return err
		}
		if req.IdempotencyKey != "" {
			replay, err := a.replayed(ctx, tx, token.ID, req.IdempotencyKey, domain.SaveResumeTool, req.RequestHash, now)
			if err != nil || replay != nil {
				response = replay
				return err
			}
		}
		result, err := a.appendResume(ctx, tx, token, req, now)
		if err != nil {
			return err
		}
		if response, err = json.Marshal(result); err != nil {
			return fmt.Errorf("encoding the result: %w", err)
		}
		if req.IdempotencyKey == "" {
			return nil
		}
		return tx.SaveIdempotencyRecord(ctx, domain.IdempotencyRecord{
			APITokenID: token.ID, Key: req.IdempotencyKey, Tool: domain.SaveResumeTool,
			RequestHash: req.RequestHash, Response: response, CreatedAt: recordedTime(now),
		})
	})
	if err != nil {
		return nil, fmt.Errorf("saving resume: %w", err)
	}
	return response, nil
}

// allowWrite takes one call from the member's WRITE_RATE allowance, which every MCP write shares.
func (a *App) allowWrite(userID string) error {
	ok, retryAfter := a.writeThrottle.Allow(userID)
	if ok {
		return nil
	}
	return &domain.Error{
		Code:    "rate_limited",
		Message: "Too many requests. Try again shortly",
		Details: []domain.Detail{{RetryAfterS: &retryAfter}},
	}
}

// verifyWriter re-checks the token inside the write transaction, so a revocation or a disabled
// owner serialized ahead of this write is observed.
func (a *App) verifyWriter(ctx context.Context, tx domain.Tx, auth AuthToken, scope domain.TokenScope, now time.Time) (domain.APIToken, error) {
	token, _, err := a.verifyAPIToken(ctx, tx, auth.Token.TokenHash, now)
	if errors.Is(err, domain.ErrUnauthorized) || (err == nil && !domain.HasScope(token.Scopes, scope)) {
		return domain.APIToken{}, fmt.Errorf("token may no longer write: %w", domain.ErrForbidden)
	}
	return token, err
}

// appendResume resolves the target and the selection, freezes the content and writes one revision
// with its head.
func (a *App) appendResume(ctx context.Context, tx domain.Tx, token domain.APIToken, req domain.SaveResumeRequest, now time.Time) (domain.SaveResumeResult, error) {
	var none domain.SaveResumeResult
	doc, outcome, err := resumeTarget(ctx, tx, token.UserID, req)
	if err != nil {
		return none, err
	}
	// An omitted field keeps the head's value, which is "" on a new document.
	replace(&doc.Title, req.Title)
	replace(&doc.Company, req.Company)
	replace(&doc.Role, req.Role)
	replace(&doc.JDText, req.JDText)
	doc.Version++
	doc.UpdatedAt = now.Truncate(time.Millisecond)

	profile, err := loadProfile(ctx, tx, token.UserID)
	if err != nil {
		return none, err
	}
	content, err := domain.FreezeResume(profile, req.Content, domain.ContentDocument{Title: doc.Title, Company: doc.Company, Role: doc.Role})
	if err != nil {
		return none, err
	}
	contentJSON, err := content.CanonicalJSON()
	if err != nil {
		return none, err
	}
	sourceRevision := ""
	switch latest, err := tx.LatestProfileRevision(ctx, token.UserID); {
	case err == nil:
		sourceRevision = latest.ID
	case !errors.Is(err, domain.ErrNotFound):
		return none, fmt.Errorf("reading the latest profile revision: %w", err)
	}

	template, err := tx.TemplateByID(ctx, doc.TemplateID)
	if err != nil {
		return none, fmt.Errorf("reading the document's template: %v", err)
	}
	version, err := tx.TemplateVersion(ctx, doc.TemplateID, doc.TemplateVersion)
	if err != nil {
		return none, fmt.Errorf("reading the document's template version: %v", err)
	}
	theme, err := domain.MergeTheme(version.DefaultThemeJSON, doc.ThemeOverridesJSON)
	if err != nil {
		return none, fmt.Errorf("merging the theme: %v", err)
	}

	revision := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: doc.ID, Version: doc.Version,
		ContentJSON: string(contentJSON), ContentSchemaVersion: domain.ContentSchemaVersion,
		TemplateID: doc.TemplateID, TemplateVersion: doc.TemplateVersion, ThemeSnapshotJSON: theme,
		SourceProfileRevisionID: sourceRevision, CreatedBy: domain.CreatedByAgent,
		APITokenID: token.ID, CreatedAt: doc.UpdatedAt,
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

// resumeTarget returns the head the new revision goes on, at the version it has now (0 when new).
func resumeTarget(ctx context.Context, tx domain.Tx, userID string, req domain.SaveResumeRequest) (domain.Document, domain.SaveOutcome, error) {
	fresh := domain.Document{ID: domain.NewID(), UserID: userID, Kind: domain.DocumentResume, ThemeOverridesJSON: "{}"}
	switch {
	case req.DocumentID != "":
		doc, err := ownedResume(ctx, tx, userID, "document_id", req.DocumentID)
		if err != nil {
			return domain.Document{}, "", err
		}
		if doc.Version != req.ExpectedVersion {
			return domain.Document{}, "", fmt.Errorf("document is at version %d: %w %w", doc.Version, domain.ErrConflict, &domain.Error{
				Code:    "conflict",
				Message: "The document changed since you loaded it",
				Details: []domain.Detail{{Field: "expected_version", Message: "document changed since you loaded it"}},
			})
		}
		return doc, domain.OutcomeAppended, nil
	case req.BaseDocumentID != "":
		base, err := ownedResume(ctx, tx, userID, "base_document_id", req.BaseDocumentID)
		if err != nil {
			return domain.Document{}, "", err
		}
		fresh.TemplateID, fresh.TemplateVersion = base.TemplateID, base.TemplateVersion
		fresh.ThemeOverridesJSON = base.ThemeOverridesJSON
		return fresh, domain.OutcomeCopied, nil
	default:
		template, err := tx.TemplateByBuiltinKey(ctx, domain.BuiltinResumeKey)
		if err != nil {
			return domain.Document{}, "", fmt.Errorf("reading the built-in resume template: %v", err)
		}
		latest, err := tx.LatestTemplateVersion(ctx, template.ID)
		if err != nil {
			return domain.Document{}, "", fmt.Errorf("reading the built-in resume template version: %v", err)
		}
		fresh.TemplateID, fresh.TemplateVersion = template.ID, latest.Version
		return fresh, domain.OutcomeCreated, nil
	}
}

func replace(field, value *string) {
	if value != nil {
		*field = *value
	}
}

// ownedResume reads one of the member's resumes. Unknown and foreign IDs read the same.
func ownedResume(ctx context.Context, tx domain.Tx, userID, field, id string) (domain.Document, error) {
	doc, err := tx.DocumentByID(ctx, userID, strings.ToLower(id))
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
	if doc.Kind != domain.DocumentResume {
		return domain.Document{}, domain.InvalidField(field, nil, "is not a resume")
	}
	return doc, nil
}

func saveResult(outcome domain.SaveOutcome, doc domain.Document, rev domain.DocumentRevision, template domain.Template, token domain.APIToken) domain.SaveResumeResult {
	rev.APITokenName = token.Name
	return domain.SaveResumeResult{Outcome: outcome, Document: documentHead(doc, template), Revision: revisionMeta(rev)}
}

func documentHead(doc domain.Document, template domain.Template) domain.DocumentHead {
	return domain.DocumentHead{
		ID: doc.ID, Kind: doc.Kind, Title: doc.Title, Company: doc.Company, Role: doc.Role,
		Template: domain.TemplateRef{ID: template.ID, BuiltinKey: nullable(template.BuiltinKey), Name: template.Name, Version: doc.TemplateVersion},
		Version:  doc.Version, UpdatedAt: doc.UpdatedAt.Format(time.RFC3339),
	}
}

func revisionMeta(rev domain.DocumentRevision) domain.RevisionMeta {
	return domain.RevisionMeta{
		ID: rev.ID, Version: rev.Version, ContentSchemaVersion: rev.ContentSchemaVersion,
		Template:                domain.RevisionTemplateRef{ID: rev.TemplateID, Version: rev.TemplateVersion},
		SourceProfileRevisionID: nullable(rev.SourceProfileRevisionID), CreatedBy: rev.CreatedBy,
		APITokenID: nullable(rev.APITokenID), APITokenName: nullable(rev.APITokenName),
		CreatedAt: rev.CreatedAt.Format(time.RFC3339),
	}
}

// nullable returns nil for "", which the contract writes as null.
func nullable(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
