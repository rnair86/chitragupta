package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// CreateBrowserResume saves a new resume from the browser editor (rest-routes.md section 10.5).
// Browser saves do not spend WRITE_RATE and keep their retry key on the revision.
func (a *App) CreateBrowserResume(ctx context.Context, session domain.Session, body []byte) (domain.SaveResumeResult, error) {
	return a.saveBrowserResume(ctx, session, domain.BrowserCreate, "", body)
}

// CopyBrowserResume saves a new resume that starts from a revision of documentID.
func (a *App) CopyBrowserResume(ctx context.Context, session domain.Session, documentID string, body []byte) (domain.SaveResumeResult, error) {
	return a.saveBrowserResume(ctx, session, domain.BrowserCopy, documentID, body)
}

// AppendBrowserResume appends the next revision of documentID.
func (a *App) AppendBrowserResume(ctx context.Context, session domain.Session, documentID string, body []byte) (domain.SaveResumeResult, error) {
	return a.saveBrowserResume(ctx, session, domain.BrowserAppend, documentID, body)
}

func (a *App) saveBrowserResume(ctx context.Context, session domain.Session, op domain.BrowserOperation, documentID string, body []byte) (domain.SaveResumeResult, error) {
	var result domain.SaveResumeResult
	req, err := domain.ParseBrowserWrite(op, documentID, body)
	if err != nil {
		return result, err
	}
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		// The order of these checks is rest-routes.md section 10.2.
		user, err := a.checkSessionInTx(ctx, tx, session)
		if err != nil {
			return err
		}
		revision, err := tx.DocumentRevisionByRequestKey(ctx, user.ID, req.RequestKey)
		switch {
		case err == nil:
			result, err = replayBrowserSave(ctx, tx, user.ID, req, revision)
		case errors.Is(err, domain.ErrNotFound):
			result, err = a.writeBrowserResume(ctx, tx, user.ID, req)
		default:
			err = fmt.Errorf("looking up the request key: %w", err)
		}
		return err
	})
	if err != nil {
		return domain.SaveResumeResult{}, fmt.Errorf("saving resume from the browser: %w", err)
	}
	return result, nil
}

// replayBrowserSave answers a retried attempt from the revision it created and the current head.
func replayBrowserSave(ctx context.Context, tx domain.Tx, userID string, req domain.BrowserWrite, revision domain.DocumentRevision) (domain.SaveResumeResult, error) {
	var none domain.SaveResumeResult
	if revision.RequestHash != req.RequestHash {
		return none, &domain.Error{Code: "idempotency_key_reused", Message: "This request key was already used with a different request"}
	}
	doc, err := tx.DocumentByID(ctx, userID, revision.DocumentID)
	if err != nil {
		return none, fmt.Errorf("reading the saved document: %w", err)
	}
	template, err := tx.TemplateByID(ctx, doc.TemplateID)
	if err != nil {
		return none, fmt.Errorf("reading the document's template: %v", err)
	}
	return domain.SaveResumeResult{Outcome: browserOutcome(req.Operation), Document: documentHead(doc, template), Revision: revisionMeta(revision)}, nil
}

func browserOutcome(op domain.BrowserOperation) domain.SaveOutcome {
	switch op {
	case domain.BrowserCreate:
		return domain.OutcomeCreated
	case domain.BrowserCopy:
		return domain.OutcomeCopied
	default:
		return domain.OutcomeAppended
	}
}

