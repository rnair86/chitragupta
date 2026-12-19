package httptransport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// revisionTimeLayout keeps milliseconds so burst grouping by gap is exact (rest-routes.md section 8.1).
const revisionTimeLayout = "2006-01-02T15:04:05.000Z07:00"

type revisionCheckpointResponse struct {
	Name      string `json:"name"`
	CreatedAt string `json:"created_at" format:"date-time"`
}

type revisionSummaryResponse struct {
	ID            string                       `json:"id"`
	Version       int                          `json:"version"`
	CreatedAt     string                       `json:"created_at" format:"date-time"`
	CreatedBy     string                       `json:"created_by" enum:"user,agent,system"`
	APITokenID    *string                      `json:"api_token_id"`
	TokenName     *string                      `json:"token_name"`
	ChangeSummary string                       `json:"change_summary"`
	Checkpoints   []revisionCheckpointResponse `json:"checkpoints" nullable:"false"`
}

type snapshotBasicsResponse struct {
	Name            string                          `json:"name,omitempty"`
	Title           string                          `json:"title,omitempty"`
	Email           string                          `json:"email,omitempty"`
	Phone           string                          `json:"phone,omitempty"`
	Location        *profileLocationResponse        `json:"location,omitempty"`
	Links           []profileLinkResponse           `json:"links" nullable:"false"`
	SummaryVariants []profileSummaryVariantResponse `json:"summary_variants" nullable:"false"`
	Custom          map[string]any                  `json:"custom" nullable:"false"`
}

type snapshotEntryResponse struct {
	ID           string         `json:"id"`
	Data         map[string]any `json:"data" nullable:"false"`
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	SortOrder    int            `json:"sort_order"`
}

type snapshotSectionResponse struct {
	ID        string                  `json:"id"`
	Slug      string                  `json:"slug"`
	Title     string                  `json:"title"`
	EntryType domain.EntryType        `json:"entry_type"`
	SortOrder int                     `json:"sort_order"`
	IsHidden  bool                    `json:"is_hidden"`
	IsCustom  bool                    `json:"is_custom"`
	Entries   []snapshotEntryResponse `json:"entries" nullable:"false"`
}

type profileSnapshotResponse struct {
	SchemaVersion int                       `json:"snapshot_schema_version" enum:"1"`
	Basics        snapshotBasicsResponse    `json:"basics"`
	Sections      []snapshotSectionResponse `json:"sections" nullable:"false"`
}

// revisionDetailResponse repeats the summary fields instead of embedding the summary type, because
// the schema generator does not flatten an embedded struct and the spec would then omit them.
type revisionDetailResponse struct {
	ID            string                       `json:"id"`
	Version       int                          `json:"version"`
	CreatedAt     string                       `json:"created_at" format:"date-time"`
	CreatedBy     string                       `json:"created_by" enum:"user,agent,system"`
	APITokenID    *string                      `json:"api_token_id"`
	TokenName     *string                      `json:"token_name"`
	ChangeSummary string                       `json:"change_summary"`
	Checkpoints   []revisionCheckpointResponse `json:"checkpoints" nullable:"false"`
	Snapshot      profileSnapshotResponse      `json:"snapshot"`
}

type listRevisionsInput struct {
	MemberCheckHeader
	BeforeVersion int `query:"before_version" minimum:"1" doc:"Exclusive upper bound: only revisions with a lower version are returned"`
}

// Resolve rejects a blank before_version, which Huma would otherwise read as omitted.
func (in *listRevisionsInput) Resolve(ctx huma.Context) []error {
	u := ctx.URL()
	query := u.Query()
	if query.Has("before_version") && query.Get("before_version") == "" {
		return []error{&huma.ErrorDetail{Location: "query.before_version", Message: "must be an integer of at least 1"}}
	}
	return nil
}

type listRevisionsOutput struct {
	Body struct {
		Revisions         []revisionSummaryResponse `json:"revisions" nullable:"false"`
		NextBeforeVersion *int                      `json:"next_before_version" doc:"Pass as before_version for the next page; null on the last page"`
	}
}

type getRevisionInput struct {
	MemberCheckHeader
	// No format:"uuid": a malformed ID is a 404 like an unknown one.
	RevisionID string `path:"revision_id"`
}

type getRevisionOutput struct {
	Body revisionDetailResponse
}

type restoreInput struct {
	MemberCheckHeader
	RevisionID string `path:"revision_id"`
	Body       struct {
		CurrentRevisionID string `json:"current_revision_id" doc:"The latest revision the member previewed against"`
		Mode              string `json:"mode" enum:"restore_only,restore_and_merge"`
		// Merge is accepted so that a non-null value can be refused as invalid_input on field merge.
		Merge map[string]any `json:"merge,omitempty" nullable:"true" doc:"Omitted or null for restore_only"`
	}
}

type restoreOutput struct {
	Body struct {
		Restored bool                    `json:"restored" doc:"False when nothing changed and no revision was appended"`
		Revision revisionSummaryResponse `json:"revision" doc:"The member's latest revision after the restore"`
	}
}

func toRevisionSummaryResponse(s app.RevisionSummary) revisionSummaryResponse {
	checkpoints := make([]revisionCheckpointResponse, 0, len(s.Checkpoints))
	for _, c := range s.Checkpoints {
		checkpoints = append(checkpoints, revisionCheckpointResponse{Name: c.Name, CreatedAt: c.CreatedAt.UTC().Format(revisionTimeLayout)})
	}
	return revisionSummaryResponse{
		ID:            s.ID,
		Version:       s.Version,
		CreatedAt:     s.CreatedAt.UTC().Format(revisionTimeLayout),
		CreatedBy:     s.CreatedBy,
		APITokenID:    s.APITokenID,
		TokenName:     s.TokenName,
		ChangeSummary: s.ChangeSummary,
		Checkpoints:   checkpoints,
	}
}

