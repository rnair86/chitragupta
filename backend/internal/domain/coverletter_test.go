package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

const coverFixtures = "../../../docs/contracts/fixtures/cover-letter-content.v1/"

func readCoverFixture(t testing.TB, name string, into any) []byte {
	t.Helper()
	raw, err := os.ReadFile(coverFixtures + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParseCoverLetterFixtures(t *testing.T) {
	for _, name := range []string{"create.json", "minimal.json"} {
		t.Run(name, func(t *testing.T) {
			var in struct {
				Document ContentDocument `json:"document"`
				Markdown string          `json:"markdown"`
			}
			raw := readCoverFixture(t, name, &in)
			want, err := canonicalJSON(json.RawMessage(raw))
			if err != nil {
				t.Fatal(err)
			}
			for ending, markdown := range map[string]string{
				"lf": in.Markdown, "crlf": strings.ReplaceAll(in.Markdown, "\n", "\r\n"), "cr": strings.ReplaceAll(in.Markdown, "\n", "\r"),
			} {
				content, err := ParseCoverLetter(markdown, in.Document, "markdown")
				if err != nil {
					t.Fatalf("%s: %v", ending, err)
				}
				got, err := EncodeCoverLetterContent(content)
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Fatalf("%s:\ngot  %s\nwant %s", ending, got, want)
				}
				decoded, err := DecodeCoverLetterContent([]byte(got), 1)
				if err != nil {
					t.Fatalf("decode: %v", err)
				}
				if again, _ := EncodeCoverLetterContent(decoded); again != got {
					t.Fatalf("round trip changed:\n%s\n%s", got, again)
				}
			}
		})
	}
}

// assertRejected requires the coded invalid_input error with exactly this detail message.
func assertRejected(t *testing.T, markdown, message string) {
	t.Helper()
	_, err := ParseCoverLetter(markdown, ContentDocument{Title: "t"}, "content.markdown")
	var coded *Error
	if !errors.As(err, &coded) || !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("%q: got %v, want invalid_input %q", markdown, err, message)
	}
	if coded.Code != "invalid_input" || len(coded.Details) != 1 {
		t.Fatalf("%q: got %+v", markdown, coded)
	}
	if got := coded.Details[0]; got.Field != "content.markdown" || got.Message != message {
		t.Fatalf("%q: got %q %q, want %q", markdown, got.Field, got.Message, message)
	}
}

func TestParseCoverLetterRejectedFixtures(t *testing.T) {
	var file struct {
		Cases []struct {
			Name     string `json:"name"`
			Markdown string `json:"markdown"`
			Message  string `json:"expected_message"`
		} `json:"cases"`
	}
	readCoverFixture(t, "rejected-cases.json", &file)
	if len(file.Cases) != 24 {
		t.Fatalf("got %d cases, want 24", len(file.Cases))
	}
	for _, tc := range file.Cases {
		t.Run(tc.Name, func(t *testing.T) { assertRejected(t, tc.Markdown, tc.Message) })
	}
}

