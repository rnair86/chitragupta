package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"strings"
	"unicode"
)

type ParseError struct {
	Line    int
	Field   string
	Message string
}

func (e *ParseError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("line %d (%s): %s", e.Line, e.Field, e.Message)
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Message)
}

type Result struct {
	HasFrontMatter bool
	Fields         map[string]string
	BodyStartLine  int
	Body           string
}

var allowedKeys = map[string]bool{
	"date":              true,
	"recipient_name":    true,
	"recipient_title":   true,
	"recipient_org":     true,
	"recipient_address": true,
	"subject":           true,
	"salutation":        true,
	"closing":           true,
	"signature":         true,
}

func normalizeCRLF(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func extractDelimited(input string) (bool, string, int, string, int, error) {
	s := normalizeCRLF(input)
	lines := strings.Split(s, "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return false, "", 0, s, 1, nil
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			block := strings.Join(lines[1:i], "\n")
			body := ""
			if i+1 < len(lines) {
				body = strings.Join(lines[i+1:], "\n")
			}
			return true, block, 2, body, i + 2, nil
		}
	}
	return true, "", 2, "", 0, &ParseError{
		Line:    1,
		Message: "front matter block opened with '---' is not closed",
	}
}

func offsetToLine(s string, offset int64, baseLine int) int {
	if offset < 0 {
		return baseLine
	}
	if int(offset) > len(s) {
		offset = int64(len(s))
	}
	return baseLine + strings.Count(s[:offset], "\n")
}

func wrapJSONErr(block string, baseLine int, fallbackOffset int64, err error) error {
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return &ParseError{Line: offsetToLine(block, se.Offset-1, baseLine), Message: se.Error()}
	}
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		return &ParseError{Line: offsetToLine(block, te.Offset-1, baseLine), Message: te.Error()}
	}
	return &ParseError{Line: offsetToLine(block, fallbackOffset, baseLine), Message: err.Error()}
}

