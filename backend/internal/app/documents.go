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
	return a.saveDocument(ctx, auth, documentSave{
		Tool: domain.SaveResumeTool, Noun: "resume", Kind: domain.DocumentResume,
		BuiltinKey: domain.BuiltinResumeKey, SchemaVersion: domain.ContentSchemaVersion,
		DocumentWrite: req.DocumentWrite,
		Freeze: func(ctx context.Context, tx domain.Tx, userID string, doc domain.Document) (string, string, error) {
			return freezeResumeContent(ctx, tx, userID, req.Content, doc)
		},
	})
}

// documentSave is one MCP document write (save_resume or save_cover_letter) run through the shared
// check order. Freeze turns the tool's selection into the revision's canonical content and its
// source profile revision ("" when none).
type documentSave struct {
	Tool          string
	Noun          string
	Kind          domain.DocumentKind
	BuiltinKey    string
	SchemaVersion int
	domain.DocumentWrite
	Freeze func(ctx context.Context, tx domain.Tx, userID string, doc domain.Document) (contentJSON, sourceRevision string, err error)
}

// saveDocument runs the steps shared by the MCP document write tools from step 6 of their check
// order: the font list read, the transaction around the token re-check, idempotency, target
// resolution, metadata merge, theme merge, content freeze, revision and head writes and the result
// encoding. Steps 2 to 5 (rate limit, schema version, keys and values) run in the tool's parser.
func (a *App) saveDocument(ctx context.Context, auth AuthToken, s documentSave) ([]byte, error) {
	// Read before the transaction, which must not wait on a subprocess. A failure is reported only
	// if the key is new, so a replay does not depend on the renderer.
	fonts, fontsErr := a.fontFamilies(ctx)
	var response []byte
	err := a.store.InTx(ctx, func(tx domain.Tx) error {
		now := a.now().UTC()
		token, err := a.verifyWriter(ctx, tx, auth, domain.ScopeDocumentsWrite, now)
		if err != nil {
			return err
		}
		record := domain.IdempotencyRecord{
			APITokenID: token.ID, Key: s.IdempotencyKey, Tool: s.Tool, RequestHash: s.RequestHash,
		}
		response, err = a.keyedWrite(ctx, tx, record, now, func() ([]byte, error) {
			if fontsErr != nil {
				return nil, fontsErr
			}
			doc, outcome, err := documentTarget(ctx, tx, token.UserID, s)
			if err != nil {
				return nil, err
			}
			// An omitted field keeps the head's value, which is "" ({} for theme overrides) on a new document.
			replace(&doc.Title, s.Title)
			replace(&doc.Company, s.Company)
			replace(&doc.Role, s.Role)
			replace(&doc.JDText, s.JDText)
			replace(&doc.ThemeOverridesJSON, s.ThemeOverrides)
			doc.Version++
			doc.UpdatedAt = now.Truncate(time.Millisecond)

			// Validate the merged theme's fonts before storing anything.
			theme, err := themeSnapshot(ctx, tx, doc, fonts, s.ThemeOverrides != nil)
			if err != nil {
				return nil, err
			}
			contentJSON, sourceRevision, err := s.Freeze(ctx, tx, token.UserID, doc)
			if err != nil {
				return nil, err
			}
			template, err := tx.TemplateByID(ctx, doc.TemplateID)
			if err != nil {
				return nil, fmt.Errorf("reading the document's template: %v", err)
			}
			revision := domain.DocumentRevision{
				ID: domain.NewID(), DocumentID: doc.ID, Version: doc.Version,
				ContentJSON: contentJSON, ContentSchemaVersion: s.SchemaVersion,
				TemplateID: doc.TemplateID, TemplateVersion: doc.TemplateVersion, ThemeSnapshotJSON: theme,
				SourceProfileRevisionID: sourceRevision, CreatedBy: domain.CreatedByAgent,
				APITokenID: token.ID, CreatedAt: doc.UpdatedAt,
				ThemeOverridesJSON: doc.ThemeOverridesJSON,
			}
			write := tx.CreateDocument
			if outcome == domain.OutcomeAppended {
				write = tx.UpdateDocument
			}
			if err := write(ctx, doc); err != nil {
				return nil, err
			}
			if err := tx.CreateDocumentRevision(ctx, revision); err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(saveResult(outcome, doc, revision, template, token))
			if err != nil {
				return nil, fmt.Errorf("encoding the result: %w", err)
			}
			return encoded, nil
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("saving %s: %w", s.Noun, err)
	}
	return response, nil
}

// freezeResumeContent resolves the selection against the live profile and freezes it with the
// document's metadata. The source profile revision is the latest one at this moment, or "" if none.
func freezeResumeContent(ctx context.Context, tx domain.Tx, userID string, selection domain.ResumeSelection, doc domain.Document) (string, string, error) {
	profile, err := loadProfile(ctx, tx, userID)
	if err != nil {
		return "", "", err
	}
	content, err := domain.FreezeResume(profile, selection, domain.ContentDocument{Title: doc.Title, Company: doc.Company, Role: doc.Role})
	if err != nil {
		return "", "", err
	}
	contentJSON, err := content.CanonicalJSON()
	if err != nil {
		return "", "", err
	}
	sourceRevision := ""
	switch latest, err := tx.LatestProfileRevision(ctx, userID); {
	case err == nil:
		sourceRevision = latest.ID
	case !errors.Is(err, domain.ErrNotFound):
		return "", "", fmt.Errorf("reading the latest profile revision: %w", err)
	}
	return string(contentJSON), sourceRevision, nil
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

// documentTarget returns the head the new revision goes on, at the version it has now (0 when new).
func documentTarget(ctx context.Context, tx domain.Tx, userID string, s documentSave) (domain.Document, domain.SaveOutcome, error) {
	fresh := domain.Document{ID: domain.NewID(), UserID: userID, Kind: s.Kind, ThemeOverridesJSON: "{}"}
	switch {
	case s.DocumentID != "":
		doc, err := ownedDocument(ctx, tx, userID, s.Kind, s.Noun, "document_id", s.DocumentID)
		if err != nil {
			return domain.Document{}, "", err
		}
		if doc.Version != s.ExpectedVersion {
			return domain.Document{}, "", staleDocument(doc.Version)
		}
		return doc, domain.OutcomeAppended, nil
	case s.BaseDocumentID != "":
		base, err := ownedDocument(ctx, tx, userID, s.Kind, s.Noun, "base_document_id", s.BaseDocumentID)
		if err != nil {
			return domain.Document{}, "", err
		}
		fresh.TemplateID, fresh.TemplateVersion = base.TemplateID, base.TemplateVersion
		fresh.ThemeOverridesJSON = base.ThemeOverridesJSON
		return fresh, domain.OutcomeCopied, nil
	default:
		var err error
		if fresh.TemplateID, fresh.TemplateVersion, err = builtinTemplate(ctx, tx, s.BuiltinKey, s.Noun); err != nil {
			return domain.Document{}, "", err
		}
		return fresh, domain.OutcomeCreated, nil
	}
}

// builtinTemplate is the template and latest version a new document of a kind starts on. A missing
// row is a broken install, so its cause is not wrapped into a 404.
func builtinTemplate(ctx context.Context, r domain.Reader, key, noun string) (string, int, error) {
	template, err := r.TemplateByBuiltinKey(ctx, key)
	if err != nil {
		return "", 0, fmt.Errorf("reading the built-in %s template: %v", noun, err)
	}
	latest, err := r.LatestTemplateVersion(ctx, template.ID)
	if err != nil {
		return "", 0, fmt.Errorf("reading the built-in %s template version: %v", noun, err)
	}
	return template.ID, latest.Version, nil
}

// fontFamilies names the families a theme may use.
func (a *App) fontFamilies(ctx context.Context) ([]string, error) {
	fonts, err := a.ListFonts(ctx)
	if err != nil {
		return nil, err
	}
	families := make([]string, len(fonts))
	for i, font := range fonts {
		families[i] = font.Family
	}
	return families, nil
}

// themeSnapshot is the default theme of the document's template version with its overrides applied.
// suppliedOverrides says the overrides came with this request.
func themeSnapshot(ctx context.Context, r domain.Reader, doc domain.Document, availableFonts []string, suppliedOverrides bool) (string, error) {
	version, err := r.TemplateVersion(ctx, doc.TemplateID, doc.TemplateVersion)
	if err != nil {
		return "", fmt.Errorf("reading the document's template version: %v", err)
	}
	theme, err := domain.MergeThemeWithFonts(version.DefaultThemeJSON, doc.ThemeOverridesJSON, availableFonts, suppliedOverrides)
	if err != nil {
		return "", fmt.Errorf("merging the theme: %w", err)
	}
	return theme, nil
}

// staleDocument refuses a write made against an older head than the stored one.
func staleDocument(version int) error {
	return fmt.Errorf("document is at version %d: %w %w", version, domain.ErrConflict, &domain.Error{
		Code:    "conflict",
		Message: "The document changed since you loaded it",
		Details: []domain.Detail{{Field: "expected_version", Message: "document changed since you loaded it"}},
	})
}

func replace(field, value *string) {
	if value != nil {
		*field = *value
	}
}

// ownedDocument reads one of the member's documents of kind. Unknown and foreign IDs read the same.
func ownedDocument(ctx context.Context, r domain.Reader, userID string, kind domain.DocumentKind, noun, field, id string) (domain.Document, error) {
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
	if doc.Kind != kind {
		return domain.Document{}, domain.InvalidField(field, nil, "is not a %s", noun)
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
