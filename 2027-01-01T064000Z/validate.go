package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: validate <docs/contracts dir>\n")
		os.Exit(2)
	}
	contractsDir := os.Args[1]
	schemasDir := filepath.Join(contractsDir, "schemas")
	fixturesDir := filepath.Join(contractsDir, "fixtures")

	loader := func(uri *url.URL) (*jsonschema.Schema, error) {
		name := filepath.Base(uri.Path)
		raw, err := os.ReadFile(filepath.Join(schemasDir, name))
		if err != nil {
			return nil, fmt.Errorf("loading schema %s: %w", name, err)
		}
		var s jsonschema.Schema
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("parsing schema %s: %w", name, err)
		}
		return &s, nil
	}

	resolve := func(schemaFile string) *jsonschema.Resolved {
		raw, err := os.ReadFile(filepath.Join(schemasDir, schemaFile))
		if err != nil {
			fatalf("read %s: %v", schemaFile, err)
		}
		var s jsonschema.Schema
		if err := json.Unmarshal(raw, &s); err != nil {
			fatalf("unmarshal %s: %v", schemaFile, err)
		}
		res, err := s.Resolve(&jsonschema.ResolveOptions{BaseURI: "https://chitragupta.local/schemas/" + schemaFile, Loader: loader})
		if err != nil {
			fatalf("resolve %s: %v", schemaFile, err)
		}
		return res
	}

	resolveDef := func(schemaFile, defName string) *jsonschema.Resolved {
		refSchema := &jsonschema.Schema{Ref: schemaFile + "#/$defs/" + defName}
		res, err := refSchema.Resolve(&jsonschema.ResolveOptions{BaseURI: "https://chitragupta.local/schemas/_wrapper.json", Loader: loader})
		if err != nil {
			fatalf("resolve %s#/$defs/%s: %v", schemaFile, defName, err)
		}
		return res
	}

	loadJSON := func(rel string) any {
		raw, err := os.ReadFile(filepath.Join(fixturesDir, rel))
		if err != nil {
			fatalf("read fixture %s: %v", rel, err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			fatalf("parse fixture %s: %v", rel, err)
		}
		return v
	}

	checkValid := func(label string, res *jsonschema.Resolved, v any) {
		if err := res.Validate(v); err != nil {
			fatalf("FAIL %s: %v", label, err)
		}
		fmt.Printf("PASS %s\n", label)
	}

	checkInvalid := func(label string, res *jsonschema.Resolved, v any) {
		if err := res.Validate(v); err == nil {
			fatalf("FAIL %s: expected validation error, got nil", label)
		}
		fmt.Printf("PASS %s (rejected as expected)\n", label)
	}

	clContentSchema := resolve("cover-letter-content.v1.schema.json")
	clTemplateDataSchema := resolve("template-data.v1.cover-letter.data.schema.json")
	themeSchema := resolve("template-data.v1.theme.schema.json")
	saveInputSchema := resolve("save_cover_letter.v1.input.schema.json")
	saveResultSchema := resolveDef("save_cover_letter.v1.outputs.schema.json", "save_cover_letter_result")
	errorSchema := resolveDef("save_cover_letter.v1.outputs.schema.json", "error")
	getDocSchema := resolveDef("save_resume.v1.outputs.schema.json", "revision_detail")

	clCreate := loadJSON("cover-letter-content.v1/create.json")
	checkValid("cover-letter-content.v1/create.json", clContentSchema, clCreate)
	checkValid("cover-letter-content.v1/minimal.json", clContentSchema, loadJSON("cover-letter-content.v1/minimal.json"))
	checkValid("template-data.v1/cover-letter-data.json", clTemplateDataSchema, loadJSON("template-data.v1/cover-letter-data.json"))
	checkValid("template-data.v1/cover-letter-theme.json", themeSchema, loadJSON("template-data.v1/cover-letter-theme.json"))
	checkValid("save_cover_letter/create.json", saveInputSchema, loadJSON("save_cover_letter/create.json"))
	checkValid("save_cover_letter/append.json", saveInputSchema, loadJSON("save_cover_letter/append.json"))
	checkValid("save_cover_letter/create.result.json", saveResultSchema, loadJSON("save_cover_letter/create.result.json"))
	checkValid("save_resume.v1.outputs revision_detail with cover-letter content", getDocSchema, map[string]any{
		"id":                         "01960a40-3000-7000-8000-000000000911",
		"version":                    1,
		"content_schema_version":     1,
		"template":                   map[string]any{"id": "01960a3f-1000-7000-8000-000000000a02", "version": 1},
		"source_profile_revision_id": nil,
		"created_by":                 "agent",
		"api_token_id":               "01960a3e-c000-7e00-8000-000000000501",
		"api_token_name":             "Claude Code - Workstation",
		"created_at":                 "2026-12-31T15:00:00Z",
		"content":                    clCreate,
		"theme":                      loadJSON("template-data.v1/cover-letter-theme.json"),
	})

	scopeFixture := loadJSON("save_cover_letter/scope-refusal.json").(map[string]any)
	toolRefusal := scopeFixture["tool_call_read_token_refusal"].(map[string]any)["response"].(map[string]any)
	checkValid("save_cover_letter/scope-refusal.json (tool error)", errorSchema, toolRefusal["structuredContent"])
	for _, key := range []string{"prompt_get_read_token_refusal", "prompt_get_tailoring_token_refuses_improve_profile"} {
		pe := scopeFixture[key].(map[string]any)["jsonrpc_error"].(map[string]any)
		if pe["code"].(float64) != -32003 {
			fatalf("%s: expected jsonrpc code -32003, got %v", key, pe["code"])
		}
		checkValid("save_cover_letter/scope-refusal.json ("+key+")", errorSchema, pe["data"])
	}

	bCreate := loadJSON("browser_documents/cover-letter-create.request.json").(map[string]any)
	if bCreate["kind"] != "cover_letter" || bCreate["content"].(map[string]any)["markdown"].(string) == "" {
		fatalf("browser cover-letter-create.request.json invalid")
	}
	fmt.Println("PASS browser_documents/cover-letter-create.request.json")

	bPreview := loadJSON("browser_documents/cover-letter-preview.request.json").(map[string]any)
	if bPreview["kind"] != "cover_letter" || bPreview["draft_id"].(string) == "" {
		fatalf("browser cover-letter-preview.request.json invalid")
	}
	fmt.Println("PASS browser_documents/cover-letter-preview.request.json")

	bErr := loadJSON("browser_documents/cover-letter-invalid-markdown.error.json").(map[string]any)
	checkValid("browser_documents/cover-letter-invalid-markdown.error.json", errorSchema, map[string]any{"error": bErr})

	rej := loadJSON("cover-letter-content.v1/rejected-cases.json").(map[string]any)
	cases := rej["cases"].([]any)
	if len(cases) != 24 {
		fatalf("expected 24 rejected cases, got %d", len(cases))
	}
	for _, rawCase := range cases {
		c := rawCase.(map[string]any)
		name := c["name"].(string)
		md := c["markdown"].(string)
		line := int(c["expected_line"].(float64))
		msg := c["expected_message"].(string)
		lines := strings.Split(md, "\n")
		if line < 1 || line > len(lines) {
			fatalf("rejected case %s: expected_line %d out of range 1..%d", name, line, len(lines))
		}
		wantPrefix := fmt.Sprintf("line %d: ", line)
		if !strings.HasPrefix(msg, wantPrefix) {
			fatalf("rejected case %s: message %q does not start with %q", name, msg, wantPrefix)
		}
	}
	fmt.Printf("PASS cover-letter-content.v1/rejected-cases.json (%d cases verified)\n", len(cases))

	checkInvalid("negative: save_cover_letter both document_id and base_document_id", saveInputSchema, map[string]any{
		"schema_version":   1,
		"document_id":      "01960a40-2000-7000-8000-000000000811",
		"expected_version": 1,
		"base_document_id": "01960a40-2000-7000-8000-000000000812",
		"title":            "Bad",
		"markdown":         "Body.",
	})
	checkInvalid("negative: save_cover_letter missing title on create", saveInputSchema, map[string]any{
		"schema_version": 1,
		"markdown":       "Body.",
	})
	wrapLink := func(u string) map[string]any {
		return map[string]any{
			"content_schema_version": 1,
			"document":               map[string]any{"title": "T", "company": "", "role": ""},
			"markdown":               "[x](" + u + ")",
			"front_matter":           map[string]any{},
			"blocks": []any{
				map[string]any{
					"type": "paragraph",
					"inlines": []any{
						map[string]any{
							"type":  "link",
							"label": []any{map[string]any{"type": "text", "text": "x"}},
							"url":   u,
						},
					},
				},
			},
		}
	}
	checkInvalid("negative: javascript link rejected", clContentSchema, wrapLink("javascript:alert(1)"))
	checkInvalid("negative: hostless https:///path rejected", clContentSchema, wrapLink("https:///path"))
	checkInvalid("negative: port-only https://:443/path rejected", clContentSchema, wrapLink("https://:443/path"))
	checkInvalid("negative: control char in link rejected", clContentSchema, wrapLink("https://acme.example/\x01bad"))
	checkInvalid("negative: C1 control char in link rejected", clContentSchema, wrapLink("https://acme.example/\u0080bad"))
	checkInvalid("negative: C1 control char in sender_email rejected", clContentSchema, map[string]any{
		"content_schema_version": 1,
		"document":               map[string]any{"title": "T", "company": "", "role": ""},
		"markdown":               "Body.",
		"front_matter":           map[string]any{"sender_email": "a\u0080@acme.example"},
		"blocks":                 []any{map[string]any{"type": "paragraph", "inlines": []any{map[string]any{"type": "text", "text": "Body."}}}},
	})
	checkInvalid("negative: 7-line address rejected", clContentSchema, map[string]any{
		"content_schema_version": 1,
		"document":               map[string]any{"title": "T", "company": "", "role": ""},
		"markdown":               "Body.",
		"front_matter":           map[string]any{"recipient_address": "1\n2\n3\n4\n5\n6\n7"},
		"blocks":                 []any{map[string]any{"type": "paragraph", "inlines": []any{map[string]any{"type": "text", "text": "Body."}}}},
	})
	checkInvalid("negative: depth-4 inline nesting rejected", clContentSchema, map[string]any{
		"content_schema_version": 1,
		"document":               map[string]any{"title": "T", "company": "", "role": ""},
		"markdown":               "Body.",
		"front_matter":           map[string]any{},
		"blocks": []any{
			map[string]any{
				"type": "paragraph",
				"inlines": []any{
					map[string]any{
						"type": "bold",
						"children": []any{
							map[string]any{
								"type": "italic",
								"children": []any{
									map[string]any{
										"type": "link",
										"url":  "https://acme.example",
										"label": []any{
											map[string]any{
												"type":     "bold",
												"children": []any{map[string]any{"type": "text", "text": "too deep"}},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	})
	checkInvalid("negative: unknown front_matter key rejected", clContentSchema, map[string]any{
		"content_schema_version": 1,
		"document":               map[string]any{"title": "T", "company": "", "role": ""},
		"markdown":               "Body.",
		"front_matter":           map[string]any{"bogus": "val"},
		"blocks":                 []any{map[string]any{"type": "paragraph", "inlines": []any{map[string]any{"type": "text", "text": "Body."}}}},
	})

	fmt.Println("\nALL CONTRACT SCHEMA AND FIXTURE CHECKS PASSED")
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
