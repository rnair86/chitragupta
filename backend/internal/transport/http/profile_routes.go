package httptransport

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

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