func parseJSONFrontMatter(input string) (Result, error) {
	found, block, baseLine, body, bodyStart, err := extractDelimited(input)
	if err != nil {
		return Result{}, err
	}
	if !found {
		return Result{HasFrontMatter: false, BodyStartLine: 1, Body: body}, nil
	}
	if strings.TrimSpace(block) == "" {
		return Result{}, &ParseError{Line: baseLine, Message: "front matter JSON object is empty"}
	}
	dec := json.NewDecoder(strings.NewReader(block))
	tok, err := dec.Token()
	if err != nil {
		return Result{}, wrapJSONErr(block, baseLine, dec.InputOffset(), err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return Result{}, &ParseError{Line: offsetToLine(block, dec.InputOffset(), baseLine), Message: "front matter must be a JSON object"}
	}
	fields := make(map[string]string)
	for dec.More() {
		keyStart := dec.InputOffset()
		keyTok, err := dec.Token()
		if err != nil {
			return Result{}, wrapJSONErr(block, baseLine, dec.InputOffset(), err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return Result{}, &ParseError{Line: offsetToLine(block, keyStart, baseLine), Message: "front matter key must be a string"}
		}
		keyLine := offsetToLine(block, dec.InputOffset(), baseLine)
		if !allowedKeys[key] {
			return Result{}, &ParseError{Line: keyLine, Field: key, Message: "unknown front matter field"}
		}
		if _, dup := fields[key]; dup {
			return Result{}, &ParseError{Line: keyLine, Field: key, Message: "duplicate front matter field"}
		}
		valTok, err := dec.Token()
		if err != nil {
			return Result{}, wrapJSONErr(block, baseLine, dec.InputOffset(), err)
		}
		val, ok := valTok.(string)
		if !ok {
			return Result{}, &ParseError{Line: offsetToLine(block, dec.InputOffset(), baseLine), Field: key, Message: "front matter value must be a string"}
		}
		fields[key] = val
	}
	if _, err := dec.Token(); err != nil {
		return Result{}, wrapJSONErr(block, baseLine, dec.InputOffset(), err)
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return Result{}, &ParseError{Line: offsetToLine(block, dec.InputOffset(), baseLine), Message: "unexpected trailing data after JSON object"}
		}
		return Result{}, wrapJSONErr(block, baseLine, dec.InputOffset(), err)
	}
	return Result{HasFrontMatter: true, Fields: fields, BodyStartLine: bodyStart, Body: body}, nil
}

func parseKeyValueFrontMatter(input string) (Result, error) {
	found, block, baseLine, body, bodyStart, err := extractDelimited(input)
	if err != nil {
		return Result{}, err
	}
	if !found {
		return Result{HasFrontMatter: false, BodyStartLine: 1, Body: body}, nil
	}
	lines := strings.Split(block, "\n")
	fields := make(map[string]string)
	var currentKey string
	var currentLines []string
	flush := func() {
		if currentKey != "" {
			fields[currentKey] = strings.Join(currentLines, "\n")
			currentKey = ""
			currentLines = nil
		}
	}
	for i, raw := range lines {
		lineNum := baseLine + i
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if raw[0] == ' ' || raw[0] == '\t' {
			if currentKey == "" {
				return Result{}, &ParseError{Line: lineNum, Message: "indented continuation line without a preceding key"}
			}
			cont := strings.TrimLeftFunc(raw, func(r rune) bool { return r == ' ' || r == '\t' })
			cont = strings.TrimRight(cont, " \t")
			currentLines = append(currentLines, cont)
			continue
		}
		flush()
		k, v, hasColon := strings.Cut(raw, ":")
		if !hasColon {
			return Result{}, &ParseError{Line: lineNum, Message: "expected 'key: value'"}
		}
		key := strings.TrimSpace(k)
		if key == "" {
			return Result{}, &ParseError{Line: lineNum, Message: "empty field name before ':'"}
		}
		for _, r := range key {
			if !(unicode.IsLower(r) || unicode.IsDigit(r) || r == '_') {
				return Result{}, &ParseError{Line: lineNum, Field: key, Message: "field name must use lowercase letters, digits, or '_'"}
			}
		}
		if !allowedKeys[key] {
			return Result{}, &ParseError{Line: lineNum, Field: key, Message: "unknown front matter field"}
		}
		if _, dup := fields[key]; dup {
			return Result{}, &ParseError{Line: lineNum, Field: key, Message: "duplicate front matter field"}
		}
		val := strings.TrimSpace(v)
		currentKey = key
		if val != "" {
			currentLines = []string{val}
		}
	}
	flush()
	if len(fields) == 0 {
		return Result{}, &ParseError{Line: baseLine, Message: "front matter block has no fields"}
	}
	return Result{HasFrontMatter: true, Fields: fields, BodyStartLine: bodyStart, Body: body}, nil
}

func parseMIMEFrontMatter(input string) (map[string]string, error) {
	found, block, _, _, _, err := extractDelimited(input)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	tp := textproto.NewReader(bufio.NewReader(bytes.NewBufferString(block + "\n\n")))
	hdr, err := tp.ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(hdr))
	for k, vals := range hdr {
		out[k] = strings.Join(vals, "\n")
	}
	return out, nil
}

func assert(cond bool, msg string) {
	if !cond {
		fmt.Fprintf(os.Stderr, "ASSERTION FAILED: %s\n", msg)
		os.Exit(1)
	}
}

func assertErrLine(err error, wantLine int, label string) {
	var pe *ParseError
	assert(errors.As(err, &pe), fmt.Sprintf("%s: expected *ParseError, got %v", label, err))
	assert(pe.Line == wantLine, fmt.Sprintf("%s: expected line %d, got line %d (%v)", label, wantLine, pe.Line, pe))
	fmt.Printf("PASS %-52s -> %v\n", label, pe)
}

