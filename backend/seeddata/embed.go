// Package seeddata holds the fictional development profile.
package seeddata

import _ "embed"

// Profile is the fictional profile fixture.
//
//go:embed profile.json
var Profile []byte
