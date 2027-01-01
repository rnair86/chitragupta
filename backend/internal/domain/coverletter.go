package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CoverLetterSchemaVersion is the cover-letter-content contract version ParseCoverLetter writes.
const CoverLetterSchemaVersion = 1

const (
	blockParagraph    = "paragraph"
	blockBulletList   = "bullet_list"
	blockNumberedList = "numbered_list"

	inlineText   = "text"
	inlineBold   = "bold"
	inlineItalic = "italic"
	inlineLink   = "link"

	maxCoverMarkdownBytes = 65536
	maxCoverBlocks        = 100
	maxCoverListItems     = 50
	maxCoverBlockChars    = 10000
	maxCoverListStart     = 9999
	maxCoverAddressLines  = 6
	maxCoverURLChars      = 2048
)

// CoverLetterContent is a frozen cover letter (cover-letter-content.v1).
type CoverLetterContent struct {
	SchemaVersion int                    `json:"content_schema_version"`
	Document      ContentDocument        `json:"document"`
	Markdown      string                 `json:"markdown"`
	FrontMatter   CoverLetterFrontMatter `json:"front_matter"`
	Blocks        []CoverLetterBlock     `json:"blocks"`
}

// CoverLetterFrontMatter is the optional "key: value" header. An absent key is "".
type CoverLetterFrontMatter struct {
	SenderName       string `json:"sender_name,omitempty"`
	SenderEmail      string `json:"sender_email,omitempty"`
	SenderPhone      string `json:"sender_phone,omitempty"`
	SenderAddress    string `json:"sender_address,omitempty"`
	SenderMonogram   string `json:"sender_monogram,omitempty"`
	Date             string `json:"date,omitempty"`
	RecipientName    string `json:"recipient_name,omitempty"`
	RecipientTitle   string `json:"recipient_title,omitempty"`
	RecipientOrg     string `json:"recipient_org,omitempty"`
	RecipientAddress string `json:"recipient_address,omitempty"`
	Subject          string `json:"subject,omitempty"`
	Salutation       string `json:"salutation,omitempty"`
	Closing          string `json:"closing,omitempty"`
	Signature        string `json:"signature,omitempty"`
}

// CoverLetterBlock is a paragraph (Inlines) or a flat list (Items, and Start when numbered).
type CoverLetterBlock struct {
	Type    string                `json:"type"`
	Start   int                   `json:"start,omitempty"`
	Inlines []CoverLetterInline   `json:"inlines,omitempty"`
	Items   []CoverLetterListItem `json:"items,omitempty"`
}

// CoverLetterListItem is one line of a list.
type CoverLetterListItem struct {
	Inlines []CoverLetterInline `json:"inlines"`
}

// CoverLetterInline is text (Text), bold or italic (Children), or a link (Label, URL).
type CoverLetterInline struct {
	Type     string              `json:"type"`
	Text     string              `json:"text,omitempty"`
	Children []CoverLetterInline `json:"children,omitempty"`
	Label    []CoverLetterInline `json:"label,omitempty"`
	URL      string              `json:"url,omitempty"`
}

type coverKey struct {
	name      string
	maxChars  int
	multiline bool
	value     func(*CoverLetterFrontMatter) *string
}

var coverKeys = []coverKey{
	{"sender_name", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.SenderName }},
	{"sender_email", 254, false, func(f *CoverLetterFrontMatter) *string { return &f.SenderEmail }},
	{"sender_phone", 50, false, func(f *CoverLetterFrontMatter) *string { return &f.SenderPhone }},
	{"sender_address", 500, true, func(f *CoverLetterFrontMatter) *string { return &f.SenderAddress }},
	{"sender_monogram", 4, false, func(f *CoverLetterFrontMatter) *string { return &f.SenderMonogram }},
	{"date", 50, false, func(f *CoverLetterFrontMatter) *string { return &f.Date }},
	{"recipient_name", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.RecipientName }},
	{"recipient_title", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.RecipientTitle }},
	{"recipient_org", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.RecipientOrg }},
	{"recipient_address", 500, true, func(f *CoverLetterFrontMatter) *string { return &f.RecipientAddress }},
	{"subject", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.Subject }},
	{"salutation", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.Salutation }},
	{"closing", 100, false, func(f *CoverLetterFrontMatter) *string { return &f.Closing }},
	{"signature", 200, false, func(f *CoverLetterFrontMatter) *string { return &f.Signature }},
}

