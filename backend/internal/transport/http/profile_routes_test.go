package httptransport

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type profileDTO struct {
	Basics struct {
		Name            string                  `json:"name"`
		Title           string                  `json:"title"`
		Email           string                  `json:"email"`
		Phone           string                  `json:"phone"`
		Location        domain.Location         `json:"location"`
		Links           []domain.Link           `json:"links"`
		SummaryVariants []domain.SummaryVariant `json:"summary_variants"`
		Custom          map[string]any          `json:"custom"`
		Version         int                     `json:"version"`
	} `json:"basics"`
	Sections []struct {
		ID        string `json:"id"`
		Slug      string `json:"slug"`
		Title     string `json:"title"`
		EntryType string `json:"entry_type"`
		SortOrder int    `json:"sort_order"`
		IsHidden  bool   `json:"is_hidden"`
		IsCustom  bool   `json:"is_custom"`
		Version   int    `json:"version"`
		Entries   []struct {
			ID           string         `json:"id"`
			Data         map[string]any `json:"data"`
			DisplayStyle string         `json:"display_style"`
			IsFeatured   bool           `json:"is_featured"`
			SortOrder    int            `json:"sort_order"`
			Version      int            `json:"version"`
			UpdatedAt    string         `json:"updated_at"`
		} `json:"entries"`
	} `json:"sections"`
}

