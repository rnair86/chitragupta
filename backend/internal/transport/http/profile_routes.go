package httptransport

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type profileLocationResponse struct {
	Address     string `json:"address,omitempty"`
	PostalCode  string `json:"postalCode,omitempty"`
	City        string `json:"city,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	Region      string `json:"region,omitempty"`
}

type profileLinkResponse struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type profileSummaryVariantResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Headline string `json:"headline,omitempty"`
	Summary  string `json:"summary"`
}

type profileBasicsResponse struct {
	Name            string                          `json:"name"`
	Title           string                          `json:"title"`
	Email           string                          `json:"email"`
	Phone           string                          `json:"phone"`
	Location        profileLocationResponse         `json:"location"`
	Links           []profileLinkResponse           `json:"links" nullable:"false"`
	SummaryVariants []profileSummaryVariantResponse `json:"summary_variants" nullable:"false"`
	Custom          map[string]any                  `json:"custom" nullable:"false"`
	Version         int                             `json:"version"`
}

type profileEntryResponse struct {
	ID           string         `json:"id"`
	Data         map[string]any `json:"data" nullable:"false"`
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	SortOrder    int            `json:"sort_order"`
	Version      int            `json:"version"`
	UpdatedAt    string         `json:"updated_at" format:"date-time"`
}

type profileSectionResponse struct {
	ID        string                 `json:"id"`
	Slug      string                 `json:"slug"`
	Title     string                 `json:"title"`
	EntryType domain.EntryType       `json:"entry_type"`
	SortOrder int                    `json:"sort_order"`
	IsHidden  bool                   `json:"is_hidden"`
	IsCustom  bool                   `json:"is_custom"`
	Version   int                    `json:"version" minimum:"1"`
	Entries   []profileEntryResponse `json:"entries" nullable:"false"`
}

type fieldDefinitionResponse struct {
	Key        string           `json:"key"`
	Label      string           `json:"label"`
	Kind       domain.FieldKind `json:"kind" enum:"text,longtext,date,url,list,enum,highlights"`
	Required   bool             `json:"required"`
	EnumValues []string         `json:"enum_values,omitempty"`
}

type entryTypeDefinitionResponse struct {
	EntryType domain.EntryType          `json:"entry_type"`
	Fields    []fieldDefinitionResponse `json:"fields" nullable:"false"`
}

type getProfileInput struct{ MemberCheckHeader }

type getProfileOutput struct {
	Body struct {
		Basics           profileBasicsResponse         `json:"basics"`
		Sections         []profileSectionResponse      `json:"sections" nullable:"false"`
		FieldDefinitions []entryTypeDefinitionResponse `json:"field_definitions" nullable:"false"`
	}
}

func toFieldDefinitionsResponse(defs []domain.EntryTypeDef) []entryTypeDefinitionResponse {
	out := make([]entryTypeDefinitionResponse, 0, len(defs))
	for _, d := range defs {
		fields := make([]fieldDefinitionResponse, 0, len(d.Fields))
		for _, f := range d.Fields {
			fields = append(fields, fieldDefinitionResponse{
				Key: f.Key, Label: f.Label, Kind: f.Kind, Required: f.Required, EnumValues: f.EnumValues,
			})
		}
		out = append(out, entryTypeDefinitionResponse{EntryType: d.EntryType, Fields: fields})
	}
	return out
}

func toProfileBasicsResponse(b domain.ProfileBasics) profileBasicsResponse {
	links := make([]profileLinkResponse, 0, len(b.Links))
	for _, l := range b.Links {
		links = append(links, profileLinkResponse{Label: l.Label, URL: l.URL})
	}
	variants := make([]profileSummaryVariantResponse, 0, len(b.SummaryVariants))
	for _, v := range b.SummaryVariants {
		variants = append(variants, profileSummaryVariantResponse{
			ID:       v.ID,
			Name:     v.Name,
			Headline: v.Headline,
			Summary:  v.Summary,
		})
	}
	custom := b.Custom
	if custom == nil {
		custom = map[string]any{}
	}
	return profileBasicsResponse{
		Name:  b.Name,
		Title: b.Title,
		Email: b.Email,
		Phone: b.Phone,
		Location: profileLocationResponse{
			Address:     b.Location.Address,
			PostalCode:  b.Location.PostalCode,
			City:        b.Location.City,
			CountryCode: b.Location.CountryCode,
			Region:      b.Location.Region,
		},
		Links:           links,
		SummaryVariants: variants,
		Custom:          custom,
		Version:         b.Version,
	}
}

func toProfileEntryResponse(e domain.ProfileEntry) profileEntryResponse {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	return profileEntryResponse{
		ID:           e.ID,
		Data:         data,
		DisplayStyle: e.DisplayStyle,
		IsFeatured:   e.IsFeatured,
		SortOrder:    e.SortOrder,
		Version:      e.Version,
		UpdatedAt:    e.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func toProfileSectionResponse(s domain.ProfileSection) profileSectionResponse {
	entries := make([]profileEntryResponse, 0, len(s.Entries))
	for _, e := range s.Entries {
		entries = append(entries, toProfileEntryResponse(e))
	}
	return profileSectionResponse{
		ID:        s.ID,
		Slug:      s.Slug,
		Title:     s.Title,
		EntryType: s.EntryType,
		SortOrder: s.SortOrder,
		IsHidden:  s.IsHidden,
		IsCustom:  s.IsCustom,
		Version:   s.Version,
		Entries:   entries,
	}
}

func registerProfileRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}

	huma.Register(api, huma.Operation{
		OperationID: "get-profile",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/profile",
		Summary:     "Read the signed-in member's Master Profile",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, _ *getProfileInput) (*getProfileOutput, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		profile, err := deps.cfg.App.GetProfile(ctx, auth.User.ID)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &getProfileOutput{}
		out.Body.Basics = toProfileBasicsResponse(profile.Basics)
		out.Body.Sections = make([]profileSectionResponse, 0, len(profile.Sections))
		for _, s := range profile.Sections {
			out.Body.Sections = append(out.Body.Sections, toProfileSectionResponse(s))
		}
		out.Body.FieldDefinitions = toFieldDefinitionsResponse(domain.FieldDefinitions())
		return out, nil
	})
}

// rawJSONObject keeps a request field's bytes so the app can decode number tokens as written
// (profile-snapshot.v1 section 2.4). Its OpenAPI schema is a free-form object.
type rawJSONObject []byte

func (o *rawJSONObject) UnmarshalJSON(b []byte) error {
	*o = append((*o)[:0], b...)
	return nil
}

func (rawJSONObject) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: true}
}

type basicsLinkRequest struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type basicsSummaryVariantRequest struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Headline string `json:"headline,omitempty"`
	Summary  string `json:"summary"`
}

type putBasicsInput struct {
	MemberCheckHeader
	Body struct {
		ExpectedVersion int                           `json:"expected_version" minimum:"0"`
		Name            string                        `json:"name"`
		Title           string                        `json:"title"`
		Email           string                        `json:"email"`
		Phone           string                        `json:"phone"`
		Location        profileLocationResponse       `json:"location"`
		Links           []basicsLinkRequest           `json:"links" nullable:"false"`
		SummaryVariants []basicsSummaryVariantRequest `json:"summary_variants" nullable:"false"`
		Custom          rawJSONObject                 `json:"custom"`
	}
}

type putBasicsOutput struct {
	Body profileBasicsResponse
}

func registerProfileBasicsRoutes(api huma.API, deps apiDeps) {
	huma.Register(api, huma.Operation{
		OperationID: "put-profile-basics",
		Method:      http.MethodPut,
		Path:        apiBasePath + "/profile/basics",
		Summary:     "Save the signed-in member's basics and record a revision when the profile changed",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares: huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)},
	}, func(ctx context.Context, in *putBasicsInput) (*putBasicsOutput, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		b := in.Body
		links := make([]domain.Link, 0, len(b.Links))
		for _, l := range b.Links {
			links = append(links, domain.Link{Label: l.Label, URL: l.URL})
		}
		variants := make([]domain.SummaryVariant, 0, len(b.SummaryVariants))
		for _, v := range b.SummaryVariants {
			variants = append(variants, domain.SummaryVariant{ID: v.ID, Name: v.Name, Headline: v.Headline, Summary: v.Summary})
		}
		saved, err := deps.cfg.App.SaveProfileBasics(ctx, auth.Session, app.BasicsInput{
			ExpectedVersion: b.ExpectedVersion,
			Name:            b.Name,
			Title:           b.Title,
			Email:           b.Email,
			Phone:           b.Phone,
			Location: domain.Location{
				Address: b.Location.Address, PostalCode: b.Location.PostalCode, City: b.Location.City,
				Region: b.Location.Region, CountryCode: b.Location.CountryCode,
			},
			Links:           links,
			SummaryVariants: variants,
			Custom:          json.RawMessage(b.Custom),
		})
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &putBasicsOutput{Body: toProfileBasicsResponse(saved)}, nil
	})
}

type createSectionInput struct {
	MemberCheckHeader
	Body struct {
		Title string `json:"title"`
	}
}

type updateSectionInput struct {
	MemberCheckHeader
	SectionID string `path:"section_id"`
	Body      struct {
		ExpectedVersion int    `json:"expected_version" minimum:"1"`
		Title           string `json:"title"`
		IsHidden        bool   `json:"is_hidden"`
	}
}

type deleteSectionInput struct {
	MemberCheckHeader
	SectionID       string `path:"section_id"`
	ExpectedVersion int    `query:"expected_version" minimum:"1" required:"true"`
}

type sectionOutput struct {
	Body profileSectionResponse
}

func registerProfileSectionRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}

	huma.Register(api, huma.Operation{
		OperationID:   "create-profile-section",
		Method:        http.MethodPost,
		Path:          apiBasePath + "/profile/sections",
		Summary:       "Add a custom section to the signed-in member's profile and record a revision",
		Tags:          []string{"profile"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares:   memberOnly,
	}, func(ctx context.Context, in *createSectionInput) (*sectionOutput, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		created, err := deps.cfg.App.CreateProfileSection(ctx, auth.Session, in.Body.Title)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &sectionOutput{Body: toProfileSectionResponse(created)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-profile-section",
		Method:      http.MethodPut,
		Path:        apiBasePath + "/profile/sections/{section_id}",
		Summary:     "Rename, hide or show one of the signed-in member's sections and record a revision when the profile changed",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *updateSectionInput) (*sectionOutput, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		saved, err := deps.cfg.App.UpdateProfileSection(ctx, auth.Session, in.SectionID, app.SectionUpdate{
			ExpectedVersion: in.Body.ExpectedVersion,
			Title:           in.Body.Title,
			IsHidden:        in.Body.IsHidden,
		})
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &sectionOutput{Body: toProfileSectionResponse(saved)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-profile-section",
		Method:        http.MethodDelete,
		Path:          apiBasePath + "/profile/sections/{section_id}",
		Summary:       "Soft-delete one of the signed-in member's empty custom sections and record a revision",
		Tags:          []string{"profile"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares:   memberOnly,
	}, func(ctx context.Context, in *deleteSectionInput) (*struct{}, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		if err := deps.cfg.App.DeleteProfileSection(ctx, auth.Session, in.SectionID, in.ExpectedVersion); err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return nil, nil
	})
}

type movedRowRequest struct {
	ID              string `json:"id"`
	ExpectedVersion int    `json:"expected_version" minimum:"1"`
}

type reorderRequest struct {
	Order []string          `json:"order" nullable:"false"`
	Moved []movedRowRequest `json:"moved" nullable:"false"`
}

func (r reorderRequest) movedRows() []domain.MovedRow {
	moved := make([]domain.MovedRow, len(r.Moved))
	for i, m := range r.Moved {
		moved[i] = domain.MovedRow{ID: m.ID, ExpectedVersion: m.ExpectedVersion}
	}
	return moved
}

type reorderSectionsInput struct {
	MemberCheckHeader
	Body reorderRequest
}

type reorderEntriesInput struct {
	MemberCheckHeader
	SectionID string `path:"section_id"`
	Body      reorderRequest
}

type positionResponse struct {
	ID        string `json:"id"`
	SortOrder int    `json:"sort_order"`
	Version   int    `json:"version"`
}

type reorderOutput struct {
	Body struct {
		Items []positionResponse `json:"items" nullable:"false"`
	}
}

func toReorderOutput(items []domain.Position) *reorderOutput {
	out := &reorderOutput{}
	out.Body.Items = make([]positionResponse, len(items))
	for i, p := range items {
		out.Body.Items[i] = positionResponse{ID: p.ID, SortOrder: p.SortOrder, Version: p.Version}
	}
	return out
}

func registerProfileReorderRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}
	errorStatuses := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict}

	huma.Register(api, huma.Operation{
		OperationID: "reorder-profile-sections",
		Method:      http.MethodPut,
		Path:        apiBasePath + "/profile/section-order",
		Summary:     "Reorder the signed-in member's sections and record a revision when the order changed",
		Tags:        []string{"profile"},
		Errors:      errorStatuses,
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *reorderSectionsInput) (*reorderOutput, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		items, err := deps.cfg.App.ReorderProfileSections(ctx, auth.Session, in.Body.Order, in.Body.movedRows())
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return toReorderOutput(items), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reorder-profile-entries",
		Method:      http.MethodPut,
		Path:        apiBasePath + "/profile/sections/{section_id}/entry-order",
		Summary:     "Reorder the entries of one of the signed-in member's sections and record a revision when the order changed",
		Tags:        []string{"profile"},
		Errors:      errorStatuses,
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *reorderEntriesInput) (*reorderOutput, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		items, err := deps.cfg.App.ReorderProfileEntries(ctx, auth.Session, in.SectionID, in.Body.Order, in.Body.movedRows())
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return toReorderOutput(items), nil
	})
}

// EntryFlagFields are the optional display flags of an entry write. Their fields are promoted into
// the request body. Exported because Huma skips an unexported embedded type.
type EntryFlagFields struct {
	DisplayStyle *string `json:"display_style,omitempty" enum:"full,compact" nullable:"false" doc:"work and volunteer entries only"`
	IsFeatured   *bool   `json:"is_featured,omitempty" nullable:"false" doc:"skill entries only"`
}

func (f EntryFlagFields) flags() domain.DisplayFlags {
	return domain.DisplayFlags{DisplayStyle: f.DisplayStyle, IsFeatured: f.IsFeatured}
}

type createEntryInput struct {
	MemberCheckHeader
	SectionID string `path:"section_id"`
	Body      struct {
		Data rawJSONObject `json:"data"`
		EntryFlagFields
	}
}

type updateEntryInput struct {
	MemberCheckHeader
	EntryID string `path:"entry_id"`
	Body    struct {
		ExpectedVersion int           `json:"expected_version" minimum:"1"`
		Data            rawJSONObject `json:"data"`
		EntryFlagFields
	}
}

type deleteEntryInput struct {
	MemberCheckHeader
	EntryID         string `path:"entry_id"`
	ExpectedVersion int    `query:"expected_version" minimum:"1" required:"true"`
}

type entryOutput struct {
	Body profileEntryResponse
}

func registerProfileEntryRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}
	member := func(ctx context.Context) (domain.Session, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return domain.Session{}, err
		}
		return auth.Session, nil
	}

	huma.Register(api, huma.Operation{
		OperationID:   "create-profile-entry",
		Method:        http.MethodPost,
		Path:          apiBasePath + "/profile/sections/{section_id}/entries",
		Summary:       "Add an entry to one of the signed-in member's sections and record a revision",
		Tags:          []string{"profile"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares:   memberOnly,
	}, func(ctx context.Context, in *createEntryInput) (*entryOutput, error) {
		session, err := member(ctx)
		if err != nil {
			return nil, err
		}
		created, err := deps.cfg.App.CreateProfileEntry(ctx, session, in.SectionID, json.RawMessage(in.Body.Data), in.Body.flags())
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &entryOutput{Body: toProfileEntryResponse(created)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-profile-entry",
		Method:      http.MethodPut,
		Path:        apiBasePath + "/profile/entries/{entry_id}",
		Summary:     "Replace one of the signed-in member's entries and record a revision when the profile changed",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *updateEntryInput) (*entryOutput, error) {
		session, err := member(ctx)
		if err != nil {
			return nil, err
		}
		saved, err := deps.cfg.App.UpdateProfileEntry(ctx, session, in.EntryID, in.Body.ExpectedVersion, json.RawMessage(in.Body.Data), in.Body.flags())
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &entryOutput{Body: toProfileEntryResponse(saved)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-profile-entry",
		Method:        http.MethodDelete,
		Path:          apiBasePath + "/profile/entries/{entry_id}",
		Summary:       "Soft-delete one of the signed-in member's entries and record a revision",
		Tags:          []string{"profile"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares:   memberOnly,
	}, func(ctx context.Context, in *deleteEntryInput) (*struct{}, error) {
		session, err := member(ctx)
		if err != nil {
			return nil, err
		}
		if err := deps.cfg.App.DeleteProfileEntry(ctx, session, in.EntryID, in.ExpectedVersion); err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return nil, nil
	})
}