var (
	coverKeyName    = regexp.MustCompile(`^[a-z0-9_]+$`)
	coverHeading    = regexp.MustCompile(`^ {0,3}#{1,6}([ \t]|$)`)
	coverSetext     = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	coverRule       = regexp.MustCompile(`^ {0,3}((-[ \t]*){3,}|(\*[ \t]*){3,}|(_[ \t]*){3,})$`)
	coverDelimiter  = regexp.MustCompile(`^ {0,3}(\|?[\s:]*-+[\s:-]*\|[\s|:-]*|\|[\s:]*-+[\s:-]*\|?[ \t]*)$`)
	coverFence      = regexp.MustCompile("^ {0,3}(```|~~~)")
	coverQuote      = regexp.MustCompile(`^ {0,3}>`)
	coverListMarker = regexp.MustCompile(`^([ \t]*)([-*]|[0-9]+\.)[ \t]+`)
	// The same shape as the schema's link_url, so that every accepted URL conforms to it.
	coverURL = regexp.MustCompile(`^([Hh][Tt][Tt][Pp][Ss]?://(\[[0-9A-Fa-f:.]+\]|[^\s\x00-\x20\x7f-\x9f/?#:@]+)(:[0-9]+)?([/?#][^\s\x00-\x20\x7f-\x9f]*)?|[Mm][Aa][Ii][Ll][Tt][Oo]:[^\s\x00-\x20\x7f-\x9f@]+@[^\s\x00-\x20\x7f-\x9f@]+)$`)
)

// coverError names a 1-based line and never quotes the input (errors.v1 section 6).
func coverError(field string, line int, reason string) error {
	return InvalidField(field, nil, "line %d: %s", line, reason)
}

