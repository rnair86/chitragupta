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
	Entries   []profileEntryResponse `json:"entries" nullable:"false"`
}

type getProfileInput struct{}

type getProfileOutput struct {
	Body struct {
		Basics   profileBasicsResponse    `json:"basics"`
		Sections []profileSectionResponse `json:"sections" nullable:"false"`
	}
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

func toProfileSectionResponse(s domain.ProfileSection) profileSectionResponse {
	entries := make([]profileEntryResponse, 0, len(s.Entries))
	for _, e := range s.Entries {
		data := e.Data
		if data == nil {
			data = map[string]any{}
		}
		entries = append(entries, profileEntryResponse{
			ID:           e.ID,
			Data:         data,
			DisplayStyle: e.DisplayStyle,
			IsFeatured:   e.IsFeatured,
			SortOrder:    e.SortOrder,
			Version:      e.Version,
			UpdatedAt:    e.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	return profileSectionResponse{
		ID:        s.ID,
		Slug:      s.Slug,
		Title:     s.Title,
		EntryType: s.EntryType,
		SortOrder: s.SortOrder,
		IsHidden:  s.IsHidden,
		IsCustom:  s.IsCustom,
		Entries:   entries,
	}
}

func registerProfileRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, domain.RoleUser)}

	huma.Register(api, huma.Operation{
		OperationID: "get-profile",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/profile",
		Summary:     "Read the signed-in member's Master Profile",
		Tags:        []string{"profile"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden},
		Middlewares: memberOnly,
	}, func(ctx context.Context, _ *getProfileInput) (*getProfileOutput, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return nil, mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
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
		Middlewares: huma.Middlewares{deps.guards.requireSession(false, domain.RoleUser)},
	}, func(ctx context.Context, in *putBasicsInput) (*putBasicsOutput, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return nil, mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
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
		saved, err := deps.cfg.App.SaveProfileBasics(ctx, auth.User.ID, app.BasicsInput{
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