func toProfileSnapshotResponse(s domain.SnapshotContent) profileSnapshotResponse {
	links := make([]profileLinkResponse, 0, len(s.Basics.Links))
	for _, l := range s.Basics.Links {
		links = append(links, profileLinkResponse{Label: l.Label, URL: l.URL})
	}
	variants := make([]profileSummaryVariantResponse, 0, len(s.Basics.SummaryVariants))
	for _, v := range s.Basics.SummaryVariants {
		variants = append(variants, profileSummaryVariantResponse{ID: v.ID, Name: v.Name, Headline: v.Headline, Summary: v.Summary})
	}
	sections := make([]snapshotSectionResponse, 0, len(s.Sections))
	for _, sec := range s.Sections {
		entries := make([]snapshotEntryResponse, 0, len(sec.Entries))
		for _, e := range sec.Entries {
			entries = append(entries, snapshotEntryResponse{
				ID: e.ID, Data: e.Data, DisplayStyle: e.DisplayStyle, IsFeatured: e.IsFeatured, SortOrder: e.SortOrder,
			})
		}
		sections = append(sections, snapshotSectionResponse{
			ID: sec.ID, Slug: sec.Slug, Title: sec.Title, EntryType: sec.EntryType, SortOrder: sec.SortOrder,
			IsHidden: sec.IsHidden, IsCustom: sec.IsCustom, Entries: entries,
		})
	}
	// An unset location is left out, like any absent basics key (profile-snapshot.v1 section 2.3).
	var location *profileLocationResponse
	if loc := s.Basics.Location; loc != (domain.Location{}) {
		location = &profileLocationResponse{
			Address: loc.Address, PostalCode: loc.PostalCode, City: loc.City, CountryCode: loc.CountryCode, Region: loc.Region,
		}
	}
	return profileSnapshotResponse{
		SchemaVersion: s.SchemaVersion,
		Basics: snapshotBasicsResponse{
			Name: s.Basics.Name, Title: s.Basics.Title, Email: s.Basics.Email, Phone: s.Basics.Phone,
			Location: location,
			Links:    links, SummaryVariants: variants, Custom: s.Basics.Custom,
		},
		Sections: sections,
	}
}

func registerHistoryRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}
	member := func(ctx context.Context) (string, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return "", mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
		}
		return auth.User.ID, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-profile-revisions",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/profile/revisions",
		Summary:     "List the signed-in member's profile revisions, newest first, 25 per page",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *listRevisionsInput) (*listRevisionsOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		var before *int
		if in.BeforeVersion > 0 {
			before = &in.BeforeVersion
		}
		page, err := deps.cfg.App.ListProfileRevisions(ctx, userID, before)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &listRevisionsOutput{}
		out.Body.Revisions = make([]revisionSummaryResponse, 0, len(page.Revisions))
		for _, r := range page.Revisions {
			out.Body.Revisions = append(out.Body.Revisions, toRevisionSummaryResponse(r))
		}
		out.Body.NextBeforeVersion = page.NextBeforeVersion
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-profile-revision",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/profile/revisions/{revision_id}",
		Summary:     "Read one of the signed-in member's profile revisions with its snapshot",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *getRevisionInput) (*getRevisionOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		detail, err := deps.cfg.App.GetProfileRevision(ctx, userID, in.RevisionID)
		if errors.Is(err, domain.ErrNotFound) {
			// The bare sentinel: a REST 404 carries no details (errors.v1 section 2).
			err = domain.ErrNotFound
		}
		var coded *domain.Error
		if errors.As(err, &coded) && coded.Code == "internal_error" && deps.cfg.Logger != nil {
			// A stored snapshot that cannot be read is corruption; the error names the revision, never its content.
			deps.cfg.Logger.LogAttrs(ctx, slog.LevelError, "profile revision unreadable",
				slog.String("request_id", requestIDFromContext(ctx)), slog.Any("error", err))
		}
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		summary := toRevisionSummaryResponse(detail.RevisionSummary)
		return &getRevisionOutput{Body: revisionDetailResponse{
			ID: summary.ID, Version: summary.Version, CreatedAt: summary.CreatedAt, CreatedBy: summary.CreatedBy,
			APITokenID: summary.APITokenID, TokenName: summary.TokenName, ChangeSummary: summary.ChangeSummary,
			Checkpoints: summary.Checkpoints, Snapshot: toProfileSnapshotResponse(detail.Snapshot),
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "restore-profile-revision",
		Method:      http.MethodPost,
		Path:        apiBasePath + "/profile/revisions/{revision_id}/restore",
		Summary:     "Restore the signed-in member's live profile to one of their revisions",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *restoreInput) (*restoreOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		result, err := deps.cfg.App.RestoreProfile(ctx, userID, in.RevisionID, app.RestoreInput{
			CurrentRevisionID: in.Body.CurrentRevisionID,
			Mode:              in.Body.Mode,
			HasMerge:          in.Body.Merge != nil,
		})
		if errors.Is(err, domain.ErrNotFound) {
			err = domain.ErrNotFound
		}
		var coded *domain.Error
		if errors.As(err, &coded) && coded.Code == "internal_error" && deps.cfg.Logger != nil {
			deps.cfg.Logger.LogAttrs(ctx, slog.LevelError, "profile revision unreadable",
				slog.String("request_id", requestIDFromContext(ctx)), slog.Any("error", err))
		}
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &restoreOutput{}
		out.Body.Restored = result.Restored
		out.Body.Revision = toRevisionSummaryResponse(result.Revision)
		return out, nil
	})
}
