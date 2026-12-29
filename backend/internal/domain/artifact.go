package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// MaxArtifactBytes is the render output cap (design 11.5).
const MaxArtifactBytes = 20 << 20

// RenderInput is everything one compile reads (template-data.v1 section 1).
type RenderInput struct {
	Source []byte // main.typ
	Data   []byte // data.json
	Theme  []byte // theme.json
	// CreatedAt is the revision's time. It fixes the PDF's timestamp, so the same input gives the
	// same bytes (design 7.4).
	CreatedAt time.Time
	RequestID string
}

// Toolchain identifies what produced an artifact (design 7.4).
type Toolchain struct {
	TypstVersion    string
	FontFingerprint string
}

// FontSource says whether a font family comes from the bundled font directory or a custom one
// (rest-routes.md section 11.2).
type FontSource string

const (
	FontBundled FontSource = "bundled"
	FontCustom  FontSource = "custom"
)

// FontFamily is one font family available to templates and the directory it came from.
type FontFamily struct {
	Family string     `json:"family"`
	Source FontSource `json:"source" enum:"bundled,custom"`
}

// RenderCategory says why a render failed (render_document.v1 section 6).
type RenderCategory string

const (
	RenderTimeout        RenderCategory = "timeout"
	RenderMemoryLimit    RenderCategory = "memory_limit"
	RenderTemplateError  RenderCategory = "template_error"
	RenderMissingBinary  RenderCategory = "missing_binary"
	RenderOutputTooLarge RenderCategory = "output_too_large"
	RenderMissingFont    RenderCategory = "missing_font"
)

// CodeRenderFailed is the contract code of a categorised render failure (errors.v1).
const CodeRenderFailed = "render_failed"

// RenderFailed carries only the category: compiler output may quote profile text.
func RenderFailed(category RenderCategory) *Error {
	return &Error{
		Code:    CodeRenderFailed,
		Message: "The document could not be rendered",
		Details: []Detail{{Category: string(category)}},
	}
}

// RenderFailedMissingFont refuses an uncached export whose frozen theme names a font the server
// cannot find, so Typst never falls back to another font and stores a wrong-font PDF (design 7.3).
func RenderFailedMissingFont(family string) *Error {
	return &Error{
		Code:    CodeRenderFailed,
		Message: "The document could not be rendered",
		Details: []Detail{{
			Category: string(RenderMissingFont),
			Message:  fmt.Sprintf("font family %q is not available", family),
		}},
	}
}

// FormatPDF is the only artifact format in 1.0.
const FormatPDF = "pdf"

// Artifact is a compiled document stored against the revision it came from (design 7.4).
type Artifact struct {
	RevisionID      string
	Format          string
	Bytes           []byte
	SHA256          string
	Size            int64
	TypstVersion    string
	FontFingerprint string
	CreatedAt       time.Time
}

// NewArtifact records a PDF with its digest and the toolchain that produced it.
func NewArtifact(revisionID string, pdf []byte, toolchain Toolchain, at time.Time) Artifact {
	sum := sha256.Sum256(pdf)
	return Artifact{
		RevisionID: revisionID, Format: FormatPDF, Bytes: pdf, SHA256: hex.EncodeToString(sum[:]),
		Size: int64(len(pdf)), TypstVersion: toolchain.TypstVersion, FontFingerprint: toolchain.FontFingerprint,
		CreatedAt: at,
	}
}

// The contract codes of an export that is held back (render_document.v1 section 6).
const (
	CodeRateLimited = "rate_limited"
	CodeBusy        = "busy"
)

// RateLimited asks the caller to retry after retryAfterS seconds, at least 1.
func RateLimited(retryAfterS int) *Error {
	return retryLater(CodeRateLimited, "Too many export requests. Try again shortly", retryAfterS)
}

// Busy is a full render queue.
func Busy(retryAfterS int) *Error {
	return retryLater(CodeBusy, "Renderer is busy. Try again shortly", retryAfterS)
}

// DownloadBusy is every transfer slot taken on a verified download link.
func DownloadBusy(retryAfterS int) *Error {
	return retryLater(CodeBusy, "Too many downloads in progress. Try again shortly", retryAfterS)
}

// PreviewSuperseded is a preview whose draft was replaced by a newer request (rest-routes.md
// section 11.1). It wraps ErrConflict so callers can match either the sentinel or the coded error.
func PreviewSuperseded() error {
	return fmt.Errorf("preview superseded by a newer request: %w %w", ErrConflict, &Error{
		Code:    "conflict",
		Message: "Preview was replaced by a newer request",
		Details: []Detail{{Field: "draft_id", Message: "preview superseded by a newer request"}},
	})
}

// PreviewBusy is a full preview queue or per-user preview cap.
func PreviewBusy(retryAfterS int) *Error {
	return retryLater(CodeBusy, "Preview queue is full. Try again shortly", retryAfterS)
}

func retryLater(code, message string, retryAfterS int) *Error {
	retryAfterS = max(retryAfterS, 1)
	return &Error{Code: code, Message: message, Details: []Detail{{RetryAfterS: &retryAfterS}}}
}