func main() {
	wantName := "José García"
	wantAddr := "Suite #400\n100 Market St, San Francisco, CA 94105\nUnited States"
	wantSubj := "Re: Senior C# / Go Engineer: https://nimbus.example/jobs#42 (contact: jobs@nimbus.example)"

	validJSON := "---\n" +
		"{\n" +
		"  \"date\": \"2026-04-15\",\n" +
		"  \"recipient_name\": \"José García\",\n" +
		"  \"recipient_title\": \"VP, Engineering & Platform\",\n" +
		"  \"recipient_org\": \"Nimbus Labs (Core Systems)\",\n" +
		"  \"recipient_address\": \"Suite #400\\n100 Market St, San Francisco, CA 94105\\nUnited States\",\n" +
		"  \"subject\": \"Re: Senior C# / Go Engineer: https://nimbus.example/jobs#42 (contact: jobs@nimbus.example)\",\n" +
		"  \"salutation\": \"Dear José García,\",\n" +
		"  \"closing\": \"Sincerely,\"\n" +
		"}\n" +
		"---\n\nBody paragraph.\n"

	validKV := "---\n" +
		"date: 2026-04-15\n" +
		"recipient_name: José García\n" +
		"recipient_title: VP, Engineering & Platform\n" +
		"recipient_org: Nimbus Labs (Core Systems)\n" +
		"recipient_address:\n" +
		"  Suite #400\n" +
		"  100 Market St, San Francisco, CA 94105\n" +
		"  United States\n" +
		"subject: Re: Senior C# / Go Engineer: https://nimbus.example/jobs#42 (contact: jobs@nimbus.example)\n" +
		"salutation: Dear José García,\n" +
		"closing: Sincerely,\n" +
		"---\n\nBody paragraph.\n"

	jr, err := parseJSONFrontMatter(validJSON)
	assert(err == nil && jr.HasFrontMatter, fmt.Sprintf("validJSON failed: %v", err))
	assert(jr.Fields["recipient_name"] == wantName, "JSON unicode mismatch")
	assert(jr.Fields["recipient_address"] == wantAddr, "JSON multiline/# mismatch")
	assert(jr.Fields["subject"] == wantSubj, "JSON #/@/colon mismatch")
	fmt.Printf("PASS %-52s -> fields=%d, unicode/#/@/colons/multiline preserved\n", "JSON valid full sample", len(jr.Fields))

	kr, err := parseKeyValueFrontMatter(validKV)
	assert(err == nil && kr.HasFrontMatter, fmt.Sprintf("validKV failed: %v", err))
	assert(kr.Fields["recipient_name"] == wantName, "KV unicode mismatch")
	assert(kr.Fields["recipient_address"] == wantAddr, "KV multiline/# mismatch")
	assert(kr.Fields["subject"] == wantSubj, "KV #/@/colon mismatch")
	fmt.Printf("PASS %-52s -> fields=%d, unicode/#/@/colons/multiline preserved\n", "KV valid full sample", len(kr.Fields))

	mr, err := parseMIMEFrontMatter(validKV)
	assert(err == nil, fmt.Sprintf("MIME validKV failed: %v", err))
	assert(mr["Recipient_address"] != wantAddr, "expected MIME to fold multiline address")
	fmt.Printf("PASS %-52s -> folded multiline address to %q (disqualifies MIME)\n", "net/textproto.ReadMIMEHeader limitation", mr["Recipient_address"])

	// CRLF normalization
	crlfKV := strings.ReplaceAll(validKV, "\n", "\r\n")
	krCRLF, err := parseKeyValueFrontMatter(crlfKV)
	assert(err == nil && krCRLF.Fields["recipient_address"] == wantAddr && krCRLF.Fields["subject"] == wantSubj, "KV CRLF mismatch")
	fmt.Printf("PASS %-52s -> CRLF normalized cleanly\n", "KV CRLF sample")

	// Missing front matter block
	noFM := "Dear Hiring Manager,\n\nPlain body only.\n"
	jNoFM, err := parseJSONFrontMatter(noFM)
	assert(err == nil && !jNoFM.HasFrontMatter && jNoFM.BodyStartLine == 1, "JSON missing block failed")
	kNoFM, err := parseKeyValueFrontMatter(noFM)
	assert(err == nil && !kNoFM.HasFrontMatter && kNoFM.BodyStartLine == 1, "KV missing block failed")
	fmt.Printf("PASS %-52s -> HasFrontMatter=false, BodyStartLine=1\n", "Both: missing front matter block")

	// Continuation containing literal "---" and ":"
	kvFenceInCont := "---\nrecipient_address:\n  Attn: Platform Team\n  ---\n  100 Market St\n---\nBody\n"
	krCont, err := parseKeyValueFrontMatter(kvFenceInCont)
	assert(err == nil && krCont.Fields["recipient_address"] == "Attn: Platform Team\n---\n100 Market St", "KV continuation literal --- failed")
	fmt.Printf("PASS %-52s -> literal '---' and ':' preserved in continuation\n", "KV indented continuation with '---' and ':'")

	// iOS smart quotes: breaks JSON, passes KV
	smartJSON := "---\n{\n  \"date\": “2026-04-15”\n}\n---\nBody\n"
	_, err = parseJSONFrontMatter(smartJSON)
	assertErrLine(err, 3, "JSON iOS smart quotes (fails syntax)")
	smartKV := "---\ndate: 2026-04-15\nsubject: “Transforming Payments”: C# & Go @ Nimbus\n---\nBody\n"
	krSmart, err := parseKeyValueFrontMatter(smartKV)
	assert(err == nil && krSmart.Fields["subject"] == "“Transforming Payments”: C# & Go @ Nimbus", "KV smart quotes failed")
	fmt.Printf("PASS %-52s -> smart quotes preserved verbatim\n", "KV iOS smart quotes")

	// Malformed cases with exact 1-based line numbers
	_, err = parseJSONFrontMatter("---\n{\"date\": \"2026-04-15\"}\nNo closing fence\n")
	assertErrLine(err, 1, "JSON unclosed fence")
	_, err = parseKeyValueFrontMatter("---\ndate: 2026-04-15\nNo closing fence\n")
	assertErrLine(err, 1, "KV unclosed fence")

	_, err = parseJSONFrontMatter("---\n{\n  \"date\": \"2026-04-15\",\n  \"closing\": \"Sincerely,\",\n}\n---\nBody\n")
	assertErrLine(err, 4, "JSON trailing comma")
	_, err = parseJSONFrontMatter("---\n{\n  \"date\": \"2026-04-15\"\n  \"closing\": \"Sincerely,\"\n}\n---\nBody\n")
	assertErrLine(err, 4, "JSON missing comma")
	_, err = parseJSONFrontMatter("---\n{\n  \"recipient_address\": \"Line 1\nLine 2\"\n}\n---\nBody\n")
	assertErrLine(err, 3, "JSON raw newline inside string")

	_, err = parseKeyValueFrontMatter("---\ndate: 2026-04-15\nrecipient_org: Nimbus\nmissing colon here\n---\nBody\n")
	assertErrLine(err, 4, "KV missing colon")
	_, err = parseKeyValueFrontMatter("---\n  orphan continuation\ndate: 2026-04-15\n---\nBody\n")
	assertErrLine(err, 2, "KV orphan continuation line")
	_, err = parseKeyValueFrontMatter("---\ndate: 2026-04-15\nbogus_key: val\n---\nBody\n")
	assertErrLine(err, 3, "KV unknown key")
	_, err = parseKeyValueFrontMatter("---\ndate: 2026-04-15\nrecipient_org: Nimbus\ndate: 2026-04-16\n---\nBody\n")
	assertErrLine(err, 4, "KV duplicate key")
	_, err = parseKeyValueFrontMatter("---\n# yaml comment\ndate: 2026-04-15\n---\nBody\n")
	assertErrLine(err, 2, "KV leading '#' line rejected cleanly")

	_, err = parseMIMEFrontMatter("---\ndate: 2026-04-15\nmissing colon\n---\nBody\n")
	assert(err != nil && !strings.Contains(err.Error(), "line 3"), "expected MIME error to lack line number")
	fmt.Printf("PASS %-52s -> %v (no line number)\n", "net/textproto.ReadMIMEHeader error lacks line", err)

	fmt.Println("\nALL PROBE ASSERTIONS PASSED")
}
