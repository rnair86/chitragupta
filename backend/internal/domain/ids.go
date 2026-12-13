package domain

import "uuid"

// NewID mints an entity ID. The database never generates one.
func NewID() string { return uuid.NewV7().String() }