func TestParseCoverLetterRejects(t *testing.T) {
	front := func(lines string) string { return "---\n" + lines + "\n---\nBody." }
	long := func(n int) string { return strings.Repeat("é", n) }
	const (
		heading  = "headings are not supported in cover letters"
		rule     = "horizontal rules are not supported in cover letters"
		table    = "tables are not supported in cover letters"
		html     = "raw HTML is not supported in cover letters"
		code     = "code blocks are not supported in cover letters"
		inline   = "inline code is not supported in cover letters"
		image    = "images are not supported in cover letters"
		nested   = "nested lists are not supported in cover letters"
		scheme   = "link URL must use http, https, or mailto"
		badURL   = "link URL is not valid"
		email    = "'sender_email' must be a valid email address"
		bold     = "unclosed bold emphasis"
		italic   = "unclosed italic emphasis"
		open     = "unclosed link"
		noURL    = "link is missing a URL"
		twoBold  = "nested bold emphasis is not supported"
		twoItal  = "nested italic emphasis is not supported"
		twoLinks = "nested links are not supported"
	)
	tests := []struct {
		markdown string
		line     int
		reason   string
	}{
		{"", 1, "cover letter body is required"},
		{"\n\n", 1, "cover letter body is required"},
		{"---\n---", 2, "cover letter body is required"},
		{"Title\n===", 1, heading},
		{"Intro.\n\nTwo line\nheading\n--", 3, heading},
		{"##", 1, heading},
		{"A.\n\n* * *", 3, rule},
		{"___", 1, rule},
		{"| a |", 1, table},
		{"a | b\n--|--", 1, table},
		{"Intro.\nName\n| --- |", 2, table},
		{"a <!-- b -->", 1, html},
		{"a </p>", 1, html},
		{"~~~", 1, code},
		{"\tcode", 1, code},
		{"one\ntwo `x`", 2, inline},
		{"\\`", 1, inline},
		{"[a](https://x.test/`)", 1, inline},
		{"[a](https://x.test/<b)", 1, html},
		{"![x]", 1, image},
		{"  - indented", 1, nested},
		{"1. a\n  1. b", 2, nested},
		{"- ", 1, "list items must not be empty"},
		{"a\nb **c\nd", 2, bold},
		{"a\n\nfine\n*broken", 4, italic},
		{"_id field", 1, italic},
		{"**a*", 1, bold},
		{"***a", 1, bold},
		{"**a\n*b", 1, bold},
		{"a `x`\n" + long(10000), 1, inline},
		{"**a\n" + long(10000) + "\nb**", 2, "a paragraph or list item has at most 10000 characters"},
		{"**a\n" + long(10000), 1, bold},
		{long(10001) + "\n`x`", 1, "a paragraph or list item has at most 10000 characters"},
		{long(10001) + "\n# h", 1, "a paragraph or list item has at most 10000 characters"},
		{"- a\n  10000. b", 2, nested},
		{"[a](https://x.test/?q=%zz)", 1, badURL},
		{"**a _b** c_", 1, bold},
		{"**a\n# b", 1, bold},
		{"- ok\n- **no", 2, bold},
		{"**a **b** c**", 1, twoBold},
		{"*a _b_ c*", 1, twoItal},
		{"**_[**x**](https://x.test)_**", 1, twoBold},
		{"***[*x*](https://x.test)***", 1, twoItal},
		{"[a [b](https://x.test)](https://x.test)", 1, twoLinks},
		{"one\n[a", 2, open},
		{"[a](https://x.test", 1, open},
		{"[a] (https://x.test)", 1, noURL},
		{"[a]", 1, noURL},
		{"[a]( )", 1, noURL},
		{"[](https://x.test)", 1, "link label must not be empty"},
		{"one\ntwo [a](ftp://x.test)", 2, scheme},
		{"[a](/relative)", 1, scheme},
		{"[a](https:x)", 1, badURL},
		{"[a](https://)", 1, badURL},
		{"[a](https://:80/)", 1, badURL},
		{"[a](https://user@x.test)", 1, badURL},
		{"[a](https://x test)", 1, badURL},
		{"[a](https://x.test/\u0085)", 1, badURL},
		{"[a](https://x.test/\u00a0b)", 1, badURL},
		{"[a](https://x.test/%zz)", 1, badURL},
		{"[a](http://[::1)", 1, badURL},
		{"[a](http://[not-ip]/)", 1, badURL},
		{"[a](mailto:@x.test)", 1, badURL},
		{"[a](mailto:a@)", 1, badURL},
		{"[a](mailto:a@b@c)", 1, badURL},
		{"[a](https://x.test/" + strings.Repeat("a", 2040) + ")", 1, badURL},
		{front(": v"), 2, "empty field name before ':'"},
		{front("# note"), 2, "expected 'key: value'"},
		{front("date:\nrecipient_org: a\ndate: b"), 4, "duplicate front matter field 'date'"},
		{front("sender_address: >-"), 2, "remove YAML block marker from 'sender_address' (use indented continuation lines for address fields)"},
		{front("sender_email: a b@x.test"), 2, email},
		{front("sender_email: a\u0085b@x.test"), 2, email},
		{front("sender_email: @x.test"), 2, email},
		{front("sender_email: a@"), 2, email},
		{front("sender_email: a@b@c"), 2, email},
		{front("sender_monogram: ABCDE"), 2, "'sender_monogram' must be at most 4 characters"},
		{front("subject: " + long(201)), 2, "'subject' must be at most 200 characters"},
		{front("sender_address:" + strings.Repeat("\n a", 7)), 9, "'sender_address' must be at most 6 lines"},
		{front("recipient_address: " + long(499) + "\n a"), 3, "'recipient_address' must be at most 500 characters"},
		{strings.Repeat("a\n\n", 100) + "a", 201, "a cover letter has at most 100 blocks"},
		{strings.Repeat("- a\n", 51), 51, "a list has at most 50 items"},
		{"- " + long(10001), 1, "a paragraph or list item has at most 10000 characters"},
		{long(9999) + "\nb", 2, "a paragraph or list item has at most 10000 characters"},
	}
	for i, tc := range tests {
		t.Run(fmt.Sprintf("%d %s", i, tc.reason), func(t *testing.T) {
			assertRejected(t, tc.markdown, fmt.Sprintf("line %d: %s", tc.line, tc.reason))
		})
	}
}