func TestProfileRouteAuthAndRoleGuards(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)

	// Unauthenticated -> 401
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, body = %s", w.Code, w.Body)
	}

	// Admin -> 403
	admin := env.login(t, "admin", "admin-secret-password")
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, admin)
	if w.Code != http.StatusForbidden {
		t.Fatalf("admin status = %d, body = %s", w.Code, w.Body)
	}

	// Member still under must_change_password gate -> 403 with must_change_password detail
	_, tempPass, err := env.app.CreateMemberWithTemporaryPassword(t.Context(), "gatedmember", false)
	if err != nil {
		t.Fatal(err)
	}
	gated := env.login(t, "gatedmember", tempPass)
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, gated)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"must_change_password"`) {
		t.Fatalf("gated member status = %d, body = %s", w.Code, w.Body)
	}
}

func TestProfileRouteDefaultSectionsAndMemberIsolation(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := t.Context()

	createActiveMember := func(username, password string) (domain.User, *http.Cookie) {
		t.Helper()
		user, tempPass, err := env.app.CreateMemberWithTemporaryPassword(ctx, username, false)
		if err != nil {
			t.Fatal(err)
		}
		cookie := env.login(t, username, tempPass)
		w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
			`{"current_password":"`+tempPass+`","new_password":"`+password+`"}`, sameOrigin, cookie)
		if w.Code != http.StatusNoContent {
			t.Fatalf("change-password %s = %d %s", username, w.Code, w.Body)
		}
		return user, cookie
	}

	alice, aliceCookie := createActiveMember("alice", "alice-password-123")
	bob, bobCookie := createActiveMember("bob", "bob-password-12345")

	// New member receives empty basics (version 0) and 10 default sections in order.
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, aliceCookie)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /profile alice = %d, body = %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}

	var aliceInitial profileDTO
	if err := json.Unmarshal(w.Body.Bytes(), &aliceInitial); err != nil {
		t.Fatal(err)
	}
	if aliceInitial.Basics.Version != 0 || aliceInitial.Basics.Links == nil || aliceInitial.Basics.SummaryVariants == nil || aliceInitial.Basics.Custom == nil {
		t.Fatalf("unexpected initial basics: %+v", aliceInitial.Basics)
	}
	wantDefaults := domain.DefaultSections()
	if len(aliceInitial.Sections) != len(wantDefaults) {
		t.Fatalf("sections len = %d, want %d", len(aliceInitial.Sections), len(wantDefaults))
	}
	for i, want := range wantDefaults {
		got := aliceInitial.Sections[i]
		if got.Slug != want.Slug || got.Title != want.Title || got.EntryType != string(want.EntryType) || got.SortOrder != want.SortOrder || got.Version != 1 || got.Entries == nil {
			t.Errorf("section[%d] = %+v, want %+v", i, got, want)
		}
	}

	// Seed distinct profile data for Alice and Bob, then verify isolation.
	bobProfile, err := env.app.GetProfile(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	err = env.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{
			UserID: alice.ID, Name: "Alice Only", Email: "alice@example.com", Version: 1,
		}); err != nil {
			return err
		}
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{
			UserID: bob.ID, Name: "Bob Secret", Email: "bob@example.com", Version: 3,
		}); err != nil {
			return err
		}
		if err := tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: domain.NewID(), UserID: alice.ID, SectionID: aliceInitial.Sections[0].ID,
			EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Alice Co", "position": "Dev", "startDate": "2023-01"},
			DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		}); err != nil {
			return err
		}
		editedSection := aliceInitial.Sections[0]
		if err := tx.UpdateProfileSectionForRestore(ctx, domain.ProfileSection{
			ID:        editedSection.ID,
			UserID:    alice.ID,
			Slug:      editedSection.Slug,
			Title:     editedSection.Title,
			EntryType: domain.EntryType(editedSection.EntryType),
			SortOrder: editedSection.SortOrder,
			IsHidden:  editedSection.IsHidden,
			IsCustom:  editedSection.IsCustom,
			Version:   7,
		}); err != nil {
			return err
		}
		return tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: domain.NewID(), UserID: bob.ID, SectionID: bobProfile.Sections[0].ID,
			EntryType: domain.EntryTypeWork, Data: map[string]any{"name": "Bob Secret Co", "position": "Lead", "startDate": "2021-01"},
			DisplayStyle: "full", SortOrder: 0, Version: 1, UpdatedAt: now,
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	aliceResp := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, aliceCookie)
	if aliceResp.Code != http.StatusOK {
		t.Fatalf("alice GET /profile = %d %s", aliceResp.Code, aliceResp.Body)
	}
	if strings.Contains(aliceResp.Body.String(), "Bob Secret") {
		t.Fatalf("alice response leaked bob's data: %s", aliceResp.Body)
	}
	if !strings.Contains(aliceResp.Body.String(), "Alice Only") || !strings.Contains(aliceResp.Body.String(), "Alice Co") {
		t.Fatalf("alice response missing own data: %s", aliceResp.Body)
	}
	var aliceAfter profileDTO
	if err := json.Unmarshal(aliceResp.Body.Bytes(), &aliceAfter); err != nil {
		t.Fatal(err)
	}
	if len(aliceAfter.Sections) != len(aliceInitial.Sections) {
		t.Fatalf("alice sections len = %d, want %d", len(aliceAfter.Sections), len(aliceInitial.Sections))
	}
	for _, got := range aliceAfter.Sections {
		if got.Version < 1 {
			t.Errorf("section %s version = %d, want >= 1", got.Slug, got.Version)
		}
		if got.ID == aliceInitial.Sections[0].ID && got.Version != 7 {
			t.Errorf("edited section version = %d, want 7", got.Version)
		}
	}

	bobResp := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, bobCookie)
	if bobResp.Code != http.StatusOK {
		t.Fatalf("bob GET /profile = %d %s", bobResp.Code, bobResp.Body)
	}
	if strings.Contains(bobResp.Body.String(), "Alice Only") || strings.Contains(bobResp.Body.String(), "Alice Co") {
		t.Fatalf("bob response leaked alice's data: %s", bobResp.Body)
	}
	if !strings.Contains(bobResp.Body.String(), "Bob Secret") || !strings.Contains(bobResp.Body.String(), "Bob Secret Co") {
		t.Fatalf("bob response missing own data: %s", bobResp.Body)
	}
}
