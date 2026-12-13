// Validates the CHIT-23 contract fixtures with github.com/google/jsonschema-go (the MCP SDK's validator),
// draft 2020-12, including negative cases.
package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"

	"github.com/google/jsonschema-go/jsonschema"
)

var schemasDir, fixturesDir string

func load(u *url.URL) (*jsonschema.Schema, error) {
	b, err := os.ReadFile(filepath.Join(schemasDir, path.Base(u.Path)))
	if err != nil {
		return nil, err
	}
	var s jsonschema.Schema
	return &s, json.Unmarshal(b, &s)
}

func resolver(ref string) *jsonschema.Resolved {
	root := &jsonschema.Schema{Ref: ref}
	rs, err := root.Resolve(&jsonschema.ResolveOptions{BaseURI: "file:///schemas/root.json", Loader: load})
	if err != nil {
		fmt.Println("FAIL resolve", ref, err)
		os.Exit(1)
	}
	return rs
}

func fixture(p string) any {
	b, err := os.ReadFile(filepath.Join(fixturesDir, p))
	if err != nil {
		panic(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		panic(err)
	}
	return v
}

// clone deep-copies a decoded JSON value.
func clone(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

func obj(v any, keys ...any) map[string]any {
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			v = v.(map[string]any)[k]
		case int:
			v = v.([]any)[k]
		}
	}
	return v.(map[string]any)
}

var failed bool

func expect(rs *jsonschema.Resolved, name string, v any, valid bool) {
	err := rs.Validate(v)
	ok := (err == nil) == valid
	if !ok {
		failed = true
	}
	status := map[bool]string{true: "PASS", false: "FAIL"}[ok]
	want := map[bool]string{true: "valid", false: "rejected"}[valid]
	msg := ""
	if !ok && err != nil {
		msg = ": " + err.Error()
	}
	fmt.Printf("%s %s is %s%s\n", status, name, want, msg)
}

func main() {
	schemasDir, fixturesDir = os.Args[1], os.Args[2]
	input := resolver("save_resume.v1.input.schema.json")
	content := resolver("resume-content.v1.schema.json")
	data := resolver("template-data.v1.data.schema.json")
	theme := resolver("template-data.v1.theme.schema.json")
	out := func(d string) *jsonschema.Resolved { return resolver("save_resume.v1.outputs.schema.json#/$defs/" + d) }

	for _, f := range []string{"create", "append", "copy"} {
		expect(input, "save_resume/"+f+".json", fixture("save_resume/"+f+".json"), true)
		expect(out("save_resume_result"), "save_resume/"+f+".result.json", fixture("save_resume/"+f+".result.json"), true)
	}
	expect(content, "resume-content.v1/create.json", fixture("resume-content.v1/create.json"), true)
	expect(content, "resume-content.v1/append.json", fixture("resume-content.v1/append.json"), true)
	expect(data, "template-data.v1/data.json", fixture("template-data.v1/data.json"), true)
	expect(theme, "template-data.v1/theme.json", fixture("template-data.v1/theme.json"), true)
	expect(out("list_documents_result"), "documents/list_documents.result.json", fixture("documents/list_documents.result.json"), true)
	expect(out("get_document_result"), "documents/get_document.result.json", fixture("documents/get_document.result.json"), true)

	both := clone(fixture("save_resume/append.json"))
	obj(both)["base_document_id"] = "01960a40-2000-7000-8000-000000000801"
	expect(input, "both target IDs", both, false)
	noVersion := clone(fixture("save_resume/append.json"))
	delete(obj(noVersion), "expected_version")
	expect(input, "document_id without expected_version", noVersion, false)
	versionOnly := clone(fixture("save_resume/create.json"))
	obj(versionOnly)["expected_version"] = 1
	expect(input, "expected_version without document_id", versionOnly, false)
	noTitle := clone(fixture("save_resume/create.json"))
	delete(obj(noTitle), "title")
	expect(input, "create without title", noTitle, false)
	v2 := clone(fixture("save_resume/create.json"))
	obj(v2)["schema_version"] = 2
	expect(input, "schema_version 2", v2, false)
	unknown := clone(fixture("save_resume/create.json"))
	obj(unknown)["template_id"] = "x"
	expect(input, "unknown top-level key", unknown, false)
	badKey := clone(fixture("save_resume/create.json"))
	obj(badKey)["idempotency_key"] = "has space"
	expect(input, "bad idempotency_key", badKey, false)
	padded := clone(fixture("save_resume/create.json"))
	obj(padded)["title"] = "  " + string(make([]byte, 0)) + "Acme Corp - Senior Data Engineer  "
	expect(input, "title with outer spaces (length checked after trimming, by the app)", padded, true)

	noDoc := clone(fixture("resume-content.v1/create.json"))
	delete(obj(noDoc), "document")
	expect(content, "content without frozen document metadata", noDoc, false)

	nullRequired := clone(fixture("template-data.v1/data.json"))
	obj(nullRequired, "sections", 0, "entries", 0, "fields")["position"] = nil
	expect(data, "data.json with a null required field", nullRequired, false)
	nullOptional := clone(fixture("template-data.v1/data.json"))
	obj(nullOptional, "sections", 0, "entries", 0, "fields")["location"] = nil
	expect(data, "data.json with a null optional field", nullOptional, true)
	skillHighlights := clone(fixture("template-data.v1/data.json"))
	obj(skillHighlights, "sections", 1, "entries", 0)["highlights"] = []any{"x"}
	expect(data, "data.json with highlights on a skill entry", skillHighlights, false)
	missingKey := clone(fixture("template-data.v1/data.json"))
	delete(obj(missingKey, "sections", 0, "entries", 0, "fields"), "url")
	expect(data, "data.json entry missing a definition key", missingKey, false)
	emptyString := clone(fixture("template-data.v1/data.json"))
	obj(emptyString, "basics")["phone"] = ""
	expect(data, "data.json with an empty string", emptyString, false)

	upper := clone(fixture("template-data.v1/theme.json"))
	obj(upper, "colors")["text"] = "#1A1A1A"
	expect(theme, "theme with uppercase hex", upper, false)
	noLayout := clone(fixture("template-data.v1/theme.json"))
	delete(obj(noLayout), "layout")
	expect(theme, "theme missing layout", noLayout, false)

	extra := clone(fixture("documents/get_document.result.json"))
	obj(extra, "revision")["extra"] = 1
	expect(out("get_document_result"), "get_document with an extra revision key", extra, false)

	if failed {
		os.Exit(1)
	}
}