// Past the length limit the rest of the block is still read, to learn whether earlier delimiters close.
func TestParseCoverLetterOverLongBlockReportsEarliestError(t *testing.T) {
	over := "**a\n" + strings.Repeat("b", 10000) + "\n"
	const tooLong = "line 2: a paragraph or list item has at most 10000 characters"
	for _, later := range []string{
		"`x`", "<b>", "![x](y)", "[a]", "[a](ftp://x.test)", "[a](https://x.test/`)", "*c _d *e* f_ g*", "[[[",
	} {
		assertRejected(t, over+later, "line 1: unclosed bold emphasis")
		assertRejected(t, over+later+" h**", tooLong)
	}
	assertRejected(t, over+"**c **d** e", tooLong)
	// A later link is skipped whole, so emphasis marks in its URL change nothing.
	assertRejected(t, over+"[a] [y](https://x.test/**)", "line 1: unclosed bold emphasis")
	assertRejected(t, over+"[a] [y](https://x.test/**) h**", tooLong)
	assertRejected(t, over+"h** "+strings.Repeat("[a](", 5000)+strings.Repeat(")", 5000), tooLong)
	assertRejected(t, over+"[broken] [ok](https://example.test/*a) h**", tooLong)
	// The limit wins over an unclosed delimiter on the line that crosses it.
	assertRejected(t, strings.Repeat("b", 10000)+" *c", "line 1: a paragraph or list item has at most 10000 characters")
	// Failed links must not each rescan the rest of the block.
	assertRejected(t, over+"h** "+strings.Repeat("[", 40000), tooLong)
}

func TestParseCoverLetterAcceptsUpperBounds(t *testing.T) {
	block := strings.Repeat("\u00e9", 10000)
	full := strings.Repeat(strings.Repeat("a", 9998)+"\n\n", 6)
	full += strings.Repeat("a", 65536-len(full))
	for name, markdown := range map[string]string{
		"paragraph":         block,
		"joined paragraph":  block[:len(block)/2] + "\n" + block[:len(block)/2-2],
		"list item":         "- " + block,
		"65536 bytes":       full,
		"100 blocks":        strings.Repeat("a\n\n", 100),
		"50 items":          strings.Repeat("- a\n", 50),
		"bold across lines": "**a\nb**",
	} {
		if _, err := ParseCoverLetter(markdown, ContentDocument{Title: "t"}, "markdown"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseCoverLetterWholeInputLimits(t *testing.T) {
	assertRejected(t, strings.Repeat("a", 65537), "must be at most 65536 bytes")
	assertRejected(t, "a\xff", "must be valid UTF-8")
}

// render writes inline nodes compactly: b(..) bold, i(..) italic, a(..|url) link.
func render(nodes []CoverLetterInline) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(n.Text)
		case "link":
			fmt.Fprintf(&b, "a(%s|%s)", render(n.Label), n.URL)
		default:
			fmt.Fprintf(&b, "%c(%s)", n.Type[0], render(n.Children))
		}
	}
	return b.String()
}