// ParseCoverLetter reads front matter and the Markdown subset into frozen content, rejecting the
// first unsupported construct. fieldPath names the Markdown in the error details.
func ParseCoverLetter(markdown string, doc ContentDocument, fieldPath string) (CoverLetterContent, error) {
	var none CoverLetterContent
	if len(markdown) > maxCoverMarkdownBytes {
		return none, InvalidField(fieldPath, nil, "must be at most %d bytes", maxCoverMarkdownBytes)
	}
	if !utf8.ValidString(markdown) {
		return none, InvalidField(fieldPath, nil, "must be valid UTF-8")
	}
	markdown = strings.ReplaceAll(strings.ReplaceAll(markdown, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(markdown, "\n")

	front, body, err := parseCoverFrontMatter(lines, fieldPath)
	if err != nil {
		return none, err
	}
	blocks, err := parseCoverBody(lines, body, fieldPath)
	if err != nil {
		return none, err
	}
	return CoverLetterContent{
		SchemaVersion: CoverLetterSchemaVersion, Document: doc, Markdown: markdown,
		FrontMatter: front, Blocks: blocks,
	}, nil
}

// parseCoverFrontMatter also returns the index of the first body line.
func parseCoverFrontMatter(lines []string, fieldPath string) (CoverLetterFrontMatter, int, error) {
	var front CoverLetterFrontMatter
	if lines[0] != "---" {
		return front, 0, nil
	}
	end := slices.Index(lines[1:], "---") + 1
	if end == 0 {
		return front, 0, coverError(fieldPath, 1, "front matter block opened with '---' is not closed")
	}

	var key *coverKey
	seen := map[string]bool{}
	for i := 1; i < end; i++ {
		line, n := lines[i], i+1
		trimmed := strings.Trim(line, " \t")
		if trimmed == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if key == nil {
				return front, 0, coverError(fieldPath, n, "indented continuation line without a preceding key")
			}
			if !key.multiline {
				return front, 0, coverError(fieldPath, n, "'"+key.name+"' does not allow multiple lines")
			}
			value := key.value(&front)
			if *value != "" {
				*value += "\n"
			}
			*value += trimmed
			if reason := key.check(*value); reason != "" {
				return front, 0, coverError(fieldPath, n, reason)
			}
			continue
		}

		name, value, ok := strings.Cut(line, ":")
		name, value = strings.Trim(name, " \t"), strings.Trim(value, " \t")
		index := slices.IndexFunc(coverKeys, func(k coverKey) bool { return k.name == name })
		var reason string
		switch {
		case !ok:
			reason = "expected 'key: value'"
		case name == "":
			reason = "empty field name before ':'"
		case !coverKeyName.MatchString(name):
			reason = "invalid front matter field name"
		case index < 0:
			reason = "unknown front matter field"
		case seen[name]:
			reason = "duplicate front matter field '" + name + "'"
		case slices.Contains([]string{"|", ">", "|-", "|+", ">-", ">+"}, value):
			reason = "remove YAML block marker from '" + name + "' (use indented continuation lines for address fields)"
		}
		if reason != "" {
			return front, 0, coverError(fieldPath, n, reason)
		}
		key, seen[name] = &coverKeys[index], true
		if value != "" {
			if reason := key.check(value); reason != "" {
				return front, 0, coverError(fieldPath, n, reason)
			}
			*key.value(&front) = value
		}
	}
	return front, end + 1, nil
}

// check returns why a non-empty value breaks the key's limits, or "".
func (k coverKey) check(value string) string {
	lines := strings.Split(value, "\n")
	switch {
	case strings.Contains(value, "\r") || slices.ContainsFunc(lines, untrimmedCoverLine) || !k.multiline && len(lines) > 1:
		return "'" + k.name + "' has an invalid line break"
	case len(lines) > maxCoverAddressLines:
		return fmt.Sprintf("'%s' must be at most %d lines", k.name, maxCoverAddressLines)
	case utf8.RuneCountInString(value) > k.maxChars:
		return fmt.Sprintf("'%s' must be at most %d characters", k.name, k.maxChars)
	case k.name == "sender_email" && !isCoverAddress(value):
		return "'" + k.name + "' must be a valid email address"
	}
	return ""
}

// untrimmedCoverLine reports a line the parser could not have stored.
func untrimmedCoverLine(line string) bool {
	return line == "" || line != strings.Trim(line, " \t")
}

func hasSpaceOrControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

// isCoverAddress accepts local@domain with one "@" and no spaces or control characters.
func isCoverAddress(s string) bool {
	local, domain, ok := strings.Cut(s, "@")
	return ok && local != "" && domain != "" && !strings.Contains(domain, "@") && !hasSpaceOrControl(s)
}

// coverBody collects blocks. A paragraph stays pending until the line that ends it, and its inline
// syntax is read then, so errors still come out in line order.
type coverBody struct {
	field  string
	blocks []CoverLetterBlock

	paragraph []string // trimmed lines of the pending paragraph
	first     int      // line number of paragraph[0]
	chars     int
	over      int  // line on which the paragraph passed its length limit, or 0
	inList    bool // the last block is a list that the next item may join
}

func (b *coverBody) add(block CoverLetterBlock, line int) error {
	if len(b.blocks) == maxCoverBlocks {
		return coverError(b.field, line, fmt.Sprintf("a cover letter has at most %d blocks", maxCoverBlocks))
	}
	b.blocks = append(b.blocks, block)
	return nil
}

// flush ends the pending paragraph or list.
func (b *coverBody) flush() error {
	b.inList = false
	if b.paragraph == nil {
		return nil
	}
	// Past the limit the block is read only to learn whether earlier delimiters close.
	strict := len(b.paragraph)
	if b.over != 0 {
		strict = b.over - b.first
	}
	inlines, failed, err := parseCoverInlines(b.field, b.paragraph, b.first, strict)
	// The length limit loses only to a construct on an earlier line.
	if b.over != 0 && (err == nil || failed >= b.over) {
		return b.checkLength(b.chars, b.over)
	}
	if err != nil {
		return err
	}
	b.paragraph, b.chars = nil, 0
	return b.add(CoverLetterBlock{Type: blockParagraph, Inlines: inlines}, b.first)
}

// fail reports a line that cannot appear, after any error in the paragraph above it.
func (b *coverBody) fail(line int, reason string) error {
	if err := b.flush(); err != nil {
		return err
	}
	return coverError(b.field, line, reason)
}

func (b *coverBody) checkLength(chars, line int) error {
	if chars > maxCoverBlockChars {
		return coverError(b.field, line, fmt.Sprintf("a paragraph or list item has at most %d characters", maxCoverBlockChars))
	}
	return nil
}

func (b *coverBody) addLine(text string, line int) error {
	if b.paragraph == nil {
		b.inList = false
		b.first, b.chars = line, -1
	}
	b.chars += utf8.RuneCountInString(text) + 1
	b.paragraph = append(b.paragraph, text)
	// Keep reading past the limit: inline syntax can only be judged on the whole paragraph.
	if b.over == 0 && b.chars > maxCoverBlockChars {
		b.over = line
	}
	return nil
}

func (b *coverBody) addItem(kind string, start int, text string, line int) error {
	if b.paragraph != nil || b.inList && b.blocks[len(b.blocks)-1].Type != kind {
		if err := b.flush(); err != nil {
			return err
		}
	}
	if !b.inList {
		if err := b.add(CoverLetterBlock{Type: kind, Start: start}, line); err != nil {
			return err
		}
		b.inList = true
	}
	list := &b.blocks[len(b.blocks)-1]
	if len(list.Items) == maxCoverListItems {
		return coverError(b.field, line, fmt.Sprintf("a list has at most %d items", maxCoverListItems))
	}
	if text == "" {
		return coverError(b.field, line, "list items must not be empty")
	}
	if err := b.checkLength(utf8.RuneCountInString(text), line); err != nil {
		return err
	}
	inlines, _, err := parseCoverInlines(b.field, []string{text}, line, 1)
	if err != nil {
		return err
	}
	list.Items = append(list.Items, CoverLetterListItem{Inlines: inlines})
	return nil
}

func parseCoverBody(lines []string, start int, fieldPath string) ([]CoverLetterBlock, error) {
	b := coverBody{field: fieldPath}
	for i := start; i < len(lines); i++ {
		line, n := lines[i], i+1
		trimmed := strings.Trim(line, " \t")
		if trimmed == "" {
			if err := b.flush(); err != nil {
				return nil, err
			}
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		marker := coverListMarker.FindStringSubmatch(line)
		number := 0
		if marker != nil && marker[2] != "-" && marker[2] != "*" {
			number, _ = strconv.Atoi(strings.TrimSuffix(marker[2], "."))
			if marker[1] == "" && (number < 1 || number > maxCoverListStart) {
				marker = nil
			}
		}

		var err error
		switch {
		case b.paragraph == nil && !b.inList && (len(indent) >= 4 || strings.Contains(indent, "\t")):
			err = b.fail(n, "code blocks are not supported in cover letters")
		case coverHeading.MatchString(line):
			err = b.fail(n, "headings are not supported in cover letters")
		case coverFence.MatchString(line):
			err = b.fail(n, "code blocks are not supported in cover letters")
		case coverQuote.MatchString(line):
			err = b.fail(n, "blockquotes are not supported in cover letters")
		case b.paragraph != nil && coverSetext.MatchString(line):
			err = coverError(fieldPath, b.first, "headings are not supported in cover letters")
		case coverRule.MatchString(line):
			err = b.fail(n, "horizontal rules are not supported in cover letters")
		case i+1 < len(lines) && coverDelimiter.MatchString(lines[i+1]),
			len(trimmed) > 1 && trimmed[0] == '|' && trimmed[len(trimmed)-1] == '|':
			err = b.fail(n, "tables are not supported in cover letters")
		case marker != nil && marker[1] != "":
			err = b.fail(n, "nested lists are not supported in cover letters")
		case marker != nil:
			kind := blockBulletList
			if number > 0 {
				kind = blockNumberedList
			}
			err = b.addItem(kind, number, strings.Trim(line[len(marker[0]):], " \t"), n)
		default:
			err = b.addLine(trimmed, n)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := b.flush(); err != nil {
		return nil, err
	}
	if len(b.blocks) == 0 {
		// The first body line, or the closing fence when nothing follows it.
		return nil, coverError(fieldPath, min(start+1, len(lines)), "cover letter body is required")
	}
	return b.blocks, nil
}

// inlineParser reads one paragraph or list item. lineEnds holds the offset after each source line.
type inlineParser struct {
	field    string
	src      string
	lineEnds []int
	first    int
	failed   int         // line of the error parse returned
	limit    int         // offset from which rejected constructs are read as text
	pairs    map[int]int // offset of each opening bracket to the one closing it
}

// parseCoverInlines parses lines joined by single spaces, starting at line first. Only the first
// strict lines can hold a rejected construct; in later lines it is read as text. On error it also
// returns the line at fault.
func parseCoverInlines(field string, lines []string, first, strict int) ([]CoverLetterInline, int, error) {
	src := strings.Join(lines, " ")
	p := inlineParser{field: field, src: src, first: first}
	end := 0
	for _, line := range lines {
		end += len(line) + 1
		p.lineEnds = append(p.lineEnds, end)
	}
	p.limit = len(src)
	if strict < len(lines) {
		p.limit = 0
		if strict > 0 {
			p.limit = p.lineEnds[strict-1]
		}
	}
	nodes, err := p.parse(0, len(src), inlineContext{})
	return nodes, p.failed, err
}

func (p *inlineParser) fail(at int, reason string) error {
	line, _ := slices.BinarySearch(p.lineEnds, at+1)
	p.failed = p.first + line
	return coverError(p.field, p.failed, reason)
}

// inlineContext names the styles around the text being parsed. None may nest in itself, which also
// keeps the nesting depth to the contract's three.
type inlineContext struct{ bold, italic, link bool }

// emphasis is an open bold or italic run. The bold and italic of one "***" share a run offset.
type emphasis struct {
	kind  string
	delim byte
	at    int
	nodes []CoverLetterInline
	text  []byte // literal text not yet added to nodes
}

func (e *emphasis) endText() {
	if len(e.text) > 0 {
		e.nodes = append(e.nodes, CoverLetterInline{Type: inlineText, Text: string(e.text)})
		e.text = nil
	}
}

// bannedCoverInline returns why the text at i holds a construct that is rejected wherever it appears.
func bannedCoverInline(s string, i int) string {
	switch {
	case s[i] == '`':
		return "inline code is not supported in cover letters"
	case s[i] == '<' && i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '!' || isASCIILetter(s[i+1])):
		return "raw HTML is not supported in cover letters"
	}
	return ""
}

func isASCIILetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func (p *inlineParser) parse(from, to int, ctx inlineContext) ([]CoverLetterInline, error) {
	stack := []emphasis{{}} // the bottom holds the result
	top := func() *emphasis { return &stack[len(stack)-1] }
	text := func(s string) { top().text = append(top().text, s...) }

	open := func(kind string, delim byte, at int) error {
		nested := kind == inlineBold && ctx.bold || kind == inlineItalic && ctx.italic
		if nested || slices.ContainsFunc(stack[1:], func(e emphasis) bool { return e.kind == kind }) {
			if at < p.limit {
				return p.fail(at, "nested "+kind+" emphasis is not supported")
			}
			width := 1
			if kind == inlineBold {
				width = 2
			}
			text(strings.Repeat(string(delim), width))
			return nil
		}
		top().endText()
		stack = append(stack, emphasis{kind: kind, delim: delim, at: at})
		return nil
	}
	closeTop := func() {
		top().endText()
		done := *top()
		stack = stack[:len(stack)-1]
		top().nodes = append(top().nodes, CoverLetterInline{Type: done.kind, Children: done.nodes})
	}

	for i := from; i < to; {
		if reason := bannedCoverInline(p.src[:to], i); reason != "" && i < p.limit {
			return nil, p.fail(i, reason)
		}
		switch c := p.src[i]; c {
		case '\\':
			if i+1 < to && strings.IndexByte(`*_[]\`, p.src[i+1]) >= 0 {
				text(p.src[i+1 : i+2])
				i += 2
				continue
			}
			text(`\`)
			i++
		case '!':
			if i+1 < to && p.src[i+1] == '[' && i < p.limit {
				return nil, p.fail(i, "images are not supported in cover letters")
			}
			text("!")
			i++
		case '[':
			// Past the limit only delimiters matter: skip a link whole, without judging it.
			if i >= p.limit {
				if end := p.linkEnd(i, to); end >= 0 {
					i = end + 1
				} else {
					text("[")
					i++
				}
				continue
			}
			inner := ctx
			for _, e := range stack[1:] {
				inner.bold = inner.bold || e.kind == inlineBold
				inner.italic = inner.italic || e.kind == inlineItalic
			}
			link, next, err := p.parseLink(i, to, inner)
			if err != nil {
				return nil, err
			}
			top().endText()
			top().nodes = append(top().nodes, link)
			i = next
		case '*', '_':
			end := i + 1
			for end < to && p.src[end] == c {
				end++
			}
			run := end - i
			prev, _ := utf8.DecodeLastRuneInString(p.src[from:i])
			next, _ := utf8.DecodeRuneInString(p.src[end:to])
			canClose := i > from && !unicode.IsSpace(prev)
			canOpen := end < to && !unicode.IsSpace(next)
			// "_" inside a word is literal, as are longer "_" runs and runs of four or more "*".
			if c == '_' && (run > 1 || isWordRune(prev) && isWordRune(next)) || run > 3 {
				canClose, canOpen = false, false
			}
			left := run
			for canClose && left > 0 && len(stack) > 1 && top().delim == c {
				// "***a** b*": the run that opened both closes bold first, so bold is the inner one.
				if e, outer := top(), &stack[len(stack)-2]; len(stack) > 2 && left == 2 && e.kind == inlineItalic && outer.at == e.at {
					e.kind, outer.kind = outer.kind, e.kind
				}
				width := 1
				if top().kind == inlineBold {
					width = 2
				}
				if left < width {
					break
				}
				left -= width
				closeTop()
			}
			if left > 0 && canOpen {
				if left >= 2 {
					if err := open(inlineBold, c, i); err != nil {
						return nil, err
					}
				}
				if left != 2 {
					if err := open(inlineItalic, c, i); err != nil {
						return nil, err
					}
				}
			} else if left > 0 {
				text(p.src[end-left : end])
			}
			i = end
		default:
			// Take the whole plain run at once: appending rune by rune is quadratic.
			end := i + 1
			for end < to && strings.IndexByte("\\`<![*_", p.src[end]) < 0 {
				end++
			}
			text(p.src[i:end])
			i = end
		}
	}
	if len(stack) > 1 {
		return nil, p.fail(stack[1].at, "unclosed "+stack[1].kind+" emphasis")
	}
	stack[0].endText()
	return stack[0].nodes, nil
}

// closing returns the offset of the bracket that closes the one at open, or -1. The pairs are
// matched once, so that many unclosed brackets do not each scan the rest of the block.
func (p *inlineParser) closing(open, to int) int {
	if p.pairs == nil {
		p.pairs = map[int]int{}
		var square, round []int
		match := func(stack *[]int, at int) {
			if last := len(*stack) - 1; last >= 0 {
				p.pairs[(*stack)[last]] = at
				*stack = (*stack)[:last]
			}
		}
		for i := 0; i < len(p.src); i++ {
			switch p.src[i] {
			case '\\':
				i++
			case '[':
				square = append(square, i)
			case ']':
				match(&square, i)
			case '(':
				round = append(round, i)
			case ')':
				match(&round, i)
			}
		}
	}
	if end, ok := p.pairs[open]; ok && end < to {
		return end
	}
	return -1
}

// linkEnd returns the offset of the ")" ending a "[label](url)" shape at open, or -1.
func (p *inlineParser) linkEnd(open, to int) int {
	label := p.closing(open, to)
	if label < 0 || label+1 >= to || p.src[label+1] != '(' {
		return -1
	}
	return p.closing(label+1, to)
}

// parseLink reads "[label](url)" at open and returns the offset after it.
func (p *inlineParser) parseLink(open, to int, ctx inlineContext) (CoverLetterInline, int, error) {
	var none CoverLetterInline
	fail := func(reason string) (CoverLetterInline, int, error) { return none, 0, p.fail(open, reason) }
	if ctx.link {
		return fail("nested links are not supported")
	}
	labelEnd := p.closing(open, to)
	if labelEnd < 0 {
		return fail("unclosed link")
	}
	if labelEnd+1 >= to || p.src[labelEnd+1] != '(' {
		return fail("link is missing a URL")
	}
	urlEnd := p.closing(labelEnd+1, to)
	if urlEnd < 0 {
		return fail("unclosed link")
	}
	if labelEnd == open+1 {
		return fail("link label must not be empty")
	}
	ctx.link = true
	label, err := p.parse(open+1, labelEnd, ctx)
	if err != nil {
		return none, 0, err
	}
	raw := p.src[labelEnd+2 : urlEnd]
	for i := range len(raw) {
		if reason := bannedCoverInline(raw, i); reason != "" && labelEnd+2+i < p.limit {
			return none, 0, p.fail(labelEnd+2+i, reason)
		}
	}
	target := strings.Trim(raw, " \t")
	if target == "" {
		return fail("link is missing a URL")
	}
	if reason := checkCoverURL(target); reason != "" {
		return fail(reason)
	}
	return CoverLetterInline{Type: inlineLink, Label: label, URL: target}, urlEnd + 1, nil
}

// checkCoverURL returns why a link target is not allowed, or "".
func checkCoverURL(target string) string {
	scheme, _, ok := strings.Cut(target, ":")
	scheme = strings.ToLower(scheme)
	if !ok || scheme != "http" && scheme != "https" && scheme != "mailto" {
		return "link URL must use http, https, or mailto"
	}
	const invalid = "link URL is not valid"
	if utf8.RuneCountInString(target) > maxCoverURLChars || hasSpaceOrControl(target) || !coverURL.MatchString(target) {
		return invalid
	}
	if scheme != "mailto" {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" || u.User != nil {
			return invalid
		}
		// url.Parse leaves the query's percent escapes unchecked.
		if _, err := url.QueryUnescape(u.RawQuery); err != nil {
			return invalid
		}
	}
	return ""
}

// EncodeCoverLetterContent returns the RFC 8785 text stored in document_revisions.content_json.
func EncodeCoverLetterContent(c CoverLetterContent) (string, error) {
	out, err := canonicalJSON(c)
	if err != nil {
		return "", fmt.Errorf("encoding cover letter content: %w", err)
	}
	return string(out), nil
}

// DecodeCoverLetterContent reads stored content. columnSchemaVersion is the revision's
// content_schema_version column. Any mismatch means the stored row is corrupt: internal_error.
func DecodeCoverLetterContent(raw []byte, columnSchemaVersion int) (CoverLetterContent, error) {
	// The cause is for logs only and never carries decoder text or content.
	bad := func(cause string) (CoverLetterContent, error) {
		return CoverLetterContent{}, fmt.Errorf("decoding cover letter content: %s: %w", cause,
			&Error{Code: "internal_error", Message: "An unexpected error occurred"})
	}
	var c CoverLetterContent
	if err := json.Unmarshal(raw, &c); err != nil {
		return bad("malformed json")
	}
	// The stored bytes are canonical, so re-encoding must give them back. This rejects unknown,
	// duplicate, missing, null, empty and misplaced keys and invalid UTF-8 in one comparison.
	canonical, err := canonicalJSON(c)
	if err != nil || !bytes.Equal(raw, canonical) {
		return bad("not the canonical form")
	}
	switch {
	case c.SchemaVersion != CoverLetterSchemaVersion || columnSchemaVersion != CoverLetterSchemaVersion:
		return bad("unknown or mismatched schema version")
	case !validCoverDocument(c.Document):
		return bad("invalid document")
	case c.Markdown == "" || len(c.Markdown) > maxCoverMarkdownBytes || strings.Contains(c.Markdown, "\r"):
		return bad("invalid markdown")
	case !validCoverFrontMatter(c.FrontMatter):
		return bad("invalid front matter")
	case len(c.Blocks) == 0 || len(c.Blocks) > maxCoverBlocks || slices.ContainsFunc(c.Blocks, invalidCoverBlock):
		return bad("invalid blocks")
	}
	return c, nil
}

func validCoverDocument(d ContentDocument) bool {
	short := func(s string) bool { return utf8.RuneCountInString(s) <= 200 }
	return d.Title != "" && short(d.Title) && short(d.Company) && short(d.Role)
}

func validCoverFrontMatter(front CoverLetterFrontMatter) bool {
	return !slices.ContainsFunc(coverKeys, func(k coverKey) bool {
		value := *k.value(&front)
		return value != "" && k.check(value) != ""
	})
}

func invalidCoverBlock(b CoverLetterBlock) bool {
	switch b.Type {
	case blockParagraph:
		return b.Start != 0 || b.Items != nil || !validCoverInlines(b.Inlines, inlineContext{})
	case blockBulletList, blockNumberedList:
		numbered := b.Type == blockNumberedList
		if b.Inlines != nil || numbered != (b.Start != 0) || b.Start < 0 || b.Start > maxCoverListStart {
			return true
		}
		return len(b.Items) == 0 || len(b.Items) > maxCoverListItems ||
			slices.ContainsFunc(b.Items, func(i CoverLetterListItem) bool { return !validCoverInlines(i.Inlines, inlineContext{}) })
	}
	return true
}

func validCoverInlines(nodes []CoverLetterInline, ctx inlineContext) bool {
	for i := 1; i < len(nodes); i++ {
		if nodes[i].Type == inlineText && nodes[i-1].Type == inlineText {
			return false
		}
	}
	return len(nodes) > 0 && !slices.ContainsFunc(nodes, func(n CoverLetterInline) bool {
		inner := ctx
		switch n.Type {
		case inlineText:
			return n.Text == "" || n.Children != nil || n.Label != nil || n.URL != ""
		case inlineBold, inlineItalic:
			seen := &inner.bold
			if n.Type == inlineItalic {
				seen = &inner.italic
			}
			if *seen || n.Text != "" || n.Label != nil || n.URL != "" {
				return true
			}
			*seen = true
			return !validCoverInlines(n.Children, inner)
		case inlineLink:
			inner.link = true
			return ctx.link || n.Text != "" || n.Children != nil || checkCoverURL(n.URL) != "" ||
				!validCoverInlines(n.Label, inner)
		}
		return true
	})
}
