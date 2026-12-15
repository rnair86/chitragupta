package domain

import "time"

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

// RenderCategory says why a render failed (render_document.v1 section 6).
type RenderCategory string

const (
	RenderTimeout        RenderCategory = "timeout"
	RenderMemoryLimit    RenderCategory = "memory_limit"
	RenderTemplateError  RenderCategory = "template_error"
	RenderMissingBinary  RenderCategory = "missing_binary"
	RenderOutputTooLarge RenderCategory = "output_too_large"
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