func renderBlocks(blocks []CoverLetterBlock) string {
	var out []string
	for _, block := range blocks {
		switch block.Type {
		case "paragraph":
			out = append(out, "p:"+render(block.Inlines))
		default:
			var items []string
			for _, item := range block.Items {
				items = append(items, render(item.Inlines))
			}
			kind := "ul"
			if block.Type == "numbered_list" {
				kind = fmt.Sprintf("ol%d", block.Start)
			}
			out = append(out, kind+":"+strings.Join(items, ";"))
		}
	}
	return strings.Join(out, " / ")
}

func TestParseCoverLetterBlocksAndInlines(t *testing.T) {
	for markdown, want := range map[string]string{
		"  one  \n\ttwo":                  "p:one two",
		"a\n- b\n* c\n3. d\n4. e\nf":      "p:a / ul:b;c / ol3:d;e / p:f",
		"0. a":                            "p:0. a",
		"10000. a":                        "p:10000. a",
		"-a":                              "p:-a",
		"- a\n    b":                      "ul:a / p:b",
		`\* \_ \[ \] \\ \x`:               `p:* _ [ ] \ \x`,
		"2 * 3 and a_ b and x*":           "p:2 * 3 and a_ b and x*",
		"__init__ snake_case_name ****":   "p:__init__ snake_case_name ****",
		"é_ü_ñ a < b <3 ] !":              "p:é_ü_ñ a < b <3 ] !",
		"**a** *b* _c_":                   "p:b(a) i(b) i(c)",
		"**a\nb**":                        "p:b(a b)",
		"***a***":                         "p:b(i(a))",
		"***a** b*":                       "p:i(b(a) b)",
		"***a* b**":                       "p:b(i(a) b)",
		"**a *b***":                       "p:b(a i(b))",
		"*a **b***":                       "p:i(a b(b))",
		"[**a** _b_](HTTPS://x.test/(1))": "p:a(b(a) i(b)|HTTPS://x.test/(1))",
		"**_[x](http://[::1]:80/p)_**":    "p:b(i(a(x|http://[::1]:80/p)))",
		"[a](MailTo:a@x.test)":            "p:a(a|MailTo:a@x.test)",
		"a ! b \\* c":                     "p:a ! b * c",
		"[a]( https://x.test )":           "p:a(a|https://x.test)",
		"*a**":                            "p:i(a)*",
	} {
		content, err := ParseCoverLetter(markdown, ContentDocument{Title: "t"}, "markdown")
		if err != nil {
			t.Errorf("%q: %v", markdown, err)
			continue
		}
		if got := renderBlocks(content.Blocks); got != want {
			t.Errorf("%q: got %s, want %s", markdown, got, want)
		}
	}
}

func TestParseCoverLetterFrontMatter(t *testing.T) {
	markdown := "---\n\nsender_name:   A: \"B\" #1 \\x  \nsubject:\n\nrecipient_address:\n\n  One: ---\n\n\tTwo  \nsender_address: Zero\n  One\n---\nBody."
	content, err := ParseCoverLetter(markdown, ContentDocument{Title: "t"}, "markdown")
	if err != nil {
		t.Fatal(err)
	}
	want := CoverLetterFrontMatter{SenderName: `A: "B" #1 \x`, RecipientAddress: "One: ---\nTwo", SenderAddress: "Zero\nOne"}
	if content.FrontMatter != want {
		t.Fatalf("got %+v", content.FrontMatter)
	}
	if content.Markdown != markdown {
		t.Fatalf("markdown changed: %q", content.Markdown)
	}
}

