// Package web embeds the built SPA. The committed dist/index.html is a placeholder
// that the frontend build overwrites.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