// writeBrowserResume checks the target, freezes the draft and writes one revision with its head.
func (a *App) writeBrowserResume(ctx context.Context, tx domain.Tx, userID string, req domain.BrowserWrite) (domain.SaveResumeResult, error) {
	var none domain.SaveResumeResult
	var doc domain.Document
	var base domain.DocumentRevision
	var baseContent *domain.ResumeContent
	if req.Operation != domain.BrowserCreate {
		var err error
		if doc, err = ownedResume(ctx, tx, userID, "document_id", req.DocumentID); err != nil {
			return none, err
		}
		if req.Operation == domain.BrowserAppend && doc.Version != req.ExpectedVersion {
			return none, staleDocument(doc.Version)
		}
		if base, err = tx.DocumentRevision(ctx, userID, doc.ID, req.BaseVersion); err != nil {
			return none, fmt.Errorf("reading the base revision: %w", err)
		}
		if err := json.Unmarshal([]byte(base.ContentJSON), &baseContent); err != nil {
			return none, fmt.Errorf("decoding the base revision: %w", err)
		}
	}

	profile, err := loadDraftProfile(ctx, tx, userID, req.Content)
	if err != nil {
		return none, err
	}
	content, anyCarried, err := domain.ResolveBrowserDraft(profile, req.Content, baseContent,
		domain.ContentDocument{Title: req.Title, Company: req.Company, Role: req.Role})
	if err != nil {
		return none, err
	}
	contentJSON, err := content.CanonicalJSON()
	if err != nil {
		return none, err
	}
	sourceRevision := ""
	if !anyCarried {
		switch latest, err := tx.LatestProfileRevision(ctx, userID); {
		case err == nil:
			sourceRevision = latest.ID
		case !errors.Is(err, domain.ErrNotFound):
			return none, fmt.Errorf("reading the latest profile revision: %w", err)
		}
	}

	// A copy and a stale save keep the look of the revision they were edited from; a create and a
	// normal save render the theme from the head's template version and overrides.
	theme := ""
	if req.Operation == domain.BrowserCopy || req.Stale() {
		doc.TemplateID, doc.TemplateVersion = base.TemplateID, base.TemplateVersion
		doc.ThemeOverridesJSON = cmp.Or(base.ThemeOverridesJSON, doc.ThemeOverridesJSON)
		theme = base.ThemeSnapshotJSON
	}
	if req.Operation != domain.BrowserAppend {
		doc = domain.Document{
			ID: domain.NewID(), UserID: userID, Kind: domain.DocumentResume,
			TemplateID: doc.TemplateID, TemplateVersion: doc.TemplateVersion, ThemeOverridesJSON: doc.ThemeOverridesJSON,
		}
	}
	if req.Operation == domain.BrowserCreate {
		builtin, err := tx.TemplateByBuiltinKey(ctx, domain.BuiltinResumeKey)
		if err != nil {
			return none, fmt.Errorf("reading the built-in resume template: %v", err)
		}
		latest, err := tx.LatestTemplateVersion(ctx, builtin.ID)
		if err != nil {
			return none, fmt.Errorf("reading the built-in resume template version: %v", err)
		}
		doc.TemplateID, doc.TemplateVersion, doc.ThemeOverridesJSON = builtin.ID, latest.Version, "{}"
	}
	template, err := tx.TemplateByID(ctx, doc.TemplateID)
	if err != nil {
		return none, fmt.Errorf("reading the document's template: %v", err)
	}
	if theme == "" {
		version, err := tx.TemplateVersion(ctx, doc.TemplateID, doc.TemplateVersion)
		if err != nil {
			return none, fmt.Errorf("reading the document's template version: %v", err)
		}
		if theme, err = domain.MergeTheme(version.DefaultThemeJSON, doc.ThemeOverridesJSON); err != nil {
			return none, fmt.Errorf("merging the theme: %v", err)
		}
	}

	doc.Title, doc.Company, doc.Role = req.Title, req.Company, req.Role
	replace(&doc.JDText, req.JDText)
	doc.Version++
	doc.UpdatedAt = a.now().UTC().Truncate(time.Millisecond)
	revision := domain.DocumentRevision{
		ID: domain.NewID(), DocumentID: doc.ID, Version: doc.Version,
		ContentJSON: string(contentJSON), ContentSchemaVersion: domain.ContentSchemaVersion,
		TemplateID: doc.TemplateID, TemplateVersion: doc.TemplateVersion, ThemeSnapshotJSON: theme,
		SourceProfileRevisionID: sourceRevision, CreatedBy: domain.CreatedByUser, CreatedAt: doc.UpdatedAt,
		RequestKey: req.RequestKey, RequestHash: req.RequestHash, ThemeOverridesJSON: doc.ThemeOverridesJSON,
	}
	write := tx.CreateDocument
	if req.Operation == domain.BrowserAppend {
		write = tx.UpdateDocument
	}
	if err := write(ctx, doc); err != nil {
		return none, fmt.Errorf("writing the document: %w", err)
	}
	if err := tx.CreateDocumentRevision(ctx, revision); err != nil {
		return none, fmt.Errorf("writing the revision: %w", err)
	}
	return domain.SaveResumeResult{Outcome: browserOutcome(req.Operation), Document: documentHead(doc, template), Revision: revisionMeta(revision)}, nil
}

// loadDraftProfile reads what a draft can be checked against: the basics, every section and the
// entries it names, soft-deleted ones included so they conflict instead of reading as unknown.
func loadDraftProfile(ctx context.Context, tx domain.Tx, userID string, draft domain.BrowserDraftContent) (domain.Profile, error) {
	var none domain.Profile
	basics, err := tx.ProfileBasicsByUser(ctx, userID)
	if errors.Is(err, domain.ErrNotFound) {
		basics = domain.EmptyProfileBasics(userID)
	} else if err != nil {
		return none, fmt.Errorf("reading profile basics: %w", err)
	}
	sections, err := tx.ListAllProfileSectionsForUser(ctx, userID)
	if err != nil {
		return none, fmt.Errorf("listing profile sections: %w", err)
	}
	var ids []string
	for _, s := range draft.Sections {
		for _, e := range s.Entries {
			ids = append(ids, strings.ToLower(e.EntryID))
		}
	}
	entries, err := tx.ProfileEntriesByIDs(ctx, userID, ids)
	if err != nil {
		return none, fmt.Errorf("reading profile entries: %w", err)
	}
	index := make(map[string]int, len(sections))
	for i := range sections {
		index[sections[i].ID] = i
	}
	for _, e := range entries {
		if i, ok := index[e.SectionID]; ok {
			sections[i].Entries = append(sections[i].Entries, e)
		}
	}
	return domain.Profile{Basics: basics, Sections: sections}, nil
}