func TestDecodeCoverLetterContentRejects(t *testing.T) {
	const text = `{"type":"text","text":"a"}`
	para := func(inlines string) string { return `[{"type":"paragraph","inlines":[` + inlines + `]}]` }
	body := func(version, document, markdown, front, blocks string) string {
		return fmt.Sprintf(`{"content_schema_version":%s,"document":%s,"markdown":%s,"front_matter":%s,"blocks":%s}`,
			version, document, markdown, front, blocks)
	}
	const doc = `{"title":"t","company":"","role":""}`
	withBlocks := func(blocks string) string { return body("1", doc, `"a"`, `{}`, blocks) }
	withFront := func(front string) string { return body("1", doc, `"a"`, front, para(text)) }
	bold := func(children string) string { return `{"type":"bold","children":[` + children + `]}` }
	italic := func(children string) string { return `{"type":"italic","children":[` + children + `]}` }
	link := func(label, url string) string { return `{"type":"link","label":[` + label + `],"url":"` + url + `"}` }
	list := func(kind, extra string, n int) string {
		items := strings.TrimSuffix(strings.Repeat(`{"inlines":[`+text+`]},`, n), ",")
		return `[{"type":"` + kind + `"` + extra + `,"items":[` + items + `]}]`
	}

	canonical := func(raw string) []byte {
		out, err := canonicalJSON(json.RawMessage(raw))
		if err != nil {
			return []byte(raw)
		}
		return out
	}
	base := string(canonical(withBlocks(para(text))))
	for name, raw := range map[string]string{
		"key order":     withBlocks(para(text)),
		"whitespace":    base + "\n",
		"duplicate key": strings.Replace(base, `"front_matter":{}`, `"front_matter":{"date":"a","date":"b"}`, 1),
		"invalid UTF-8": strings.Replace(base, `"markdown":"a"`, "\"markdown\":\"\xff\"", 1),
	} {
		_, err := DecodeCoverLetterContent([]byte(raw), 1)
		var coded *Error
		if !errors.As(err, &coded) || coded.Code != "internal_error" {
			t.Errorf("%s: got %v, want internal_error", name, err)
		}
	}
	if _, err := DecodeCoverLetterContent(canonical(withBlocks(para(text))), 1); err != nil {
		t.Fatalf("the base document must decode: %v", err)
	}
	for name, raw := range map[string]string{
		"not json":             `{`,
		"not an object":        `[]`,
		"trailing data":        withBlocks(para(text)) + `{}`,
		"version 2":            body("2", doc, `"a"`, `{}`, para(text)),
		"version string":       body(`"1"`, doc, `"a"`, `{}`, para(text)),
		"extra key":            strings.Replace(withBlocks(para(text)), `{`, `{"x":1,`, 1),
		"key case":             strings.Replace(withBlocks(para(text)), `"markdown"`, `"Markdown"`, 1),
		"no front matter":      strings.Replace(withBlocks(para(text)), `"front_matter":{},`, ``, 1),
		"null front matter":    withFront(`null`),
		"no document":          strings.Replace(withBlocks(para(text)), `"document":`+doc+`,`, ``, 1),
		"empty title":          body("1", `{"title":"","company":"","role":""}`, `"a"`, `{}`, para(text)),
		"long company":         body("1", `{"title":"t","company":"`+strings.Repeat("a", 201)+`","role":""}`, `"a"`, `{}`, para(text)),
		"long role":            body("1", `{"title":"t","company":"","role":"`+strings.Repeat("a", 201)+`"}`, `"a"`, `{}`, para(text)),
		"empty markdown":       body("1", doc, `""`, `{}`, para(text)),
		"long markdown":        body("1", doc, `"`+strings.Repeat("a", 65537)+`"`, `{}`, para(text)),
		"unknown front key":    withFront(`{"x":"a"}`),
		"empty front value":    withFront(`{"date":""}`),
		"long front value":     withFront(`{"sender_monogram":"ABCDE"}`),
		"multiline single key": withFront(`{"date":"a\nb"}`),
		"carriage return":      withFront(`{"sender_address":"a\rb"}`),
		"blank address line":   withFront(`{"sender_address":"a\n\nb"}`),
		"seven address lines":  withFront(`{"sender_address":"a\na\na\na\na\na\na"}`),
		"bad email":            withFront(`{"sender_email":"a"}`),
		"blank value":          withFront(`{"subject":"   "}`),
		"untrimmed line":       withFront(`{"sender_address":"a\n b"}`),
		"markdown with CR":     body("1", doc, `"a\r\nb"`, `{}`, para(text)),
		"adjacent text":        withBlocks(para(text + "," + text)),
		"no blocks":            withBlocks(`[]`),
		"null blocks":          withBlocks(`null`),
		"101 blocks":           withBlocks("[" + strings.TrimSuffix(strings.Repeat(strings.Trim(para(text), "[]")+",", 101), ",") + "]"),
		"unknown block":        withBlocks(`[{"type":"heading","inlines":[` + text + `]}]`),
		"paragraph with items": withBlocks(`[{"type":"paragraph","inlines":[` + text + `],"items":[{"inlines":[` + text + `]}]}]`),
		"paragraph with start": withBlocks(`[{"type":"paragraph","start":1,"inlines":[` + text + `]}]`),
		"empty paragraph":      withBlocks(para(``)),
		"bullet with start":    withBlocks(list("bullet_list", `,"start":1`, 1)),
		"bullet with inlines":  withBlocks(list("bullet_list", `,"inlines":[`+text+`]`, 1)),
		"empty list":           withBlocks(list("bullet_list", ``, 0)),
		"51 items":             withBlocks(list("bullet_list", ``, 51)),
		"numbered no start":    withBlocks(list("numbered_list", ``, 1)),
		"start too big":        withBlocks(list("numbered_list", `,"start":10000`, 1)),
		"empty item":           withBlocks(`[{"type":"bullet_list","items":[{"inlines":[]}]}]`),
		"unknown inline":       withBlocks(para(`{"type":"code","text":"a"}`)),
		"empty text":           withBlocks(para(`{"type":"text","text":""}`)),
		"text with url":        withBlocks(para(`{"type":"text","text":"a","url":"https://x.test"}`)),
		"empty url key":        withBlocks(para(`{"type":"text","text":"a","url":""}`)),
		"bold with text":       withBlocks(para(`{"type":"bold","text":"a","children":[` + text + `]}`)),
		"empty bold":           withBlocks(para(bold(``))),
		"bold in bold":         withBlocks(para(bold(italic(bold(text))))),
		"italic in italic":     withBlocks(para(italic(italic(text)))),
		"link in link":         withBlocks(para(link(link(text, "https://x.test"), "https://x.test"))),
		"empty label":          withBlocks(para(link(``, "https://x.test"))),
		"link with children":   withBlocks(para(`{"type":"link","label":[` + text + `],"url":"https://x.test","children":[` + text + `]}`)),
		"bad url":              withBlocks(para(link(text, "javascript:alert(1)"))),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeCoverLetterContent(canonical(raw), 1)
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != "internal_error" {
				t.Fatalf("got %v, want internal_error", err)
			}
		})
	}
	for _, column := range []int{0, 2} {
		_, err := DecodeCoverLetterContent(canonical(withBlocks(para(text))), column)
		var coded *Error
		if !errors.As(err, &coded) || coded.Code != "internal_error" {
			t.Fatalf("column %d: got %v, want internal_error", column, err)
		}
	}
}

