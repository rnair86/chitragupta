package mcptransport_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	mcptransport "github.com/rnair86/chitragupta/backend/internal/transport/mcp"
)

func TestGetProfileToolFullSummaryIsolationAndValidation(t *testing.T) {
	env := newTestMCPEnv(t)
	env.activateBrowserFixtures(t)
	ctx := t.Context()

	// Seed Alice's basics, visible work entry (with highlights + summary), soft-deleted work entry,
	// and a hidden education section. Seed Bob's distinct profile to prove strict isolation.
	if _, err := env.app.SaveProfileBasics(ctx, env.aliceSession, app.BasicsInput{
		ExpectedVersion: 0,
		Name:            "Alice Example",
		Title:           "Staff Engineer",
		Email:           "alice@example.com",
		Location:        domain.Location{City: "Springfield", CountryCode: "US"},
		Links:           []domain.Link{{Label: "GitHub", URL: "https://example.com/alice"}},
		SummaryVariants: []domain.SummaryVariant{{Name: "Default", Summary: "Builds systems."}},
		Custom:          json.RawMessage(`{"pronouns":"she/her"}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.SaveProfileBasics(ctx, env.bobSession, app.BasicsInput{
		ExpectedVersion: 0,
		Name:            "Bob Secret",
		Title:           "Architect",
	}); err != nil {
		t.Fatal(err)
	}

	aliceProfile, err := env.app.GetProfile(ctx, env.alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	var workSecID string
	var workSection domain.ProfileSection
	for _, s := range aliceProfile.Sections {
		if s.Slug == "work" {
			workSecID = s.ID
			workSection = s
		}
	}
	if _, err := env.app.CreateProfileEntry(ctx, env.aliceSession, workSecID, json.RawMessage(`{
		"name": "Example Robotics",
		"position": "Staff Engineer",
		"employment_type": "full_time",
		"startDate": "2022-03",
		"url": "https://example.com/robotics",
		"summary": "Led core telemetry platform.",
		"highlights": [
			{"text": "Cut batch runtime by 80%."},
			{"text": "Mentored four engineers."}
		]
	}`), domain.DisplayFlags{}); err != nil {
		t.Fatal(err)
	}
	deletedEntry, err := env.app.CreateProfileEntry(ctx, env.aliceSession, workSecID, json.RawMessage(`{
		"name": "Deleted Corp",
		"position": "Intern",
		"startDate": "2019-06"
	}`), domain.DisplayFlags{})

	if err != nil {
		t.Fatal(err)
	}
	if err := env.app.DeleteProfileEntry(ctx, env.aliceSession, deletedEntry.ID, deletedEntry.Version); err != nil {
		t.Fatal(err)
	}
	// Add a hidden custom section to verify include_hidden filtering.
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateProfileSection(ctx, domain.ProfileSection{
			ID:        domain.NewID(),
			UserID:    env.alice.ID,
			Slug:      "hidden-notes",
			Title:     "Hidden Notes",
			EntryType: domain.EntryTypeGeneric,
			SortOrder: 10,
			IsHidden:  true,
			IsCustom:  true,
		}); err != nil {
			return err
		}
		workSection.Version = 3
		return tx.UpdateProfileSectionForRestore(ctx, workSection)
	}); err != nil {
		t.Fatal(err)
	}

	_, aliceToken, err := env.app.CreateAPIToken(ctx, env.alice.ID, app.CreateTokenInput{
		Name:   "Alice Read",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, bobToken, err := env.app.CreateAPIToken(ctx, env.bob.ID, app.CreateTokenInput{
		Name:   "Bob Read",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}

	aliceSession := connectMCPClient(t, env.handler, aliceToken)

	// Compile the published get_profile outputSchema from tools/list and validate every response.
	listed, err := aliceSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	profileTool := slices.IndexFunc(listed.Tools, func(tool *mcp.Tool) bool { return tool.Name == "get_profile" })
	if len(listed.Tools) != 4 || profileTool < 0 {
		t.Fatalf("unexpected tools: %+v", listed.Tools)
	}
	schemaBytes, err := json.Marshal(listed.Tools[profileTool].OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var outSchema jsonschema.Schema
	if err := json.Unmarshal(schemaBytes, &outSchema); err != nil {
		t.Fatalf("unmarshal get_profile outputSchema: %v", err)
	}
	resolvedOut, err := outSchema.Resolve(nil)
	if err != nil {
		t.Fatalf("resolve get_profile outputSchema: %v", err)
	}
	validateOutput := func(t *testing.T, res *mcp.CallToolResult) string {
		t.Helper()
		if len(res.Content) != 1 {
			t.Fatalf("content len = %d, want 1", len(res.Content))
		}
		txt := res.Content[0].(*mcp.TextContent).Text
		var normalized any
		if err := json.Unmarshal([]byte(txt), &normalized); err != nil {
			t.Fatalf("content[0].text is not valid JSON: %v", err)
		}
		if err := resolvedOut.Validate(normalized); err != nil {
			t.Fatalf("output failed get_profile.v1 oneOf schema: %v\npayload=%s", err, txt)
		}
		return txt
	}
	type sectionVersion struct {
		Slug    string `json:"slug"`
		Version int    `json:"version"`
	}
	checkSectionVersions := func(t *testing.T, payload string, wantWork, wantHidden int) {
		t.Helper()
		var decoded struct {
			Sections []sectionVersion `json:"sections"`
		}
		if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
			t.Fatalf("decoding sections: %v", err)
		}
		wantCount := 10
		if wantHidden > 0 {
			wantCount = 11
		}
		if len(decoded.Sections) != wantCount {
			t.Errorf("section count = %d, want %d", len(decoded.Sections), wantCount)
		}
		seenWork, seenHidden := false, false
		for _, sec := range decoded.Sections {
			wantVersion := 1
			switch sec.Slug {
			case "work":
				seenWork = true
				wantVersion = wantWork
			case "hidden-notes":
				seenHidden = true
				if wantHidden == 0 {
					t.Errorf("hidden-notes section unexpectedly present")
				} else {
					wantVersion = wantHidden
				}
			}
			if sec.Version != wantVersion {
				t.Errorf("section %s version = %d, want %d", sec.Slug, sec.Version, wantVersion)
			}
		}
		if !seenWork {
			t.Errorf("work section missing from %s", payload)
		}
		if wantHidden > 0 && !seenHidden {
			t.Errorf("hidden-notes section missing from %s", payload)
		}
	}

	// 1. Default (view: "full", include_hidden: false)
	fullRes, err := aliceSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_profile", Arguments: map[string]any{}})
	if err != nil || fullRes.IsError {
		t.Fatalf("get_profile(default) = (%+v, %v)", fullRes, err)
	}
	fullJSON := validateOutput(t, fullRes)
	if !strings.Contains(fullJSON, `"view":"full"`) || !strings.Contains(fullJSON, `"Alice Example"`) {
		t.Fatalf("unexpected full response: %s", fullJSON)
	}
	if !strings.Contains(fullJSON, `"Cut batch runtime by 80%."`) || !strings.Contains(fullJSON, `"field_definitions"`) {
		t.Fatalf("expected highlights and field_definitions in full response: %s", fullJSON)
	}
	if strings.Contains(fullJSON, "Deleted Corp") || strings.Contains(fullJSON, "Bob Secret") {
		t.Fatalf("leaked deleted or foreign data: %s", fullJSON)
	}
	if strings.Contains(fullJSON, `"slug":"hidden-notes"`) {
		t.Fatalf("hidden section should be omitted when include_hidden=false: %s", fullJSON)
	}
	checkSectionVersions(t, fullJSON, 3, 0)

	// 2. view: "summary", include_hidden: true
	sumRes, err := aliceSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_profile",
		Arguments: map[string]any{"view": "summary", "include_hidden": true},
	})
	if err != nil || sumRes.IsError {
		t.Fatalf("get_profile(summary) = (%+v, %v)", sumRes, err)
	}
	sumJSON := validateOutput(t, sumRes)
	if !strings.Contains(sumJSON, `"view":"summary"`) || !strings.Contains(sumJSON, `"highlight_count":2`) {
		t.Fatalf("expected summary view with highlight_count=2: %s", sumJSON)
	}
	if !strings.Contains(sumJSON, `"slug":"hidden-notes"`) {
		t.Fatalf("expected hidden section when include_hidden=true: %s", sumJSON)
	}
	for _, forbidden := range []string{"Cut batch runtime by 80%.", "Led core telemetry platform.", "https://example.com/robotics", "field_definitions"} {
		if strings.Contains(sumJSON, forbidden) {
			t.Errorf("summary view must omit %q, got: %s", forbidden, sumJSON)
		}
	}
	checkSectionVersions(t, sumJSON, 3, 1)

	// 3. Bob sees only Bob's profile.
	bobSession := connectMCPClient(t, env.handler, bobToken)
	bobRes, err := bobSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_profile", Arguments: map[string]any{}})
	if err != nil || bobRes.IsError {
		t.Fatalf("bob get_profile = (%+v, %v)", bobRes, err)
	}
	bobJSON := validateOutput(t, bobRes)
	if !strings.Contains(bobJSON, "Bob Secret") || strings.Contains(bobJSON, "Alice Example") {
		t.Fatalf("bob isolation failed: %s", bobJSON)
	}

	// 4. Invalid inputs return isError=true with invalid_input and validate against the error branch of oneOf.
	for name, args := range map[string]map[string]any{
		"invalid view":      {"view": "compact"},
		"null view":         {"view": nil},
		"wrong view type":   {"view": 123},
		"null hidden":       {"include_hidden": nil},
		"wrong hidden type": {"include_hidden": "yes"},
		"unknown field":     {"extra": true},
	} {
		badRes, err := aliceSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_profile", Arguments: args})
		if err != nil {
			t.Fatalf("%s protocol error: %v", name, err)
		}
		if !badRes.IsError {
			t.Errorf("%s expected IsError=true", name)
		}
		badJSON := validateOutput(t, badRes)
		if !strings.Contains(badJSON, `"code":"invalid_input"`) {
			t.Errorf("%s expected invalid_input, got %s", name, badJSON)
		}
	}

	// 4b. Duplicate JSON keys in raw arguments are rejected with invalid_input.
	for name, rawCall := range map[string]string{
		"duplicate view":           `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"get_profile","arguments":{"view":"compact","view":"summary"}}}`,
		"duplicate include_hidden": `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"get_profile","arguments":{"include_hidden":true,"include_hidden":false}}}`,
	} {
		rw := postMCP(env.handler, aliceToken, rawCall, nil)
		if rw.Code != 200 || !strings.Contains(rw.Body.String(), `"isError":true`) || !strings.Contains(rw.Body.String(), `"code":"invalid_input"`) {
			t.Errorf("%s: status=%d body=%s, want 200 isError invalid_input", name, rw.Code, rw.Body.String())
		}
	}

	// 5. Logs must never contain profile text.
	if strings.Contains(env.logs.String(), "Cut batch runtime") || strings.Contains(env.logs.String(), "Alice Example") {
		t.Fatalf("MCP logs leaked profile content: %s", env.logs.String())
	}

	// Silence unused import check when running before implementation compiles.
	_ = mcptransport.Config{}
}