// Whatever the parser accepts must be content the decoder accepts unchanged.
func FuzzParseCoverLetter(f *testing.F) {
	var file struct {
		Cases []struct {
			Markdown string `json:"markdown"`
		} `json:"cases"`
	}
	readCoverFixture(f, "rejected-cases.json", &file)
	for _, tc := range file.Cases {
		f.Add(tc.Markdown)
	}
	for _, name := range []string{"create.json", "minimal.json"} {
		var in struct {
			Markdown string `json:"markdown"`
		}
		readCoverFixture(f, name, &in)
		f.Add(in.Markdown)
	}
	over := "**a\n" + strings.Repeat("b", 10000) + "\n"
	f.Fuzz(func(t *testing.T, markdown string) {
		// A block past its length limit is always rejected, whatever follows.
		if _, err := ParseCoverLetter(over+markdown, ContentDocument{Title: "t"}, "markdown"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("over-long block: %v", err)
		}
		content, err := ParseCoverLetter(markdown, ContentDocument{Title: "t"}, "markdown")
		if err != nil {
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != "invalid_input" {
				t.Fatalf("unexpected error %v", err)
			}
			return
		}
		encoded, err := EncodeCoverLetterContent(content)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeCoverLetterContent([]byte(encoded), 1); err != nil {
			t.Fatalf("parsed content does not decode: %v\n%s", err, encoded)
		}
	})
}
